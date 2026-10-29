DROP TRIGGER IF EXISTS audit_events_reject_delete;
DROP TRIGGER IF EXISTS audit_events_reject_update;
DROP TABLE IF EXISTS audit_events;

PRAGMA user_version = 4;
