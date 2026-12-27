package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

func scanPerson(row interface{ Scan(dest ...any) error }) (Person, error) {
	var p Person
	var created, updated string
	err := row.Scan(&p.ID, &p.DisplayName, &p.AvatarURL, &p.Notes, &created, &updated)
	if err != nil {
		return p, err
	}
	p.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return p, nil
}

func (s *Store) CreatePerson(ctx context.Context, p Person) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO persons(id, display_name, avatar_url, notes) VALUES(?, ?, ?, ?)
	`, p.ID, p.DisplayName, p.AvatarURL, p.Notes)
	return err
}

func (s *Store) GetPerson(ctx context.Context, id string) (Person, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT id, display_name, avatar_url, notes, created_at, updated_at FROM persons WHERE id = ?
	`, id)
	return scanPerson(row)
}

func (s *Store) UpdatePerson(ctx context.Context, p Person) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE persons SET display_name = ?, avatar_url = ?, notes = ?, updated_at = ? WHERE id = ?
	`, p.DisplayName, p.AvatarURL, p.Notes, nowUTC(), p.ID)
	return err
}

func (s *Store) DeletePerson(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM persons WHERE id = ?`, id)
	return err
}

func (s *Store) LinkIdentity(ctx context.Context, personID, remoteContactID, linkedBy string) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO person_identities(person_id, remote_contact_id, linked_by)
		VALUES(?, ?, ?)
		ON CONFLICT(remote_contact_id) DO UPDATE SET person_id = excluded.person_id, linked_by = excluded.linked_by
	`, personID, remoteContactID, linkedBy)
	return err
}

func (s *Store) GetPersonForRemoteContact(ctx context.Context, remoteContactID string) (Person, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT p.id, p.display_name, p.avatar_url, p.notes, p.created_at, p.updated_at
		FROM persons p
		JOIN person_identities pi ON pi.person_id = p.id
		WHERE pi.remote_contact_id = ?
	`, remoteContactID)
	return scanPerson(row)
}

func (s *Store) ListIdentitiesForPerson(ctx context.Context, personID string) ([]RemoteContact, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT rc.id, rc.account_id, rc.network, rc.remote_id, rc.display_name, rc.phone_e164, rc.username, rc.avatar_url, rc.meta_json, rc.created_at, rc.updated_at
		FROM remote_contacts rc
		JOIN person_identities pi ON pi.remote_contact_id = rc.id
		WHERE pi.person_id = ?
		ORDER BY rc.network
	`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RemoteContact
	for rows.Next() {
		c, err := scanRemoteContact(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) ListPersons(ctx context.Context) ([]PersonListItem, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT
			p.id, p.display_name, p.avatar_url, p.notes, p.created_at, p.updated_at,
			(
				SELECT GROUP_CONCAT(DISTINCT rc.network)
				FROM person_identities pi2
				JOIN remote_contacts rc ON rc.id = pi2.remote_contact_id
				WHERE pi2.person_id = p.id
			) AS networks,
			(
				SELECT MAX(c.last_message_at)
				FROM person_identities pi3
				JOIN conversations c ON c.remote_contact_id = pi3.remote_contact_id
				WHERE pi3.person_id = p.id AND c.kind = 'direct'
			) AS last_at,
			(
				SELECT COALESCE(SUM(c.unread_count), 0)
				FROM person_identities pi4
				JOIN conversations c ON c.remote_contact_id = pi4.remote_contact_id
				WHERE pi4.person_id = p.id AND c.kind = 'direct'
			) AS unread
		FROM persons p
		WHERE EXISTS (
			SELECT 1 FROM person_identities pi
			JOIN remote_contacts rc ON rc.id = pi.remote_contact_id
			WHERE pi.person_id = p.id
			  AND COALESCE(rc.meta_json, '{}') NOT LIKE '%"kind":"group"%'
		)
		ORDER BY last_at IS NULL, last_at DESC, p.display_name COLLATE NOCASE
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PersonListItem
	for rows.Next() {
		var item PersonListItem
		var created, updated string
		var networks sql.NullString
		var lastAt sql.NullString
		if err := rows.Scan(
			&item.ID, &item.DisplayName, &item.AvatarURL, &item.Notes, &created, &updated,
			&networks, &lastAt, &item.UnreadCount,
		); err != nil {
			return nil, err
		}
		item.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		item.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		if networks.Valid && networks.String != "" {
			item.Networks = splitCSV(networks.String)
		}
		if lastAt.Valid {
			t, err := time.Parse(time.RFC3339Nano, lastAt.String)
			if err == nil {
				item.LastMessageAt = &t
			}
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		if latest, err := s.LatestDirectMessage(ctx, out[i].ID); err == nil {
			out[i].LastText = previewText(latest.Text, latest.AttachmentsJSON)
		}
	}
	return out, nil
}

func splitCSV(s string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			if i > start {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	return out
}

// MergePersons moves all identities from source into target and deletes source.
func (s *Store) MergePersons(ctx context.Context, targetID, sourceID string) error {
	if targetID == sourceID {
		return fmt.Errorf("cannot merge person with itself")
	}
	return s.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `
			UPDATE person_identities SET person_id = ?, linked_by = 'manual' WHERE person_id = ?
		`, targetID, sourceID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE merge_suggestions SET status = 'accepted'
			WHERE (person_a_id = ? AND person_b_id = ?) OR (person_a_id = ? AND person_b_id = ?)
		`, minID(targetID, sourceID), maxID(targetID, sourceID), minID(targetID, sourceID), maxID(targetID, sourceID)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM persons WHERE id = ?`, sourceID)
		return err
	})
}

// ErrLastIdentity is returned when splitting would leave a person without identities.
var ErrLastIdentity = errors.New("cannot split a person's only identity")

// SplitIdentity moves a remote contact onto a new person. An empty displayName
// falls back to the contact's own name, then to the original person's name.
func (s *Store) SplitIdentity(ctx context.Context, remoteContactID, newPersonID, displayName string) error {
	return s.WithTx(ctx, func(tx *sql.Tx) error {
		var oldPersonID, oldName, contactName string
		if err := tx.QueryRowContext(ctx, `
			SELECT pi.person_id, p.display_name, rc.display_name
			FROM person_identities pi
			JOIN persons p ON p.id = pi.person_id
			JOIN remote_contacts rc ON rc.id = pi.remote_contact_id
			WHERE pi.remote_contact_id = ?
		`, remoteContactID).Scan(&oldPersonID, &oldName, &contactName); err != nil {
			return err
		}
		var identities int
		if err := tx.QueryRowContext(ctx, `
			SELECT COUNT(1) FROM person_identities WHERE person_id = ?
		`, oldPersonID).Scan(&identities); err != nil {
			return err
		}
		if identities <= 1 {
			return ErrLastIdentity
		}
		if strings.TrimSpace(displayName) == "" {
			displayName = contactName
		}
		if strings.TrimSpace(displayName) == "" {
			displayName = oldName
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO persons(id, display_name) VALUES(?, ?)
		`, newPersonID, displayName); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE person_identities SET person_id = ?, linked_by = 'manual' WHERE remote_contact_id = ?
		`, newPersonID, remoteContactID); err != nil {
			return err
		}
		a, b := minID(oldPersonID, newPersonID), maxID(oldPersonID, newPersonID)
		_, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO merge_blocks(person_a_id, person_b_id) VALUES(?, ?)
		`, a, b)
		return err
	})
}

// DeleteOrphanPersons removes persons that have no linked identities and
// returns how many were deleted.
func (s *Store) DeleteOrphanPersons(ctx context.Context) (int64, error) {
	var n int64
	err := s.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			DELETE FROM persons
			WHERE id NOT IN (SELECT person_id FROM person_identities)
		`)
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		_, err = tx.ExecContext(ctx, `
			DELETE FROM merge_blocks
			WHERE person_a_id NOT IN (SELECT id FROM persons)
			   OR person_b_id NOT IN (SELECT id FROM persons)
		`)
		return err
	})
	return n, err
}

func (s *Store) IsMergeBlocked(ctx context.Context, a, b string) (bool, error) {
	x, y := minID(a, b), maxID(a, b)
	var n int
	err := s.DB.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM merge_blocks WHERE person_a_id = ? AND person_b_id = ?
	`, x, y).Scan(&n)
	return n > 0, err
}

func (s *Store) UpsertMergeSuggestion(ctx context.Context, sug MergeSuggestion) error {
	a, b := minID(sug.PersonAID, sug.PersonBID), maxID(sug.PersonAID, sug.PersonBID)
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO merge_suggestions(id, person_a_id, person_b_id, reason, score, status)
		VALUES(?, ?, ?, ?, ?, 'pending')
		ON CONFLICT(person_a_id, person_b_id) DO UPDATE SET
			reason = excluded.reason,
			score = excluded.score
		WHERE merge_suggestions.status = 'pending'
	`, sug.ID, a, b, sug.Reason, sug.Score)
	return err
}

func (s *Store) ListMergeSuggestions(ctx context.Context) ([]MergeSuggestion, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, person_a_id, person_b_id, reason, score, status, created_at
		FROM merge_suggestions WHERE status = 'pending' ORDER BY score DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MergeSuggestion
	for rows.Next() {
		var m MergeSuggestion
		var created string
		if err := rows.Scan(&m.ID, &m.PersonAID, &m.PersonBID, &m.Reason, &m.Score, &m.Status, &created); err != nil {
			return nil, err
		}
		m.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) UpdateMergeSuggestionStatus(ctx context.Context, id, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE merge_suggestions SET status = ? WHERE id = ?`, status, id)
	return err
}

func (s *Store) ListPersonsForNameMatch(ctx context.Context, excludeID string) ([]Person, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, display_name, avatar_url, notes, created_at, updated_at FROM persons WHERE id != ?
	`, excludeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		p, err := scanPerson(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func minID(a, b string) string {
	if a < b {
		return a
	}
	return b
}

func maxID(a, b string) string {
	if a > b {
		return a
	}
	return b
}
