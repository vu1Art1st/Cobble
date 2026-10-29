DROP TRIGGER IF EXISTS agent_sessions_reject_delete;
DROP TRIGGER IF EXISTS agent_sessions_preserve_identity;
DROP TABLE IF EXISTS agent_sessions;

PRAGMA user_version = 8;
