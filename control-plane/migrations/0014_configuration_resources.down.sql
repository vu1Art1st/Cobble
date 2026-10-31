PRAGMA user_version = 13;

DROP TRIGGER IF EXISTS configuration_audit_reject_update;
DROP TRIGGER IF EXISTS configuration_versions_reject_update;
DROP INDEX IF EXISTS configuration_audit_resource_seq_idx;
DROP INDEX IF EXISTS configuration_versions_resource_revision_idx;
DROP INDEX IF EXISTS configuration_resources_kind_environment_idx;

DROP TABLE IF EXISTS configuration_audit_events;
DROP TABLE IF EXISTS configuration_versions;
DROP TABLE IF EXISTS configuration_resources;
