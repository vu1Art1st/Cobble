PRAGMA user_version = 6;

CREATE TABLE dsh_sessions (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    format_version INTEGER NOT NULL CHECK (format_version = 4),
    source_log_relative_path TEXT NOT NULL
        CHECK (length(source_log_relative_path) BETWEEN 1 AND 1024),
    source_size_bytes INTEGER NOT NULL CHECK (source_size_bytes >= 0),
    source_sha256 TEXT NOT NULL
        CHECK (length(source_sha256) = 64 AND source_sha256 NOT GLOB '*[^0-9a-f]*'),
    status TEXT NOT NULL CHECK (status IN ('active', 'completed', 'error', 'interrupted')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;

CREATE TABLE dsh_session_cursors (
    session_id TEXT PRIMARY KEY REFERENCES dsh_sessions (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    last_seq INTEGER NOT NULL CHECK (last_seq >= -1),
    last_event_hash TEXT NOT NULL
        CHECK (length(last_event_hash) = 64 AND last_event_hash NOT GLOB '*[^0-9a-f]*'),
    updated_at TEXT NOT NULL
) STRICT;

CREATE TABLE dsh_session_events (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES dsh_sessions (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    seq INTEGER NOT NULL CHECK (seq >= 0),
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 128),
    event_time_ms INTEGER NOT NULL CHECK (event_time_ms >= 0),
    payload_sha256 TEXT NOT NULL
        CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    meta_json TEXT NOT NULL CHECK (json_valid(meta_json)),
    prev_hash TEXT CHECK (prev_hash IS NULL OR length(prev_hash) = 64),
    event_hash TEXT NOT NULL UNIQUE
        CHECK (length(event_hash) = 64 AND event_hash NOT GLOB '*[^0-9a-f]*'),
    mirrored_at TEXT NOT NULL,
    UNIQUE (session_id, seq)
) STRICT;

CREATE INDEX dsh_session_events_session_seq_idx
    ON dsh_session_events (session_id, seq);

CREATE TRIGGER dsh_session_events_reject_update
BEFORE UPDATE ON dsh_session_events
BEGIN
    SELECT RAISE(ABORT, 'DSH Session mirror events are append-only');
END;

CREATE TRIGGER dsh_session_events_reject_delete
BEFORE DELETE ON dsh_session_events
BEGIN
    SELECT RAISE(ABORT, 'DSH Session mirror events are append-only');
END;
