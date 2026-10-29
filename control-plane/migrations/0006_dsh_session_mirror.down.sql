DROP TRIGGER IF EXISTS dsh_session_events_reject_delete;
DROP TRIGGER IF EXISTS dsh_session_events_reject_update;
DROP TABLE IF EXISTS dsh_session_events;
DROP TABLE IF EXISTS dsh_session_cursors;
DROP TABLE IF EXISTS dsh_sessions;

PRAGMA user_version = 5;
