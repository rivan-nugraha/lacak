CREATE TABLE source_messages (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    chat_jid TEXT NOT NULL,
    message_id TEXT NOT NULL,
    sender_identity TEXT NOT NULL,
    timestamp_utc TEXT NOT NULL,
    text_original TEXT NOT NULL,
    reply_source_key TEXT,
    revision INTEGER NOT NULL DEFAULT 1 CHECK (revision > 0),
    received_at TEXT NOT NULL,
    UNIQUE (account_id, chat_jid, message_id)
);

CREATE TABLE reports (
    report_id TEXT PRIMARY KEY,
    source_message_id TEXT NOT NULL UNIQUE REFERENCES source_messages(id),
    report_date TEXT,
    report_time TEXT,
    timezone TEXT NOT NULL,
    kecamatan TEXT,
    kelurahan TEXT,
    condition_status TEXT,
    incident_type TEXT,
    location TEXT,
    incident_at TEXT,
    incident_time_text TEXT,
    damage TEXT,
    handling TEXT,
    missing_fields TEXT NOT NULL DEFAULT '[]',
    lifecycle TEXT NOT NULL CHECK (lifecycle IN ('DRAFT', 'NEEDS_REVIEW', 'COMMITTED')),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE attachments (
    attachment_id TEXT PRIMARY KEY,
    source_message_id TEXT NOT NULL REFERENCES source_messages(id),
    report_id TEXT REFERENCES reports(report_id),
    mime_type TEXT NOT NULL,
    byte_size INTEGER NOT NULL CHECK (byte_size >= 0),
    sha256 TEXT,
    private_storage_key TEXT,
    storage_status TEXT NOT NULL CHECK (storage_status IN ('PENDING', 'READY', 'FAILED', 'UNASSIGNED')),
    created_at TEXT NOT NULL
);

CREATE TABLE report_revisions (
    report_id TEXT NOT NULL REFERENCES reports(report_id),
    version INTEGER NOT NULL,
    actor_id TEXT,
    reason TEXT,
    before_json TEXT,
    after_json TEXT NOT NULL,
    source_reference TEXT,
    PRIMARY KEY (report_id, version)
);

CREATE TABLE sync_changes (
    change_id INTEGER PRIMARY KEY AUTOINCREMENT,
    entity_type TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    operation TEXT NOT NULL CHECK (operation IN ('UPSERT', 'TOMBSTONE')),
    payload TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE audit_events (
    event_id TEXT PRIMARY KEY,
    actor_id TEXT NOT NULL,
    action TEXT NOT NULL,
    resource_id TEXT NOT NULL,
    before_hash TEXT,
    after_hash TEXT,
    timestamp TEXT NOT NULL,
    correlation_id TEXT NOT NULL
);
