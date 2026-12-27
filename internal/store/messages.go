package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const messageSelectCols = `
	id, conversation_id, account_id, network, remote_message_id, remote_chat_id,
	sender_remote_id, direction, text, attachments_json, reply_to_remote_id, sent_at, raw_json, created_at,
	edited_at, deleted_at, reactions_json, receipt_status, album_id, sender_name
`

func scanMessageRow(row interface{ Scan(dest ...any) error }) (Message, error) {
	var m Message
	var sentAt, created string
	var edited, deleted, album sql.NullString
	err := row.Scan(
		&m.ID, &m.ConversationID, &m.AccountID, &m.Network, &m.RemoteMessageID, &m.RemoteChatID,
		&m.SenderRemoteID, &m.Direction, &m.Text, &m.AttachmentsJSON, &m.ReplyToRemoteID,
		&sentAt, &m.RawJSON, &created,
		&edited, &deleted, &m.ReactionsJSON, &m.ReceiptStatus, &album, &m.SenderName,
	)
	if err != nil {
		return m, err
	}
	m.SentAt, _ = time.Parse(time.RFC3339Nano, sentAt)
	m.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	if edited.Valid && edited.String != "" {
		t, err := time.Parse(time.RFC3339Nano, edited.String)
		if err == nil {
			m.EditedAt = &t
		}
	}
	if deleted.Valid && deleted.String != "" {
		t, err := time.Parse(time.RFC3339Nano, deleted.String)
		if err == nil {
			m.DeletedAt = &t
		}
	}
	if album.Valid && album.String != "" {
		a := album.String
		m.AlbumID = &a
	}
	if m.ReactionsJSON == "" {
		m.ReactionsJSON = "[]"
	}
	return m, nil
}

func (s *Store) InsertMessage(ctx context.Context, m Message) (inserted bool, err error) {
	if m.AttachmentsJSON == "" {
		m.AttachmentsJSON = "[]"
	}
	if m.ReactionsJSON == "" {
		m.ReactionsJSON = "[]"
	}
	res, err := s.DB.ExecContext(ctx, `
		INSERT OR IGNORE INTO messages(
			id, conversation_id, account_id, network, remote_message_id, remote_chat_id,
			sender_remote_id, direction, text, attachments_json, reply_to_remote_id, sent_at, raw_json,
			edited_at, deleted_at, reactions_json, receipt_status, album_id, sender_name
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, m.ID, m.ConversationID, m.AccountID, m.Network, m.RemoteMessageID, m.RemoteChatID,
		m.SenderRemoteID, m.Direction, m.Text, m.AttachmentsJSON, m.ReplyToRemoteID,
		m.SentAt.UTC().Format(time.RFC3339Nano), m.RawJSON,
		nullTime(m.EditedAt), nullTime(m.DeletedAt), m.ReactionsJSON, m.ReceiptStatus, m.AlbumID, m.SenderName)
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
		SELECT `+messageSelectCols+`
		FROM messages WHERE id = ?
	`, id)
	return scanMessageRow(row)
}

func (s *Store) GetMessageByRemote(ctx context.Context, accountID, network, remoteMessageID string) (Message, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT `+messageSelectCols+`
		FROM messages WHERE account_id = ? AND network = ? AND remote_message_id = ?
	`, accountID, network, remoteMessageID)
	return scanMessageRow(row)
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
			m.sender_remote_id, m.direction, m.text, m.attachments_json, m.reply_to_remote_id, m.sent_at, m.raw_json, m.created_at,
			m.edited_at, m.deleted_at, m.reactions_json, m.receipt_status, m.album_id, m.sender_name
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
	return scanMessages(rows)
}

func (s *Store) ConversationTimeline(ctx context.Context, conversationID string, before *TimelineCursor, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = 50
	}
	args := []any{conversationID}
	cursorSQL := ""
	if before != nil {
		cursorSQL = `AND (m.sent_at < ? OR (m.sent_at = ? AND m.id < ?))`
		ts := before.SentAt.UTC().Format(time.RFC3339Nano)
		args = append(args, ts, ts, before.ID)
	}
	args = append(args, limit)
	q := fmt.Sprintf(`
		SELECT %s
		FROM messages m
		WHERE m.conversation_id = ? %s
		ORDER BY m.sent_at DESC, m.id DESC
		LIMIT ?
	`, prefixedMessageCols("m"), cursorSQL)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

func prefixedMessageCols(alias string) string {
	parts := strings.Split(strings.ReplaceAll(messageSelectCols, "\n", " "), ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, alias+"."+p)
	}
	return strings.Join(out, ", ")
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
		SELECT `+prefixedMessageCols("m")+`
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
		SELECT `+messageSelectCols+`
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
		SELECT `+messageSelectCols+`
		FROM messages
		WHERE account_id = ? AND remote_chat_id = ?
		ORDER BY sent_at ASC, id ASC
		LIMIT 1
	`, accountID, remoteChatID)
	return scanMessageRow(row)
}

func (s *Store) MessagesForChatBefore(ctx context.Context, accountID, remoteChatID string, before time.Time, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = 50
	}
	args := []any{accountID, remoteChatID}
	cursorSQL := ""
	if !before.IsZero() {
		cursorSQL = `AND sent_at < ?`
		args = append(args, before.UTC().Format(time.RFC3339Nano))
	}
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, `
		SELECT `+messageSelectCols+`
		FROM messages
		WHERE account_id = ? AND remote_chat_id = ? `+cursorSQL+`
		ORDER BY sent_at DESC, id DESC
		LIMIT ?
	`, args...)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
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

func (s *Store) ApplyMessageUpdate(ctx context.Context, accountID, network, remoteMessageID string, text *string, editedAt *time.Time, deletedAt *time.Time, reactionsJSON *string) (Message, error) {
	m, err := s.GetMessageByRemote(ctx, accountID, network, remoteMessageID)
	if err != nil {
		return m, err
	}
	if text != nil {
		m.Text = *text
		_, _ = s.DB.ExecContext(ctx, `UPDATE messages_fts SET text = ? WHERE message_id = ?`, m.Text, m.ID)
	}
	if editedAt != nil {
		m.EditedAt = editedAt
	}
	if deletedAt != nil {
		m.DeletedAt = deletedAt
		m.Text = ""
		_, _ = s.DB.ExecContext(ctx, `UPDATE messages_fts SET text = ? WHERE message_id = ?`, "", m.ID)
	}
	if reactionsJSON != nil {
		m.ReactionsJSON = *reactionsJSON
	}
	_, err = s.DB.ExecContext(ctx, `
		UPDATE messages SET text = ?, edited_at = ?, deleted_at = ?, reactions_json = ? WHERE id = ?
	`, m.Text, nullTime(m.EditedAt), nullTime(m.DeletedAt), m.ReactionsJSON, m.ID)
	return m, err
}

func (s *Store) SetReceiptStatus(ctx context.Context, accountID, network, remoteMessageID, status string) (Message, error) {
	m, err := s.GetMessageByRemote(ctx, accountID, network, remoteMessageID)
	if err != nil {
		return m, err
	}
	if receiptRank(status) < receiptRank(m.ReceiptStatus) {
		return m, nil
	}
	m.ReceiptStatus = status
	_, err = s.DB.ExecContext(ctx, `UPDATE messages SET receipt_status = ? WHERE id = ?`, status, m.ID)
	return m, err
}

func (s *Store) MarkOutboundReadUpTo(ctx context.Context, accountID, remoteChatID, maxRemoteID, status string) error {
	maxID, err := strconv.Atoi(maxRemoteID)
	if err != nil {
		_, err = s.SetReceiptStatus(ctx, accountID, "", maxRemoteID, status)
		return err
	}
	_, err = s.DB.ExecContext(ctx, `
		UPDATE messages SET receipt_status = ?
		WHERE account_id = ? AND remote_chat_id = ? AND direction = 'outbound'
		  AND CAST(remote_message_id AS INTEGER) > 0
		  AND CAST(remote_message_id AS INTEGER) <= ?
		  AND (receipt_status = '' OR receipt_status = 'sent' OR receipt_status = 'delivered' OR ? = 'read')
	`, status, accountID, remoteChatID, maxID, status)
	return err
}

func receiptRank(status string) int {
	switch status {
	case "read":
		return 3
	case "delivered":
		return 2
	case "sent":
		return 1
	default:
		return 0
	}
}

func (s *Store) LatestConversationMessage(ctx context.Context, conversationID string) (Message, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT `+messageSelectCols+`
		FROM messages WHERE conversation_id = ?
		ORDER BY sent_at DESC, id DESC
		LIMIT 1
	`, conversationID)
	return scanMessageRow(row)
}
