PRAGMA user_version = 27;

DROP INDEX IF EXISTS mcp_tool_definitions_tool_name_idx;
DROP INDEX IF EXISTS mcp_tool_definitions_server_status_idx;

CREATE TABLE mcp_tool_definitions_prev (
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

INSERT INTO mcp_tool_definitions_prev (
    id, schema_version, server_id, revision, tool_name, schema_json, schema_sha256,
    description, allowlist_status, execution_allowed, created_at, updated_at
)
SELECT id, schema_version, server_id, revision, tool_name, schema_json, schema_sha256,
       description, allowlist_status, 0, created_at, updated_at
FROM mcp_tool_definitions;

DROP TABLE mcp_tool_definitions;

ALTER TABLE mcp_tool_definitions_prev RENAME TO mcp_tool_definitions;

CREATE INDEX mcp_tool_definitions_server_status_idx
    ON mcp_tool_definitions (server_id, allowlist_status, tool_name);
