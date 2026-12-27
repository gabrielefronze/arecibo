package store

import (
	"context"
	"database/sql"
	"time"
)

type MediaFile struct {
	ID        string
	AccountID string
	Path      string
	MIME      string
	Filename  string
	Size      int64
	CreatedAt time.Time
}

func (s *Store) InsertMediaFile(ctx context.Context, m MediaFile) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO media_files(id, account_id, path, mime, filename, size)
		VALUES(?, ?, ?, ?, ?, ?)
	`, m.ID, m.AccountID, m.Path, m.MIME, m.Filename, m.Size)
	return err
}

func (s *Store) GetMediaFile(ctx context.Context, id string) (MediaFile, error) {
	var m MediaFile
	var created string
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, account_id, path, mime, filename, size, created_at
		FROM media_files WHERE id = ?
	`, id).Scan(&m.ID, &m.AccountID, &m.Path, &m.MIME, &m.Filename, &m.Size, &created)
	if err != nil {
		return m, err
	}
	m.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return m, nil
}

func (s *Store) LatestDirectMessage(ctx context.Context, personID string) (Message, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT m.id, m.conversation_id, m.account_id, m.network, m.remote_message_id, m.remote_chat_id,
			m.sender_remote_id, m.direction, m.text, m.attachments_json, m.reply_to_remote_id, m.sent_at, m.raw_json, m.created_at,
			m.edited_at, m.deleted_at, m.reactions_json, m.receipt_status, m.album_id, m.sender_name
		FROM messages m
		JOIN conversations c ON c.id = m.conversation_id
		JOIN person_identities pi ON pi.remote_contact_id = c.remote_contact_id
		WHERE pi.person_id = ? AND c.kind = 'direct'
		ORDER BY m.sent_at DESC, m.id DESC
		LIMIT 1
	`, personID)
	msg, err := scanMessageRow(row)
	if err == sql.ErrNoRows {
		return Message{}, err
	}
	return msg, err
}
