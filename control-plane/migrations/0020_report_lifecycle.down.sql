PRAGMA user_version = 19;

DROP INDEX IF EXISTS report_attempts_report_attempt_idx;
DROP TABLE IF EXISTS report_attempts;
DROP INDEX IF EXISTS reports_challenge_updated_at_idx;

ALTER TABLE reports DROP COLUMN attempt_count;
ALTER TABLE reports DROP COLUMN input_summary_json;
ALTER TABLE reports DROP COLUMN generation_mode;
ALTER TABLE reports DROP COLUMN session_id;
ALTER TABLE reports DROP COLUMN challenge_id;
