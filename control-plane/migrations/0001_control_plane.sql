PRAGMA user_version = 1;

CREATE TABLE cases (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 120),
    scope TEXT NOT NULL CHECK (length(trim(scope)) BETWEEN 1 AND 4000),
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'archived')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;

CREATE INDEX cases_status_updated_at_idx
    ON cases (status, updated_at DESC);

CREATE TABLE case_settings (
    case_id TEXT PRIMARY KEY REFERENCES cases (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    policy_json TEXT NOT NULL CHECK (json_valid(policy_json)),
    updated_at TEXT NOT NULL
) STRICT;
