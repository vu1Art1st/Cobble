PRAGMA user_version = 14;

DROP TRIGGER IF EXISTS report_revisions_reject_update;
DROP INDEX IF EXISTS report_revisions_report_version_idx;
DROP INDEX IF EXISTS reports_case_updated_at_idx;
DROP TABLE IF EXISTS report_revisions;
DROP TABLE IF EXISTS reports;
