PRAGMA user_version = 16;

DROP INDEX IF EXISTS idempotency_records_expires_at_idx;
DROP TABLE IF EXISTS idempotency_records;
