package store

import (
	"context"
	"database/sql"
	"time"
)

func scanRemoteContact(row interface{ Scan(dest ...any) error }) (RemoteContact, error) {
	var c RemoteContact
	var created, updated string
	err := row.Scan(
		&c.ID, &c.AccountID, &c.Network, &c.RemoteID, &c.DisplayName,
		&c.PhoneE164, &c.Username, &c.AvatarURL, &c.MetaJSON, &created, &updated,
	)
	if err != nil {
		return c, err
	}
	c.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	c.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return c, nil
}

func (s *Store) UpsertRemoteContact(ctx context.Context, c RemoteContact) (RemoteContact, bool, error) {
	if c.MetaJSON == "" {
		c.MetaJSON = "{}"
	}
	var existingID string
	err := s.DB.QueryRowContext(ctx, `
		SELECT id FROM remote_contacts WHERE network = ? AND account_id = ? AND remote_id = ?
	`, c.Network, c.AccountID, c.RemoteID).Scan(&existingID)

	created := false
	if err == sql.ErrNoRows {
		created = true
		_, err = s.DB.ExecContext(ctx, `
			INSERT INTO remote_contacts(id, account_id, network, remote_id, display_name, phone_e164, username, avatar_url, meta_json)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, c.ID, c.AccountID, c.Network, c.RemoteID, c.DisplayName, c.PhoneE164, c.Username, c.AvatarURL, c.MetaJSON)
		if err != nil {
			return c, false, err
		}
		return c, true, nil
	}
	if err != nil {
		return c, false, err
	}
	// Partial updates (e.g. a contact stub derived from a message) must not
	// erase details learned from a full contact sync.
	_, err = s.DB.ExecContext(ctx, `
		UPDATE remote_contacts SET
			display_name = CASE WHEN ? != '' THEN ? ELSE display_name END,
			phone_e164 = COALESCE(?, phone_e164),
			username = COALESCE(?, username),
			avatar_url = COALESCE(?, avatar_url),
			meta_json = CASE WHEN ? != '{}' THEN ? ELSE meta_json END,
			updated_at = ?
		WHERE id = ?
	`, c.DisplayName, c.DisplayName, c.PhoneE164, c.Username, c.AvatarURL, c.MetaJSON, c.MetaJSON, nowUTC(), existingID)
	if err != nil {
		return c, false, err
	}
	stored, err := s.GetRemoteContact(ctx, existingID)
	return stored, created, err
}

func (s *Store) GetRemoteContact(ctx context.Context, id string) (RemoteContact, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT id, account_id, network, remote_id, display_name, phone_e164, username, avatar_url, meta_json, created_at, updated_at
		FROM remote_contacts WHERE id = ?
	`, id)
	return scanRemoteContact(row)
}

func (s *Store) GetRemoteContactByRemote(ctx context.Context, network, accountID, remoteID string) (RemoteContact, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT id, account_id, network, remote_id, display_name, phone_e164, username, avatar_url, meta_json, created_at, updated_at
		FROM remote_contacts WHERE network = ? AND account_id = ? AND remote_id = ?
	`, network, accountID, remoteID)
	return scanRemoteContact(row)
}

func (s *Store) FindRemoteContactsByUsername(ctx context.Context, username string) ([]RemoteContact, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, account_id, network, remote_id, display_name, phone_e164, username, avatar_url, meta_json, created_at, updated_at
		FROM remote_contacts WHERE username = ? COLLATE NOCASE
	`, username)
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

func (s *Store) FindRemoteContactsByPhone(ctx context.Context, phoneE164 string) ([]RemoteContact, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, account_id, network, remote_id, display_name, phone_e164, username, avatar_url, meta_json, created_at, updated_at
		FROM remote_contacts WHERE phone_e164 = ?
	`, phoneE164)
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

func (s *Store) ListRemoteContacts(ctx context.Context) ([]RemoteContact, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, account_id, network, remote_id, display_name, phone_e164, username, avatar_url, meta_json, created_at, updated_at
		FROM remote_contacts ORDER BY display_name
	`)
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
