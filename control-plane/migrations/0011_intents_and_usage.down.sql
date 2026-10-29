DROP TABLE IF EXISTS llm_attempts;
DROP TABLE IF EXISTS llm_calls;
DROP TRIGGER IF EXISTS task_intents_reject_delete;
DROP TRIGGER IF EXISTS task_intents_preserve_identity;
DROP TABLE IF EXISTS task_intents;

PRAGMA user_version = 10;
