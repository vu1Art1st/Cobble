PRAGMA user_version = 7;

CREATE TABLE prompt_versions (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    template_id TEXT NOT NULL,
    role TEXT NOT NULL,
    version TEXT NOT NULL,
    template_sha256 TEXT NOT NULL
        CHECK (length(template_sha256) = 64 AND template_sha256 NOT GLOB '*[^0-9a-f]*'),
    template_json TEXT NOT NULL CHECK (json_valid(template_json)),
    status TEXT NOT NULL CHECK (status = 'active'),
    created_at TEXT NOT NULL,
    UNIQUE (role, version)
) STRICT;

CREATE INDEX prompt_versions_role_created_at_idx
    ON prompt_versions (role, created_at DESC);

CREATE TRIGGER prompt_versions_reject_update
BEFORE UPDATE ON prompt_versions
BEGIN
    SELECT RAISE(ABORT, 'prompt versions are immutable');
END;

CREATE TRIGGER prompt_versions_reject_delete
BEFORE DELETE ON prompt_versions
BEGIN
    SELECT RAISE(ABORT, 'prompt versions are immutable');
END;

CREATE TABLE context_policies (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    policy_id TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    policy_json TEXT NOT NULL CHECK (json_valid(policy_json)),
    policy_sha256 TEXT NOT NULL
        CHECK (length(policy_sha256) = 64 AND policy_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_by TEXT NOT NULL CHECK (length(trim(created_by)) BETWEEN 1 AND 128),
    created_at TEXT NOT NULL,
    UNIQUE (policy_id, version)
) STRICT;

CREATE INDEX context_policies_policy_version_idx
    ON context_policies (policy_id, version DESC);

CREATE TRIGGER context_policies_reject_update
BEFORE UPDATE ON context_policies
BEGIN
    SELECT RAISE(ABORT, 'context policy revisions are immutable');
END;

CREATE TRIGGER context_policies_reject_delete
BEFORE DELETE ON context_policies
BEGIN
    SELECT RAISE(ABORT, 'context policy revisions are immutable');
END;
