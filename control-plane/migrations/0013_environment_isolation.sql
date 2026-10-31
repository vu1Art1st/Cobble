PRAGMA user_version = 13;

ALTER TABLE cases
ADD COLUMN environment TEXT NOT NULL DEFAULT 'production'
CHECK (environment IN ('production', 'test'));

CREATE INDEX cases_environment_updated_at_idx
    ON cases (environment, updated_at DESC);
