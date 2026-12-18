DROP INDEX IF EXISTS configuration_resources_single_default_idx;
ALTER TABLE configuration_resources DROP COLUMN is_default;
