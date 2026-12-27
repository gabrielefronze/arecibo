-- +goose Up
CREATE TABLE media_files (
    id          TEXT PRIMARY KEY NOT NULL,
    account_id  TEXT NOT NULL DEFAULT '',
    path        TEXT NOT NULL,
    mime        TEXT NOT NULL DEFAULT 'application/octet-stream',
    filename    TEXT NOT NULL DEFAULT '',
    size        INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX media_files_account_idx ON media_files(account_id);

-- +goose Down
DROP TABLE IF EXISTS media_files;
