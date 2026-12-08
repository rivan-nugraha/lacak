CREATE TABLE source_photos (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    chat_jid TEXT NOT NULL,
    message_id TEXT NOT NULL,
    sender_identity TEXT NOT NULL,
    source_message_id TEXT REFERENCES source_messages(id),
    timestamp_utc TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    content BLOB NOT NULL,
    UNIQUE (account_id, chat_jid, message_id)
);
