PRAGMA user_version = 17;

DROP TRIGGER IF EXISTS workbench_events_reject_delete;
DROP TRIGGER IF EXISTS workbench_events_reject_update;
DROP INDEX IF EXISTS workbench_events_type_seq_idx;
DROP INDEX IF EXISTS workbench_events_scope_seq_idx;
DROP TABLE IF EXISTS workbench_events;
DROP TABLE IF EXISTS workbench_stream_state;
