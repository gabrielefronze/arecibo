package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func scanMessage(row interface{ Scan(dest ...any) error }) (Message, error) {
	var m Message
	var created string
	err := row.Scan(
		&m.ID, &m.ConversationID, &m.AccountID, &m.Network, &m.RemoteMessageID, &m.RemoteChatID,
		&m.SenderRemoteID, &m.Direction, &m.Text, &m.AttachmentsJSON, &m.ReplyToRemoteID,
		&m.SentAt, &m.RawJSON, &created,
	)
	if err != nil {
		return m, err
	}
	// SentAt may come as string from SQLite depending on driver; handle both.
	switch v := any(m.SentAt).(type) {
	case time.Time:
		m.SentAt = v
	}
	m.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return m, nil
}

func (s *Store) InsertMessage(ctx context.Context, m Message) (inserted bool, err error) {
	if m.AttachmentsJSON == "" {
		m.AttachmentsJSON = "[]"
	}
	res, err := s.DB.ExecContext(ctx, `
		INSERT OR IGNORE INTO messages(
			id, conversation_id, account_id, network, remote_message_id, remote_chat_id,
			sender_remote_id, direction, text, attachments_json, reply_to_remote_id, sent_at, raw_json
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, m.ID, m.ConversationID, m.AccountID, m.Network, m.RemoteMessageID, m.RemoteChatID,
		m.SenderRemoteID, m.Direction, m.Text, m.AttachmentsJSON, m.ReplyToRemoteID,
		m.SentAt.UTC().Format(time.RFC3339Nano), m.RawJSON)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	_, _ = s.DB.ExecContext(ctx, `
		INSERT INTO messages_fts(message_id, text) VALUES(?, ?)
	`, m.ID, m.Text)
	return true, nil
}

func (s *Store) GetMessage(ctx context.Context, id string) (Message, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT id, conversation_id, account_id, network, remote_message_id, remote_chat_id,
			sender_remote_id, direction, text, attachments_json, reply_to_remote_id, sent_at, raw_json, created_at
		FROM messages WHERE id = ?
	`, id)
	return scanMessageRow(row)
}

func scanMessageRow(row interface{ Scan(dest ...any) error }) (Message, error) {
	var m Message
	var sentAt, created string
	err := row.Scan(
		&m.ID, &m.ConversationID, &m.AccountID, &m.Network, &m.RemoteMessageID, &m.RemoteChatID,
		&m.SenderRemoteID, &m.Direction, &m.Text, &m.AttachmentsJSON, &m.ReplyToRemoteID,
		&sentAt, &m.RawJSON, &created,
	)
	if err != nil {
		return m, err
	}
	m.SentAt, _ = time.Parse(time.RFC3339Nano, sentAt)
	m.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return m, nil
}

type TimelineCursor struct {
	SentAt time.Time
	ID     string
}

func (s *Store) PersonTimeline(ctx context.Context, personID string, before *TimelineCursor, limit int, includeGroups bool) ([]Message, error) {
	if limit <= 0 {
		limit = 50
	}
	kindFilter := `AND c.kind = 'direct'`
	if includeGroups {
		kindFilter = ""
	}

	args := []any{personID}
	cursorSQL := ""
	if before != nil {
		cursorSQL = `AND (m.sent_at < ? OR (m.sent_at = ? AND m.id < ?))`
		ts := before.SentAt.UTC().Format(time.RFC3339Nano)
		args = append(args, ts, ts, before.ID)
	}
	args = append(args, limit)

	q := fmt.Sprintf(`
		SELECT m.id, m.conversation_id, m.account_id, m.network, m.remote_message_id, m.remote_chat_id,
			m.sender_remote_id, m.direction, m.text, m.attachments_json, m.reply_to_remote_id, m.sent_at, m.raw_json, m.created_at
		FROM messages m
		JOIN conversations c ON c.id = m.conversation_id
		JOIN person_identities pi ON pi.remote_contact_id = c.remote_contact_id
		WHERE pi.person_id = ? %s %s
		ORDER BY m.sent_at DESC, m.id DESC
		LIMIT ?
	`, kindFilter, cursorSQL)

	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessageRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) SearchMessages(ctx context.Context, query string, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = 50
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT m.id, m.conversation_id, m.account_id, m.network, m.remote_message_id, m.remote_chat_id,
			m.sender_remote_id, m.direction, m.text, m.attachments_json, m.reply_to_remote_id, m.sent_at, m.raw_json, m.created_at
		FROM messages_fts f
		JOIN messages m ON m.id = f.message_id
		WHERE messages_fts MATCH ?
		ORDER BY m.sent_at DESC
		LIMIT ?
	`, q, limit)
	if err != nil {
		return s.searchMessagesLike(ctx, q, limit)
	}
	out, err := scanMessages(rows)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return s.searchMessagesLike(ctx, q, limit)
	}
	return out, nil
}

func (s *Store) searchMessagesLike(ctx context.Context, q string, limit int) ([]Message, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, conversation_id, account_id, network, remote_message_id, remote_chat_id,
			sender_remote_id, direction, text, attachments_json, reply_to_remote_id, sent_at, raw_json, created_at
		FROM messages
		WHERE text LIKE ? OR attachments_json LIKE ?
		ORDER BY sent_at DESC
		LIMIT ?
	`, "%"+q+"%", "%"+q+"%", limit)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

func scanMessages(rows *sql.Rows) ([]Message, error) {
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessageRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if out == nil {
		out = []Message{}
	}
	return out, rows.Err()
}

func (s *Store) OldestMessageForChat(ctx context.Context, accountID, remoteChatID string) (Message, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT id, conversation_id, account_id, network, remote_message_id, remote_chat_id,
			sender_remote_id, direction, text, attachments_json, reply_to_remote_id, sent_at, raw_json, created_at
		FROM messages
		WHERE account_id = ? AND remote_chat_id = ?
		ORDER BY sent_at ASC, id ASC
		LIMIT 1
	`, accountID, remoteChatID)
	return scanMessageRow(row)
}

func (s *Store) MostRecentNetworkForPerson(ctx context.Context, personID string) (network, accountID, remoteChatID string, err error) {
	err = s.DB.QueryRowContext(ctx, `
		SELECT c.network, c.account_id, c.remote_chat_id
		FROM conversations c
		JOIN person_identities pi ON pi.remote_contact_id = c.remote_contact_id
		WHERE pi.person_id = ? AND c.kind = 'direct'
		ORDER BY c.last_message_at DESC
		LIMIT 1
	`, personID).Scan(&network, &accountID, &remoteChatID)
	if err == sql.ErrNoRows {
		return "", "", "", nil
	}
	return
}
