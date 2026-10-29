PRAGMA user_version = 11;

CREATE TABLE task_intents (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    sequence INTEGER NOT NULL CHECK (sequence > 0),
    lane TEXT NOT NULL CHECK (lane IN ('evidence', 'device', 'static', 'network')),
    worker_role TEXT NOT NULL
        CHECK (
            worker_role IN (
                'device_worker',
                'static_worker',
                'network_worker',
                'summarizer'
            )
        ),
    tool TEXT NOT NULL
        CHECK (tool IN ('case', 'device', 'frida', 'reverse', 'network', 'evidence')),
    action TEXT NOT NULL CHECK (length(trim(action)) BETWEEN 1 AND 64),
    reason TEXT NOT NULL CHECK (length(reason) <= 1000),
    arguments_json TEXT NOT NULL CHECK (json_valid(arguments_json)),
    arguments_sha256 TEXT NOT NULL
        CHECK (length(arguments_sha256) = 64 AND arguments_sha256 NOT GLOB '*[^0-9a-f]*'),
    status TEXT NOT NULL
        CHECK (
            status IN (
                'pending',
                'running',
                'awaiting_approval',
                'completed',
                'failed',
                'cancelled'
            )
        ),
    tool_run_id TEXT REFERENCES tool_runs (id),
    worker_session_id TEXT REFERENCES agent_sessions (id),
    worker_summary TEXT,
    error_json TEXT CHECK (error_json IS NULL OR json_valid(error_json)),
    created_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT,
    UNIQUE (task_id, sequence)
) STRICT;

CREATE INDEX task_intents_task_sequence_idx
    ON task_intents (task_id, sequence);

CREATE INDEX task_intents_status_created_at_idx
    ON task_intents (status, created_at);

CREATE TRIGGER task_intents_preserve_identity
BEFORE UPDATE OF id, case_id, task_id, schema_version, sequence, lane, worker_role, tool, action,
    reason, arguments_json, arguments_sha256
ON task_intents
BEGIN
    SELECT RAISE(ABORT, 'task intent identity is immutable');
END;

CREATE TRIGGER task_intents_reject_delete
BEFORE DELETE ON task_intents
BEGIN
    SELECT RAISE(ABORT, 'task intents are retained');
END;

CREATE TABLE llm_calls (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    agent_session_id TEXT REFERENCES agent_sessions (id),
    context_plan_id TEXT REFERENCES context_plans (id),
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    role TEXT NOT NULL,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    profile_id TEXT NOT NULL,
    status TEXT NOT NULL
        CHECK (status IN ('pending', 'running', 'completed', 'failed', 'interrupted')),
    input_tokens INTEGER NOT NULL DEFAULT 0 CHECK (input_tokens >= 0),
    output_tokens INTEGER NOT NULL DEFAULT 0 CHECK (output_tokens >= 0),
    total_tokens INTEGER NOT NULL DEFAULT 0 CHECK (total_tokens >= 0),
    cache_read_tokens INTEGER NOT NULL DEFAULT 0 CHECK (cache_read_tokens >= 0),
    cache_write_tokens INTEGER NOT NULL DEFAULT 0 CHECK (cache_write_tokens >= 0),
    reasoning_tokens INTEGER NOT NULL DEFAULT 0 CHECK (reasoning_tokens >= 0),
    usage_source TEXT NOT NULL DEFAULT 'unavailable'
        CHECK (usage_source IN ('provider', 'estimated', 'unavailable')),
    usage_complete INTEGER NOT NULL DEFAULT 0 CHECK (usage_complete IN (0, 1)),
    error_category TEXT,
    error_code TEXT,
    created_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT,
    elapsed_ms INTEGER CHECK (elapsed_ms IS NULL OR elapsed_ms >= 0)
) STRICT;

CREATE INDEX llm_calls_case_created_at_idx
    ON llm_calls (case_id, created_at DESC);

CREATE INDEX llm_calls_task_created_at_idx
    ON llm_calls (task_id, created_at DESC);

CREATE TABLE llm_attempts (
    id TEXT PRIMARY KEY,
    call_id TEXT NOT NULL REFERENCES llm_calls (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    attempt_no INTEGER NOT NULL CHECK (attempt_no > 0),
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    status TEXT NOT NULL
        CHECK (status IN ('running', 'completed', 'failed', 'interrupted')),
    input_tokens INTEGER NOT NULL DEFAULT 0 CHECK (input_tokens >= 0),
    output_tokens INTEGER NOT NULL DEFAULT 0 CHECK (output_tokens >= 0),
    total_tokens INTEGER NOT NULL DEFAULT 0 CHECK (total_tokens >= 0),
    cache_read_tokens INTEGER NOT NULL DEFAULT 0 CHECK (cache_read_tokens >= 0),
    cache_write_tokens INTEGER NOT NULL DEFAULT 0 CHECK (cache_write_tokens >= 0),
    reasoning_tokens INTEGER NOT NULL DEFAULT 0 CHECK (reasoning_tokens >= 0),
    usage_source TEXT NOT NULL DEFAULT 'unavailable'
        CHECK (usage_source IN ('provider', 'estimated', 'unavailable')),
    usage_complete INTEGER NOT NULL DEFAULT 0 CHECK (usage_complete IN (0, 1)),
    error_category TEXT,
    error_code TEXT,
    started_at TEXT NOT NULL,
    finished_at TEXT,
    latency_ms INTEGER CHECK (latency_ms IS NULL OR latency_ms >= 0),
    UNIQUE (call_id, attempt_no)
) STRICT;

CREATE INDEX llm_attempts_call_attempt_idx
    ON llm_attempts (call_id, attempt_no);
