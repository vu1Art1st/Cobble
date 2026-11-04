PRAGMA user_version = 16;

CREATE TABLE projects (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 160),
    description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 8000),
    status TEXT NOT NULL CHECK (status IN ('active', 'archived')),
    environment TEXT NOT NULL CHECK (environment IN ('production', 'test')),
    default_model_id TEXT,
    default_agent_id TEXT,
    default_case_id TEXT,
    source TEXT NOT NULL
        CHECK (source IN ('platform', 'local', 'import', 'legacy_case_projection')),
    external_id TEXT,
    source_id TEXT NOT NULL,
    source_hash TEXT NOT NULL
        CHECK (length(source_hash) = 64 AND source_hash NOT GLOB '*[^0-9a-f]*'),
    projection_version TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (environment, source, source_id)
) STRICT;

CREATE INDEX projects_environment_updated_at_idx
    ON projects (environment, updated_at DESC);

CREATE TABLE challenges (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    project_id TEXT NOT NULL REFERENCES projects (id),
    environment TEXT NOT NULL CHECK (environment IN ('production', 'test')),
    source TEXT NOT NULL
        CHECK (source IN ('platform', 'local', 'import', 'legacy_case_projection')),
    external_id TEXT,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    category TEXT NOT NULL DEFAULT '' CHECK (length(category) <= 128),
    description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 64000),
    score INTEGER NOT NULL DEFAULT 0 CHECK (score >= 0),
    status TEXT NOT NULL CHECK (status IN ('unseen', 'active', 'solved', 'failed', 'archived')),
    flag_format TEXT NOT NULL DEFAULT '' CHECK (length(flag_format) <= 1000),
    submission_policy_json TEXT NOT NULL DEFAULT '{}'
        CHECK (json_valid(submission_policy_json)),
    source_id TEXT NOT NULL,
    source_hash TEXT NOT NULL
        CHECK (length(source_hash) = 64 AND source_hash NOT GLOB '*[^0-9a-f]*'),
    projection_version TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (environment, source, project_id, source_id)
) STRICT;

CREATE INDEX challenges_environment_project_updated_at_idx
    ON challenges (environment, project_id, updated_at DESC);

CREATE INDEX challenges_environment_status_updated_at_idx
    ON challenges (environment, status, updated_at DESC);

CREATE TABLE challenge_attachments (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    challenge_id TEXT NOT NULL REFERENCES challenges (id) ON DELETE CASCADE,
    artifact_id TEXT NOT NULL REFERENCES artifacts (id),
    filename TEXT NOT NULL CHECK (length(trim(filename)) BETWEEN 1 AND 512),
    ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
    created_at TEXT NOT NULL,
    UNIQUE (challenge_id, artifact_id),
    UNIQUE (challenge_id, ordinal)
) STRICT;

CREATE INDEX challenge_attachments_challenge_ordinal_idx
    ON challenge_attachments (challenge_id, ordinal);

INSERT OR IGNORE INTO projects (
    id, schema_version, name, description, status, environment,
    default_model_id, default_agent_id, default_case_id, source, external_id,
    source_id, source_hash, projection_version, revision, created_at, updated_at
)
SELECT
    'prj_legacy_' || environment,
    '1.0',
    'Legacy ' || CASE environment WHEN 'test' THEN 'Test' ELSE 'Production' END,
    'Compatibility project backfilled from pre-Project cases.',
    'active',
    environment,
    NULL,
    NULL,
    NULL,
    'legacy_case_projection',
    NULL,
    'legacy-' || environment,
    substr(lower(hex('legacy-project-' || environment || '-projection-v1')), 1, 64),
    'legacy-case-v1',
    1,
    strftime('%Y-%m-%dT%H:%M:%fZ', 'now'),
    strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
FROM (SELECT 'production' AS environment UNION ALL SELECT 'test');

ALTER TABLE cases ADD COLUMN project_id TEXT REFERENCES projects (id);
ALTER TABLE cases ADD COLUMN challenge_id TEXT REFERENCES challenges (id);

INSERT OR IGNORE INTO challenges (
    id, schema_version, project_id, environment, source, external_id, title,
    category, description, score, status, flag_format, submission_policy_json,
    source_id, source_hash, projection_version, revision, created_at, updated_at
)
SELECT
    'chal_legacy_' || substr(cases.id, 6),
    '1.0',
    'prj_legacy_' || cases.environment,
    cases.environment,
    'legacy_case_projection',
    cases.id,
    cases.name,
    '',
    cases.scope,
    0,
    CASE cases.status WHEN 'archived' THEN 'archived' ELSE 'active' END,
    '',
    '{}',
    cases.id,
    substr(
        lower(hex(cases.id || '|' || cases.name || '|' || cases.scope || '|' || cases.environment)),
        1,
        64
    ),
    'legacy-case-v1',
    1,
    cases.created_at,
    cases.updated_at
FROM cases
WHERE NOT EXISTS (
    SELECT 1 FROM challenges
    WHERE challenges.id = 'chal_legacy_' || substr(cases.id, 6)
);

UPDATE cases
SET project_id = 'prj_legacy_' || environment,
    challenge_id = 'chal_legacy_' || substr(id, 6)
WHERE project_id IS NULL OR challenge_id IS NULL;

CREATE INDEX cases_project_challenge_idx
    ON cases (project_id, challenge_id, updated_at DESC);

CREATE INDEX cases_challenge_environment_idx
    ON cases (challenge_id, environment);

CREATE VIEW legacy_case_projection AS
SELECT
    'chal_legacy_' || substr(cases.id, 6) AS challenge_id,
    cases.id AS case_id,
    'prj_legacy_' || cases.environment AS project_id,
    cases.name AS title,
    cases.status AS status,
    'legacy_case_projection' AS source,
    cases.environment AS environment,
    cases.created_at AS created_at,
    cases.updated_at AS updated_at
FROM cases;

CREATE TRIGGER cases_require_project_challenge_insert
BEFORE INSERT ON cases
WHEN NEW.project_id IS NULL OR NEW.challenge_id IS NULL
BEGIN
    SELECT RAISE(ABORT, 'cases require project_id and challenge_id');
END;

CREATE TRIGGER cases_validate_scope_insert
BEFORE INSERT ON cases
WHEN NOT EXISTS (
    SELECT 1 FROM challenges
    WHERE challenges.id = NEW.challenge_id
      AND challenges.project_id = NEW.project_id
      AND challenges.environment = NEW.environment
)
BEGIN
    SELECT RAISE(ABORT, 'case scope does not match challenge project and environment');
END;

CREATE TRIGGER cases_validate_scope_update
BEFORE UPDATE OF project_id, challenge_id, environment ON cases
WHEN NEW.project_id IS NULL
  OR NEW.challenge_id IS NULL
  OR NOT EXISTS (
      SELECT 1 FROM challenges
      WHERE challenges.id = NEW.challenge_id
        AND challenges.project_id = NEW.project_id
        AND challenges.environment = NEW.environment
  )
BEGIN
    SELECT RAISE(ABORT, 'case scope does not match challenge project and environment');
END;
