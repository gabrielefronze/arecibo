-- +goose Up
ALTER TABLE accounts ADD COLUMN desired_running INTEGER NOT NULL DEFAULT 0;

ALTER TABLE messages ADD COLUMN edited_at TEXT;
ALTER TABLE messages ADD COLUMN deleted_at TEXT;
ALTER TABLE messages ADD COLUMN reactions_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE messages ADD COLUMN receipt_status TEXT NOT NULL DEFAULT '';
ALTER TABLE messages ADD COLUMN album_id TEXT;
ALTER TABLE messages ADD COLUMN sender_name TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE messages DROP COLUMN sender_name;
ALTER TABLE messages DROP COLUMN album_id;
ALTER TABLE messages DROP COLUMN receipt_status;
ALTER TABLE messages DROP COLUMN reactions_json;
ALTER TABLE messages DROP COLUMN deleted_at;
ALTER TABLE messages DROP COLUMN edited_at;
ALTER TABLE accounts DROP COLUMN desired_running;
