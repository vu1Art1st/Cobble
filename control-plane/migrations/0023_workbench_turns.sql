PRAGMA user_version = 23;

-- Product-level Turn record over the Agent turns this control plane already
-- executes. One row per invocation, with bounded message excerpts for history.
CREATE TABLE workbench_turns (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    session_id TEXT NOT NULL REFERENCES agent_sessions (id) ON DELETE CASCADE,
    turn_no INTEGER NOT NULL CHECK (turn_no > 0),
    role TEXT NOT NULL CHECK (length(trim(role)) BETWEEN 1 AND 64),
    input_summary TEXT NOT NULL CHECK (length(input_summary) <= 4000),
    status TEXT NOT NULL
        CHECK (
            status IN (
                'queued',
                'running',
                'waiting_approval',
                'completed',
                'failed',
                'cancelled',
                'interrupted'
            )
        ),
    finish_reason TEXT CHECK (finish_reason IS NULL OR length(finish_reason) <= 256),
    usage_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(usage_json)),
    llm_call_id TEXT CHECK (llm_call_id IS NULL OR length(llm_call_id) <= 128),
    tool_run_ids_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tool_run_ids_json)),
    error_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(error_json)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    finished_at TEXT,
    UNIQUE (session_id, turn_no)
) STRICT;

CREATE INDEX workbench_turns_task_created_at_idx
    ON workbench_turns (task_id, created_at DESC, id DESC);

CREATE INDEX workbench_turns_session_turn_no_idx
    ON workbench_turns (session_id, turn_no DESC);

CREATE TRIGGER workbench_turns_reject_delete
BEFORE DELETE ON workbench_turns
BEGIN
    SELECT RAISE(ABORT, 'turn history is retained');
END;

CREATE TABLE workbench_turn_messages (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    turn_id TEXT NOT NULL REFERENCES workbench_turns (id) ON DELETE CASCADE,
    seq INTEGER NOT NULL CHECK (seq >= 0),
    role TEXT NOT NULL
        CHECK (role IN ('system', 'user', 'assistant', 'tool')),
    content TEXT NOT NULL CHECK (length(content) <= 8000),
    truncated INTEGER NOT NULL DEFAULT 0 CHECK (truncated IN (0, 1)),
    created_at TEXT NOT NULL,
    UNIQUE (turn_id, seq)
) STRICT;

CREATE INDEX workbench_turn_messages_turn_seq_idx
    ON workbench_turn_messages (turn_id, seq);
