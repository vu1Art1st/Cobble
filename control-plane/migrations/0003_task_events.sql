PRAGMA user_version = 3;

CREATE TABLE session_events (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    seq INTEGER NOT NULL CHECK (seq > 0),
    kind TEXT NOT NULL CHECK (length(trim(kind)) BETWEEN 1 AND 128),
    actor TEXT NOT NULL CHECK (length(trim(actor)) BETWEEN 1 AND 64),
    payload_json TEXT NOT NULL CHECK (json_valid(payload_json)),
    payload_sha256 TEXT NOT NULL
        CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at TEXT NOT NULL,
    UNIQUE (task_id, seq)
) STRICT;

CREATE INDEX session_events_case_created_at_idx
    ON session_events (case_id, created_at DESC);

CREATE INDEX session_events_task_seq_idx
    ON session_events (task_id, seq);

CREATE TRIGGER session_events_reject_update
BEFORE UPDATE ON session_events
BEGIN
    SELECT RAISE(ABORT, 'session events are append-only');
END;

CREATE TRIGGER session_events_reject_delete
BEFORE DELETE ON session_events
BEGIN
    SELECT RAISE(ABORT, 'session events are append-only');
END;
