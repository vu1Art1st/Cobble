PRAGMA user_version = 4;

CREATE TABLE tool_runs (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    task_id TEXT REFERENCES tasks (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    tool TEXT NOT NULL CHECK (length(trim(tool)) BETWEEN 1 AND 64),
    action TEXT NOT NULL CHECK (length(trim(action)) BETWEEN 1 AND 64),
    risk TEXT NOT NULL CHECK (risk IN ('r0', 'r1', 'r2', 'r3')),
    status TEXT NOT NULL
        CHECK (
            status IN (
                'awaiting_approval',
                'running',
                'completed',
                'failed',
                'cancelled',
                'interrupted'
            )
        ),
    requester TEXT NOT NULL CHECK (length(trim(requester)) BETWEEN 1 AND 128),
    role TEXT NOT NULL CHECK (role IN ('operator', 'reviewer', 'admin', 'model_agent')),
    idempotency_key TEXT NOT NULL CHECK (length(trim(idempotency_key)) BETWEEN 1 AND 256),
    request_json TEXT NOT NULL CHECK (json_valid(request_json)),
    request_sha256 TEXT NOT NULL
        CHECK (length(request_sha256) = 64 AND request_sha256 NOT GLOB '*[^0-9a-f]*'),
    result_json TEXT CHECK (result_json IS NULL OR json_valid(result_json)),
    error_json TEXT CHECK (error_json IS NULL OR json_valid(error_json)),
    created_at TEXT NOT NULL,
    started_at TEXT,
    finished_at TEXT,
    elapsed_ms INTEGER CHECK (elapsed_ms IS NULL OR elapsed_ms >= 0),
    UNIQUE (case_id, idempotency_key)
) STRICT;

CREATE INDEX tool_runs_case_created_at_idx
    ON tool_runs (case_id, created_at DESC);

CREATE INDEX tool_runs_status_created_at_idx
    ON tool_runs (status, created_at);

CREATE TABLE approvals (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    run_id TEXT NOT NULL REFERENCES tool_runs (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    tool TEXT NOT NULL,
    action TEXT NOT NULL,
    risk TEXT NOT NULL CHECK (risk IN ('r2', 'r3')),
    requester TEXT NOT NULL,
    role TEXT NOT NULL,
    arguments_summary TEXT NOT NULL CHECK (length(arguments_summary) <= 1000),
    arguments_sha256 TEXT NOT NULL
        CHECK (length(arguments_sha256) = 64 AND arguments_sha256 NOT GLOB '*[^0-9a-f]*'),
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'approved', 'rejected', 'expired')),
    reason TEXT NOT NULL DEFAULT '',
    decided_by TEXT,
    created_at TEXT NOT NULL,
    decided_at TEXT,
    consumed_at TEXT
) STRICT;

CREATE INDEX approvals_case_status_created_at_idx
    ON approvals (case_id, status, created_at DESC);

CREATE UNIQUE INDEX approvals_pending_run_idx
    ON approvals (run_id)
    WHERE status = 'pending';

CREATE INDEX approvals_fingerprint_idx
    ON approvals (
        case_id,
        tool,
        action,
        arguments_sha256,
        status,
        consumed_at
    );

CREATE TABLE tool_artifacts (
    run_id TEXT NOT NULL REFERENCES tool_runs (id) ON DELETE CASCADE,
    artifact_id TEXT NOT NULL REFERENCES artifacts (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
    created_at TEXT NOT NULL,
    PRIMARY KEY (run_id, artifact_id),
    UNIQUE (run_id, ordinal)
) STRICT;

CREATE INDEX tool_artifacts_artifact_idx
    ON tool_artifacts (artifact_id);

CREATE TABLE leases (
    lane_key TEXT PRIMARY KEY,
    owner_run_id TEXT NOT NULL,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    acquired_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
) STRICT;

CREATE INDEX leases_expires_at_idx
    ON leases (expires_at);
