-- +goose Up
PRAGMA foreign_keys = ON;

CREATE TABLE accounts (
    id            TEXT PRIMARY KEY NOT NULL,
    network       TEXT NOT NULL,
    display_name  TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'disconnected',
    session_blob  BLOB,
    meta_json     TEXT NOT NULL DEFAULT '{}',
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX accounts_network_idx ON accounts(network);

CREATE TABLE remote_contacts (
    id            TEXT PRIMARY KEY NOT NULL,
    account_id    TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    network       TEXT NOT NULL,
    remote_id     TEXT NOT NULL,
    display_name  TEXT NOT NULL DEFAULT '',
    phone_e164    TEXT,
    username      TEXT,
    avatar_url    TEXT,
    meta_json     TEXT NOT NULL DEFAULT '{}',
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE(network, account_id, remote_id)
);

CREATE INDEX remote_contacts_phone_idx ON remote_contacts(phone_e164) WHERE phone_e164 IS NOT NULL;
CREATE INDEX remote_contacts_account_idx ON remote_contacts(account_id);

CREATE TABLE persons (
    id            TEXT PRIMARY KEY NOT NULL,
    display_name  TEXT NOT NULL DEFAULT '',
    avatar_url    TEXT,
    notes         TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE person_identities (
    person_id          TEXT NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    remote_contact_id  TEXT NOT NULL REFERENCES remote_contacts(id) ON DELETE CASCADE,
    linked_by          TEXT NOT NULL DEFAULT 'auto', -- auto | manual
    created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (remote_contact_id)
);

CREATE INDEX person_identities_person_idx ON person_identities(person_id);

CREATE TABLE merge_blocks (
    person_a_id  TEXT NOT NULL,
    person_b_id  TEXT NOT NULL,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (person_a_id, person_b_id),
    CHECK (person_a_id < person_b_id)
);

CREATE TABLE merge_suggestions (
    id            TEXT PRIMARY KEY NOT NULL,
    person_a_id   TEXT NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    person_b_id   TEXT NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
    reason        TEXT NOT NULL,
    score         REAL NOT NULL DEFAULT 0,
    status        TEXT NOT NULL DEFAULT 'pending', -- pending | accepted | dismissed
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE(person_a_id, person_b_id)
);

CREATE TABLE conversations (
    id               TEXT PRIMARY KEY NOT NULL,
    account_id       TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    network          TEXT NOT NULL,
    remote_chat_id   TEXT NOT NULL,
    kind             TEXT NOT NULL DEFAULT 'direct', -- direct | group
    title            TEXT NOT NULL DEFAULT '',
    remote_contact_id TEXT REFERENCES remote_contacts(id) ON DELETE SET NULL,
    last_message_at  TEXT,
    unread_count     INTEGER NOT NULL DEFAULT 0,
    created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE(network, account_id, remote_chat_id)
);

CREATE INDEX conversations_contact_idx ON conversations(remote_contact_id);
CREATE INDEX conversations_last_msg_idx ON conversations(last_message_at);

CREATE TABLE messages (
    id                  TEXT PRIMARY KEY NOT NULL,
    conversation_id     TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    account_id          TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    network             TEXT NOT NULL,
    remote_message_id   TEXT NOT NULL,
    remote_chat_id      TEXT NOT NULL,
    sender_remote_id    TEXT NOT NULL DEFAULT '',
    direction           TEXT NOT NULL, -- inbound | outbound
    text                TEXT NOT NULL DEFAULT '',
    attachments_json    TEXT NOT NULL DEFAULT '[]',
    reply_to_remote_id  TEXT,
    sent_at             TEXT NOT NULL,
    raw_json            TEXT,
    created_at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE(network, account_id, remote_message_id)
);

CREATE INDEX messages_conv_sent_idx ON messages(conversation_id, sent_at, id);
CREATE INDEX messages_sent_idx ON messages(sent_at, id);

CREATE VIRTUAL TABLE messages_fts USING fts5(
    message_id UNINDEXED,
    text,
    content='',
    contentless_delete=1
);

CREATE TABLE app_meta (
    key    TEXT PRIMARY KEY NOT NULL,
    value  TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS messages_fts;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS conversations;
DROP TABLE IF EXISTS merge_suggestions;
DROP TABLE IF EXISTS merge_blocks;
DROP TABLE IF EXISTS person_identities;
DROP TABLE IF EXISTS persons;
DROP TABLE IF EXISTS remote_contacts;
DROP TABLE IF EXISTS accounts;
DROP TABLE IF EXISTS app_meta;
