PRAGMA user_version = 15;

DROP TRIGGER IF EXISTS cases_validate_scope_update;
DROP TRIGGER IF EXISTS cases_validate_scope_insert;
DROP TRIGGER IF EXISTS cases_require_project_challenge_insert;
DROP VIEW IF EXISTS legacy_case_projection;
DROP INDEX IF EXISTS cases_challenge_environment_idx;
DROP INDEX IF EXISTS cases_project_challenge_idx;

ALTER TABLE cases DROP COLUMN challenge_id;
ALTER TABLE cases DROP COLUMN project_id;

DROP INDEX IF EXISTS challenge_attachments_challenge_ordinal_idx;
DROP TABLE IF EXISTS challenge_attachments;
DROP INDEX IF EXISTS challenges_environment_status_updated_at_idx;
DROP INDEX IF EXISTS challenges_environment_project_updated_at_idx;
DROP TABLE IF EXISTS challenges;
DROP INDEX IF EXISTS projects_environment_updated_at_idx;
DROP TABLE IF EXISTS projects;
