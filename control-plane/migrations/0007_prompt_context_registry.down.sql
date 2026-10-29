DROP TRIGGER IF EXISTS context_policies_reject_delete;
DROP TRIGGER IF EXISTS context_policies_reject_update;
DROP TABLE IF EXISTS context_policies;
DROP TRIGGER IF EXISTS prompt_versions_reject_delete;
DROP TRIGGER IF EXISTS prompt_versions_reject_update;
DROP TABLE IF EXISTS prompt_versions;

PRAGMA user_version = 6;
