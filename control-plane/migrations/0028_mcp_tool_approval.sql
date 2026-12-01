PRAGMA user_version = 28;

-- MCP discovery used to be able to produce definitions that could never run:
-- `execution_allowed` was pinned to 0 by a CHECK. Phase 4B makes the column
-- truthful - approval is what grants execution - so the table is rebuilt with the
-- approval state machine spelled out in the schema itself.
CREATE TABLE mcp_tool_definitions_next (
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
    execution_allowed INTEGER NOT NULL DEFAULT 0 CHECK (execution_allowed IN (0, 1)),
    approved_by TEXT CHECK (approved_by IS NULL OR length(trim(approved_by)) BETWEEN 1 AND 128),
    approved_at TEXT,
    rejection_reason TEXT CHECK (rejection_reason IS NULL OR length(rejection_reason) <= 2000),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (server_id, tool_name),
    -- Approved is the only state that may execute, and it must say who approved it.
    CHECK (
        (allowlist_status = 'approved' AND execution_allowed = 1 AND approved_by IS NOT NULL
            AND approved_at IS NOT NULL)
        OR (allowlist_status <> 'approved' AND execution_allowed = 0)
    )
) STRICT;

INSERT INTO mcp_tool_definitions_next (
    id, schema_version, server_id, revision, tool_name, schema_json, schema_sha256,
    description, allowlist_status, execution_allowed, created_at, updated_at
)
SELECT id, schema_version, server_id, revision, tool_name, schema_json, schema_sha256,
       description, allowlist_status, 0, created_at, updated_at
FROM mcp_tool_definitions;

DROP TABLE mcp_tool_definitions;

ALTER TABLE mcp_tool_definitions_next RENAME TO mcp_tool_definitions;

CREATE INDEX mcp_tool_definitions_server_status_idx
    ON mcp_tool_definitions (server_id, allowlist_status, tool_name);

CREATE INDEX mcp_tool_definitions_tool_name_idx
    ON mcp_tool_definitions (tool_name);
