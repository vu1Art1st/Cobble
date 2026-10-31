PRAGMA user_version = 15;

CREATE TABLE reports (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    task_id TEXT NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    agent_profile_id TEXT NOT NULL,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    status TEXT NOT NULL CHECK (status IN ('queued', 'running', 'completed', 'failed')),
    current_version INTEGER CHECK (current_version IS NULL OR current_version > 0),
    artifact_id TEXT REFERENCES artifacts (id),
    input_evidence_ids_json TEXT NOT NULL CHECK (json_valid(input_evidence_ids_json)),
    failure_json TEXT CHECK (failure_json IS NULL OR json_valid(failure_json)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    generated_at TEXT
) STRICT;

CREATE INDEX reports_case_updated_at_idx
    ON reports (case_id, updated_at DESC);

CREATE TABLE report_revisions (
    id TEXT PRIMARY KEY,
    report_id TEXT NOT NULL REFERENCES reports (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    version INTEGER NOT NULL CHECK (version > 0),
    artifact_id TEXT NOT NULL REFERENCES artifacts (id),
    created_at TEXT NOT NULL,
    UNIQUE (report_id, version)
) STRICT;

CREATE INDEX report_revisions_report_version_idx
    ON report_revisions (report_id, version DESC);

CREATE TRIGGER report_revisions_reject_update
BEFORE UPDATE ON report_revisions
BEGIN
    SELECT RAISE(ABORT, 'report revisions are immutable');
END;
