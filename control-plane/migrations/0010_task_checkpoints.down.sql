DROP TRIGGER IF EXISTS task_checkpoints_reject_delete;
DROP TRIGGER IF EXISTS task_checkpoints_reject_update;
DROP TABLE IF EXISTS task_checkpoints;

PRAGMA user_version = 9;
