DROP TRIGGER IF EXISTS session_events_reject_delete;
DROP TRIGGER IF EXISTS session_events_reject_update;
DROP TABLE IF EXISTS session_events;

PRAGMA user_version = 2;
