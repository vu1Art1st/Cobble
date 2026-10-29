DROP TRIGGER IF EXISTS context_summary_members_reject_delete;
DROP TRIGGER IF EXISTS context_summary_members_reject_update;
DROP TABLE IF EXISTS context_summary_members;
DROP TRIGGER IF EXISTS context_summaries_reject_delete;
DROP TRIGGER IF EXISTS context_summaries_reject_update;
DROP TABLE IF EXISTS context_summaries;
DROP TRIGGER IF EXISTS context_plans_reject_delete;
DROP TRIGGER IF EXISTS context_plans_reject_update;
DROP TABLE IF EXISTS context_plans;

PRAGMA user_version = 7;
