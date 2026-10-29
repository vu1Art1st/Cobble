PRAGMA user_version = 8;

CREATE TABLE context_plans (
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
    prompt_template_id TEXT NOT NULL,
    prompt_version TEXT NOT NULL,
    stable_prefix_sha256 TEXT NOT NULL
        CHECK (length(stable_prefix_sha256) = 64 AND stable_prefix_sha256 NOT GLOB '*[^0-9a-f]*'),
    policy_id TEXT NOT NULL,
    policy_version INTEGER NOT NULL CHECK (policy_version > 0),
    policy_sha256 TEXT NOT NULL
        CHECK (length(policy_sha256) = 64 AND policy_sha256 NOT GLOB '*[^0-9a-f]*'),
    request_sha256 TEXT NOT NULL
        CHECK (length(request_sha256) = 64 AND request_sha256 NOT GLOB '*[^0-9a-f]*'),
    state TEXT NOT NULL
        CHECK (state IN ('normal', 'summarize', 'compact', 'trim', 'block')),
    estimated_tokens INTEGER NOT NULL CHECK (estimated_tokens >= 0),
    input_budget_tokens INTEGER NOT NULL CHECK (input_budget_tokens > 0),
    sendable INTEGER NOT NULL CHECK (sendable IN (0, 1)),
    plan_json TEXT NOT NULL CHECK (json_valid(plan_json)),
    plan_sha256 TEXT NOT NULL
        CHECK (length(plan_sha256) = 64 AND plan_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at TEXT NOT NULL
) STRICT;

CREATE INDEX context_plans_task_created_at_idx
    ON context_plans (task_id, created_at DESC);

CREATE INDEX context_plans_case_created_at_idx
    ON context_plans (case_id, created_at DESC);

CREATE TRIGGER context_plans_reject_update
BEFORE UPDATE ON context_plans
BEGIN
    SELECT RAISE(ABORT, 'context plans are immutable');
END;

CREATE TRIGGER context_plans_reject_delete
BEFORE DELETE ON context_plans
BEGIN
    SELECT RAISE(ABORT, 'context plans are immutable');
END;

CREATE TABLE context_summaries (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    kind TEXT NOT NULL CHECK (kind IN ('phase_summary', 'cold_digest')),
    generation INTEGER NOT NULL CHECK (generation > 0),
    generator TEXT NOT NULL CHECK (length(trim(generator)) BETWEEN 1 AND 128),
    body TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 100000),
    body_sha256 TEXT NOT NULL
        CHECK (length(body_sha256) = 64 AND body_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at TEXT NOT NULL,
    UNIQUE (task_id, kind, generation)
) STRICT;

CREATE INDEX context_summaries_task_kind_generation_idx
    ON context_summaries (task_id, kind, generation DESC);

CREATE TRIGGER context_summaries_reject_update
BEFORE UPDATE ON context_summaries
BEGIN
    SELECT RAISE(ABORT, 'context summaries are immutable');
END;

CREATE TRIGGER context_summaries_reject_delete
BEFORE DELETE ON context_summaries
BEGIN
    SELECT RAISE(ABORT, 'context summaries are immutable');
END;

CREATE TABLE context_summary_members (
    summary_id TEXT NOT NULL REFERENCES context_summaries (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    source_kind TEXT NOT NULL
        CHECK (source_kind IN ('tool_run', 'evidence', 'phase_summary')),
    source_id TEXT NOT NULL,
    source_version INTEGER NOT NULL CHECK (source_version > 0),
    source_sha256 TEXT NOT NULL
        CHECK (length(source_sha256) = 64 AND source_sha256 NOT GLOB '*[^0-9a-f]*'),
    ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
    PRIMARY KEY (summary_id, source_kind, source_id),
    UNIQUE (summary_id, ordinal)
) STRICT;

CREATE INDEX context_summary_members_source_idx
    ON context_summary_members (source_kind, source_id, summary_id);

CREATE TRIGGER context_summary_members_reject_update
BEFORE UPDATE ON context_summary_members
BEGIN
    SELECT RAISE(ABORT, 'context summary members are immutable');
END;

CREATE TRIGGER context_summary_members_reject_delete
BEFORE DELETE ON context_summary_members
BEGIN
    SELECT RAISE(ABORT, 'context summary members are immutable');
END;
