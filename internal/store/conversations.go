package store

import (
	"context"
	"database/sql"
	"time"
)

func scanConversation(row interface{ Scan(dest ...any) error }) (Conversation, error) {
	var c Conversation
	var created, updated string
	var lastAt sql.NullString
	err := row.Scan(
		&c.ID, &c.AccountID, &c.Network, &c.RemoteChatID, &c.Kind, &c.Title,
		&c.RemoteContactID, &lastAt, &c.UnreadCount, &created, &updated,
	)
	if err != nil {
		return c, err
	}
	c.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	c.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	if lastAt.Valid {
		t, err := time.Parse(time.RFC3339Nano, lastAt.String)
		if err == nil {
			c.LastMessageAt = &t
		}
	}
	return c, nil
}

func (s *Store) UpsertConversation(ctx context.Context, c Conversation) (Conversation, error) {
	var existingID string
	err := s.DB.QueryRowContext(ctx, `
		SELECT id FROM conversations WHERE network = ? AND account_id = ? AND remote_chat_id = ?
	`, c.Network, c.AccountID, c.RemoteChatID).Scan(&existingID)
	if err == sql.ErrNoRows {
		_, err = s.DB.ExecContext(ctx, `
			INSERT INTO conversations(id, account_id, network, remote_chat_id, kind, title, remote_contact_id, last_message_at, unread_count)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, c.ID, c.AccountID, c.Network, c.RemoteChatID, c.Kind, c.Title, c.RemoteContactID, nullTime(c.LastMessageAt), c.UnreadCount)
		return c, err
	}
	if err != nil {
		return c, err
	}
	c.ID = existingID
	_, err = s.DB.ExecContext(ctx, `
		UPDATE conversations SET
			kind = ?, title = ?, remote_contact_id = COALESCE(?, remote_contact_id),
			updated_at = ?
		WHERE id = ?
	`, c.Kind, c.Title, c.RemoteContactID, nowUTC(), c.ID)
	return c, err
}

func (s *Store) GetConversation(ctx context.Context, id string) (Conversation, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT id, account_id, network, remote_chat_id, kind, title, remote_contact_id, last_message_at, unread_count, created_at, updated_at
		FROM conversations WHERE id = ?
	`, id)
	return scanConversation(row)
}

func (s *Store) GetConversationByRemote(ctx context.Context, network, accountID, remoteChatID string) (Conversation, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT id, account_id, network, remote_chat_id, kind, title, remote_contact_id, last_message_at, unread_count, created_at, updated_at
		FROM conversations WHERE network = ? AND account_id = ? AND remote_chat_id = ?
	`, network, accountID, remoteChatID)
	return scanConversation(row)
}

func (s *Store) TouchConversation(ctx context.Context, id string, sentAt time.Time, incrementUnread bool) error {
	if incrementUnread {
		_, err := s.DB.ExecContext(ctx, `
			UPDATE conversations SET last_message_at = ?, unread_count = unread_count + 1, updated_at = ? WHERE id = ?
		`, sentAt.UTC().Format(time.RFC3339Nano), nowUTC(), id)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `
		UPDATE conversations SET last_message_at = ?, updated_at = ? WHERE id = ?
	`, sentAt.UTC().Format(time.RFC3339Nano), nowUTC(), id)
	return err
}

func (s *Store) ResetUnread(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE conversations SET unread_count = 0, updated_at = ? WHERE id = ?
	`, nowUTC(), id)
	return err
}

func (s *Store) ResetUnreadForPerson(ctx context.Context, personID string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE conversations SET unread_count = 0, updated_at = ?
		WHERE id IN (
			SELECT c.id FROM conversations c
			JOIN person_identities pi ON pi.remote_contact_id = c.remote_contact_id
			WHERE pi.person_id = ? AND c.kind = 'direct'
		)
	`, nowUTC(), personID)
	return err
}

func (s *Store) ListDirectConversationsForPerson(ctx context.Context, personID string) ([]Conversation, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT c.id, c.account_id, c.network, c.remote_chat_id, c.kind, c.title, c.remote_contact_id, c.last_message_at, c.unread_count, c.created_at, c.updated_at
		FROM conversations c
		JOIN person_identities pi ON pi.remote_contact_id = c.remote_contact_id
		WHERE pi.person_id = ? AND c.kind = 'direct'
		ORDER BY c.last_message_at DESC
	`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Conversation
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) ListGroups(ctx context.Context) ([]Conversation, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, account_id, network, remote_chat_id, kind, title, remote_contact_id, last_message_at, unread_count, created_at, updated_at
		FROM conversations
		WHERE kind = 'group'
		ORDER BY last_message_at IS NULL, last_message_at DESC, title COLLATE NOCASE
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Conversation
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if out == nil {
		out = []Conversation{}
	}
	return out, rows.Err()
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}
