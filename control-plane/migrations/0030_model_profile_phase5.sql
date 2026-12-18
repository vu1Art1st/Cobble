PRAGMA user_version = 30;

-- Phase 5 P1: one explicit global default ModelProfile per environment.
-- Existing rows default to 0, so old configurations keep their behavior.
ALTER TABLE configuration_resources
    ADD COLUMN is_default INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0, 1));

CREATE UNIQUE INDEX configuration_resources_single_default_idx
    ON configuration_resources (environment)
    WHERE kind = 'model_profile' AND is_default = 1;
