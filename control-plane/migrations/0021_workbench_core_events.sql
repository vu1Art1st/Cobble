PRAGMA user_version = 21;

-- Cursor for projecting the Cobble-core domain event stream into the BFF event
-- log. One row per environment: core's sequence is global, but each environment
-- reads its own slice of it.
CREATE TABLE workbench_core_event_cursors (
    environment TEXT PRIMARY KEY CHECK (environment IN ('production', 'test')),
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    last_core_seq INTEGER NOT NULL DEFAULT 0 CHECK (last_core_seq >= 0),
    updated_at TEXT NOT NULL
) STRICT;

INSERT INTO workbench_core_event_cursors (
    environment, schema_version, last_core_seq, updated_at
) VALUES
    ('production', '1.0', 0, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    ('test', '1.0', 0, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));
