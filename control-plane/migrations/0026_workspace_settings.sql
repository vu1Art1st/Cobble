PRAGMA user_version = 26;

-- Workspace settings are a fact with exactly one writer: this table. It holds
-- only values the backend actually enforces; a setting nothing reads would be a
-- claim the product does not honour, so the unsupported ones live in the API
-- response as explicit gaps rather than here.
CREATE TABLE workspace_settings (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    environment TEXT NOT NULL UNIQUE CHECK (environment IN ('production', 'test')),
    revision INTEGER NOT NULL CHECK (revision > 0),
    values_json TEXT NOT NULL CHECK (json_valid(values_json)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;

-- Every write keeps its predecessor, so the version history is auditable
-- independently of the event stream.
CREATE TABLE workspace_settings_versions (
    id TEXT PRIMARY KEY,
    settings_id TEXT NOT NULL REFERENCES workspace_settings (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    revision INTEGER NOT NULL CHECK (revision > 0),
    values_json TEXT NOT NULL CHECK (json_valid(values_json)),
    actor TEXT NOT NULL CHECK (length(trim(actor)) BETWEEN 1 AND 128),
    created_at TEXT NOT NULL,
    UNIQUE (settings_id, revision)
) STRICT;

CREATE INDEX workspace_settings_versions_settings_revision_idx
    ON workspace_settings_versions (settings_id, revision DESC);
