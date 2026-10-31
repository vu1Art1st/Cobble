PRAGMA user_version = 14;

CREATE TABLE configuration_resources (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    kind TEXT NOT NULL
        CHECK (kind IN ('model_profile', 'mcp_server', 'agent_profile')),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 120),
    scope TEXT NOT NULL CHECK (scope IN ('global', 'project')),
    project_id TEXT,
    environment TEXT NOT NULL CHECK (environment IN ('production', 'test')),
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    revision INTEGER NOT NULL CHECK (revision > 0),
    config_json TEXT NOT NULL CHECK (json_valid(config_json)),
    secret_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(secret_json)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (kind, environment, scope, project_id, name)
) STRICT;

CREATE INDEX configuration_resources_kind_environment_idx
    ON configuration_resources (kind, environment, updated_at DESC);

CREATE TABLE configuration_versions (
    id TEXT PRIMARY KEY,
    resource_id TEXT NOT NULL REFERENCES configuration_resources (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    kind TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    config_json TEXT NOT NULL CHECK (json_valid(config_json)),
    secret_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(secret_json)),
    validation_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(validation_json)),
    created_at TEXT NOT NULL,
    UNIQUE (resource_id, revision)
) STRICT;

CREATE INDEX configuration_versions_resource_revision_idx
    ON configuration_versions (resource_id, revision DESC);

CREATE TABLE configuration_audit_events (
    id TEXT PRIMARY KEY,
    resource_id TEXT NOT NULL REFERENCES configuration_resources (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    seq INTEGER NOT NULL CHECK (seq > 0),
    kind TEXT NOT NULL CHECK (length(trim(kind)) BETWEEN 1 AND 128),
    actor TEXT NOT NULL CHECK (length(trim(actor)) BETWEEN 1 AND 128),
    payload_json TEXT NOT NULL CHECK (json_valid(payload_json)),
    payload_sha256 TEXT NOT NULL
        CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at TEXT NOT NULL,
    UNIQUE (resource_id, seq)
) STRICT;

CREATE INDEX configuration_audit_resource_seq_idx
    ON configuration_audit_events (resource_id, seq);

CREATE TRIGGER configuration_versions_reject_update
BEFORE UPDATE ON configuration_versions
BEGIN
    SELECT RAISE(ABORT, 'configuration versions are immutable');
END;

CREATE TRIGGER configuration_audit_reject_update
BEFORE UPDATE ON configuration_audit_events
BEGIN
    SELECT RAISE(ABORT, 'configuration audit is append-only');
END;
