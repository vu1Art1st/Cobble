PRAGMA user_version = 10;

CREATE TABLE task_checkpoints (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    generation INTEGER NOT NULL CHECK (generation > 0),
    reason TEXT NOT NULL
        CHECK (reason IN ('turn', 'context_blocked', 'failure', 'manual', 'wrap_up')),
    task_state TEXT NOT NULL,
    last_event_seq INTEGER NOT NULL CHECK (last_event_seq >= 0),
    agent_session_id TEXT REFERENCES agent_sessions (id),
    context_plan_id TEXT REFERENCES context_plans (id),
    payload_json TEXT NOT NULL CHECK (json_valid(payload_json)),
    payload_sha256 TEXT NOT NULL
        CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at TEXT NOT NULL,
    UNIQUE (task_id, generation)
) STRICT;

CREATE INDEX task_checkpoints_task_generation_idx
    ON task_checkpoints (task_id, generation DESC);

CREATE INDEX task_checkpoints_case_created_at_idx
    ON task_checkpoints (case_id, created_at DESC);

CREATE TRIGGER task_checkpoints_reject_update
BEFORE UPDATE ON task_checkpoints
BEGIN
    SELECT RAISE(ABORT, 'task checkpoints are immutable');
END;

CREATE TRIGGER task_checkpoints_reject_delete
BEFORE DELETE ON task_checkpoints
BEGIN
    SELECT RAISE(ABORT, 'task checkpoints are immutable');
END;
