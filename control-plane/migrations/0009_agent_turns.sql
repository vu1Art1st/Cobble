PRAGMA user_version = 9;

CREATE TABLE agent_sessions (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    role TEXT NOT NULL
        CHECK (
            role IN (
                'planner',
                'device_worker',
                'static_worker',
                'network_worker',
                'summarizer',
                'reporter'
            )
        ),
    status TEXT NOT NULL
        CHECK (status IN ('running', 'completed', 'failed', 'interrupted')),
    last_context_plan_id TEXT REFERENCES context_plans (id),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    last_run_at TEXT
) STRICT;

CREATE INDEX agent_sessions_case_task_created_at_idx
    ON agent_sessions (case_id, task_id, created_at DESC);

CREATE INDEX agent_sessions_status_updated_at_idx
    ON agent_sessions (status, updated_at DESC);

CREATE TRIGGER agent_sessions_preserve_identity
BEFORE UPDATE OF id, case_id, task_id, schema_version, role ON agent_sessions
BEGIN
    SELECT RAISE(ABORT, 'agent session identity is immutable');
END;

CREATE TRIGGER agent_sessions_reject_delete
BEFORE DELETE ON agent_sessions
BEGIN
    SELECT RAISE(ABORT, 'agent session bindings are retained');
END;
