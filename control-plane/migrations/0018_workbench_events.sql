PRAGMA user_version = 18;

CREATE TABLE workbench_stream_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    stream_epoch TEXT NOT NULL CHECK (length(trim(stream_epoch)) BETWEEN 16 AND 128),
    last_seq INTEGER NOT NULL CHECK (last_seq >= 0),
    updated_at TEXT NOT NULL
) STRICT;

INSERT INTO workbench_stream_state (
    id, schema_version, stream_epoch, last_seq, updated_at
) VALUES (
    1,
    '1.0',
    'epoch_' || lower(hex(randomblob(16))),
    0,
    strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
);

CREATE TABLE workbench_events (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    stream_epoch TEXT NOT NULL,
    seq INTEGER NOT NULL CHECK (seq > 0),
    scope_kind TEXT NOT NULL CHECK (scope_kind IN ('global', 'project', 'case', 'session', 'task')),
    project_id TEXT,
    challenge_id TEXT,
    case_id TEXT,
    session_id TEXT,
    task_id TEXT,
    subject_type TEXT NOT NULL CHECK (length(trim(subject_type)) BETWEEN 1 AND 64),
    subject_id TEXT NOT NULL CHECK (length(trim(subject_id)) BETWEEN 1 AND 256),
    correlation_id TEXT NOT NULL CHECK (length(trim(correlation_id)) BETWEEN 1 AND 256),
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 128),
    payload_json TEXT NOT NULL CHECK (json_valid(payload_json)),
    payload_sha256 TEXT NOT NULL
        CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at TEXT NOT NULL,
    UNIQUE (stream_epoch, seq)
) STRICT;

CREATE INDEX workbench_events_scope_seq_idx
    ON workbench_events (scope_kind, project_id, challenge_id, case_id, session_id, task_id, seq);

CREATE INDEX workbench_events_type_seq_idx
    ON workbench_events (event_type, seq);

CREATE TRIGGER workbench_events_reject_update
BEFORE UPDATE ON workbench_events
BEGIN
    SELECT RAISE(ABORT, 'workbench events are append-only');
END;

CREATE TRIGGER workbench_events_reject_delete
BEFORE DELETE ON workbench_events
BEGIN
    SELECT RAISE(ABORT, 'workbench events are append-only');
END;
