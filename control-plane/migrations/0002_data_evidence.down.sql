DROP TABLE IF EXISTS evidence_refs;

DROP TRIGGER IF EXISTS chunks_reject_update;
DROP TRIGGER IF EXISTS chunks_fts_after_delete;
DROP TRIGGER IF EXISTS chunks_fts_after_insert;
DROP TABLE IF EXISTS chunks_fts;
DROP TABLE IF EXISTS chunks;
DROP TABLE IF EXISTS artifacts;
DROP TABLE IF EXISTS tasks;

PRAGMA user_version = 1;
