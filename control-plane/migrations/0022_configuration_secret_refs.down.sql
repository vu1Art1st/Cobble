PRAGMA user_version = 21;

DROP TABLE IF EXISTS secret_plaintext_migrations;

ALTER TABLE configuration_versions DROP COLUMN secret_refs_json;
ALTER TABLE configuration_resources DROP COLUMN secret_refs_json;
