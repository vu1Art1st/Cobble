PRAGMA user_version = 28;

DROP TRIGGER IF EXISTS audit_global_events_reject_delete;
DROP TRIGGER IF EXISTS audit_global_events_reject_update;
DROP INDEX IF EXISTS audit_global_events_seq_idx;
DROP TABLE IF EXISTS audit_global_events;
