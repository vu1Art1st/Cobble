PRAGMA user_version = 20;

ALTER TABLE reports ADD COLUMN challenge_id TEXT REFERENCES challenges (id);
ALTER TABLE reports ADD COLUMN session_id TEXT;
ALTER TABLE reports ADD COLUMN generation_mode TEXT
    CHECK (generation_mode IS NULL OR generation_mode IN ('model', 'deterministic_fallback'));
ALTER TABLE reports ADD COLUMN input_summary_json TEXT NOT NULL DEFAULT '{}'
    CHECK (json_valid(input_summary_json));
ALTER TABLE reports ADD COLUMN attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0);

UPDATE reports
SET challenge_id = (
    SELECT cases.challenge_id FROM cases WHERE cases.id = reports.case_id
)
WHERE challenge_id IS NULL;

CREATE INDEX reports_challenge_updated_at_idx
    ON reports (challenge_id, updated_at DESC);

CREATE TABLE report_attempts (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    report_id TEXT NOT NULL REFERENCES reports (id) ON DELETE CASCADE,
    attempt_no INTEGER NOT NULL CHECK (attempt_no > 0),
    generation_mode TEXT NOT NULL CHECK (generation_mode IN ('model', 'deterministic_fallback')),
    status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'failed', 'interrupted')),
    error_code TEXT,
    error_message TEXT,
    response_sha256 TEXT CHECK (
        response_sha256 IS NULL
        OR (length(response_sha256) = 64 AND response_sha256 NOT GLOB '*[^0-9a-f]*')
    ),
    artifact_id TEXT REFERENCES artifacts (id),
    started_at TEXT NOT NULL,
    finished_at TEXT,
    UNIQUE (report_id, attempt_no)
) STRICT;

CREATE INDEX report_attempts_report_attempt_idx
    ON report_attempts (report_id, attempt_no DESC);
