PRAGMA user_version = 27;

-- Report generation is the one long-running piece of work a second control-plane
-- process can collide with. This table is the cross-process owner of one report
-- attempt: at most one row per report, and the row is only replaceable once its
-- expires_at has passed.
CREATE TABLE report_leases (
    report_id TEXT PRIMARY KEY REFERENCES reports (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    holder TEXT NOT NULL CHECK (length(trim(holder)) BETWEEN 1 AND 128),
    attempt_no INTEGER NOT NULL CHECK (attempt_no > 0),
    acquired_at TEXT NOT NULL,
    renewed_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
) STRICT;

-- Expiry is the only way a lease is reclaimed, so the reclaim scan reads it.
CREATE INDEX report_leases_expires_at_idx
    ON report_leases (expires_at);
