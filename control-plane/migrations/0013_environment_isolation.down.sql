PRAGMA user_version = 12;

DROP INDEX cases_environment_updated_at_idx;

ALTER TABLE cases DROP COLUMN environment;
