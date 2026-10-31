PRAGMA user_version = 19;

CREATE TABLE configuration_health_checks (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    resource_id TEXT NOT NULL REFERENCES configuration_resources (id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK (revision > 0),
    check_kind TEXT NOT NULL CHECK (check_kind IN ('validate', 'test', 'discover')),
    status TEXT NOT NULL CHECK (status IN ('succeeded', 'failed')),
    error_codes_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(error_codes_json)),
    latency_ms INTEGER NOT NULL CHECK (latency_ms >= 0),
    details_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details_json)),
    checked_at TEXT NOT NULL
) STRICT;

CREATE INDEX configuration_health_resource_checked_idx
    ON configuration_health_checks (resource_id, checked_at DESC);

CREATE TABLE mcp_tool_definitions (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    server_id TEXT NOT NULL REFERENCES configuration_resources (id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK (revision > 0),
    tool_name TEXT NOT NULL CHECK (length(trim(tool_name)) BETWEEN 1 AND 128),
    schema_json TEXT NOT NULL CHECK (json_valid(schema_json)),
    schema_sha256 TEXT NOT NULL
        CHECK (length(schema_sha256) = 64 AND schema_sha256 NOT GLOB '*[^0-9a-f]*'),
    description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 4000),
    allowlist_status TEXT NOT NULL
        CHECK (allowlist_status IN ('pending', 'approved', 'rejected')),
    execution_allowed INTEGER NOT NULL DEFAULT 0 CHECK (execution_allowed = 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (server_id, tool_name)
) STRICT;

CREATE INDEX mcp_tool_definitions_server_status_idx
    ON mcp_tool_definitions (server_id, allowlist_status, tool_name);
