PRAGMA user_version = 22;

-- Phase 3B: the control plane keeps only secret references, hints and version
-- numbers. The value itself lives in Cobble core's encrypted store, so this
-- column must never hold a credential again. secret_json stays for one release
-- as the rollback target of the plaintext migration; it is emptied by that
-- migration and dropped in a later migration.
ALTER TABLE configuration_resources
    ADD COLUMN secret_refs_json TEXT NOT NULL DEFAULT '{}'
    CHECK (json_valid(secret_refs_json));

ALTER TABLE configuration_versions
    ADD COLUMN secret_refs_json TEXT NOT NULL DEFAULT '{}'
    CHECK (json_valid(secret_refs_json));

CREATE TABLE IF NOT EXISTS secret_plaintext_migrations (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    environment TEXT NOT NULL CHECK (environment IN ('production', 'test')),
    status TEXT NOT NULL CHECK (status IN ('pending', 'migrated', 'restored')),
    resources INTEGER NOT NULL DEFAULT 0 CHECK (resources >= 0),
    leaves INTEGER NOT NULL DEFAULT 0 CHECK (leaves >= 0),
    started_at TEXT NOT NULL,
    finished_at TEXT
) STRICT;
