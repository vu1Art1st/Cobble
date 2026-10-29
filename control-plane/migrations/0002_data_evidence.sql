PRAGMA user_version = 2;

CREATE TABLE tasks (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    goal TEXT NOT NULL CHECK (length(trim(goal)) BETWEEN 1 AND 4000),
    status TEXT NOT NULL DEFAULT 'created'
        CHECK (
            status IN (
                'created',
                'planning',
                'dispatching',
                'executing',
                'checkpointing',
                'reporting',
                'done',
                'paused',
                'failed',
                'cancelled',
                'interrupted'
            )
        ),
    budget_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(budget_json)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;

CREATE INDEX tasks_case_created_at_idx
    ON tasks (case_id, created_at DESC);

CREATE INDEX tasks_status_updated_at_idx
    ON tasks (status, updated_at DESC);

CREATE TABLE artifacts (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    sha256 TEXT NOT NULL
        CHECK (length(sha256) = 64 AND sha256 NOT GLOB '*[^0-9a-f]*'),
    mime_type TEXT NOT NULL CHECK (length(trim(mime_type)) BETWEEN 1 AND 255),
    size_bytes INTEGER NOT NULL CHECK (size_bytes >= 0),
    relative_path TEXT NOT NULL CHECK (length(relative_path) BETWEEN 1 AND 1024),
    source_kind TEXT NOT NULL CHECK (length(trim(source_kind)) BETWEEN 1 AND 64),
    created_at TEXT NOT NULL,
    UNIQUE (case_id, sha256)
) STRICT;

CREATE INDEX artifacts_case_created_at_idx
    ON artifacts (case_id, created_at DESC);

CREATE TABLE chunks (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    artifact_id TEXT NOT NULL REFERENCES artifacts (id) ON DELETE CASCADE,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
    locator TEXT NOT NULL CHECK (length(trim(locator)) BETWEEN 1 AND 1024),
    content TEXT NOT NULL CHECK (length(content) BETWEEN 1 AND 65536),
    content_sha256 TEXT NOT NULL
        CHECK (length(content_sha256) = 64 AND content_sha256 NOT GLOB '*[^0-9a-f]*'),
    created_at TEXT NOT NULL,
    UNIQUE (artifact_id, ordinal)
) STRICT;

CREATE INDEX chunks_case_artifact_ordinal_idx
    ON chunks (case_id, artifact_id, ordinal);

CREATE VIRTUAL TABLE chunks_fts USING fts5(
    content,
    chunk_id UNINDEXED,
    artifact_id UNINDEXED,
    case_id UNINDEXED,
    locator UNINDEXED,
    tokenize = 'unicode61'
);

CREATE TRIGGER chunks_fts_after_insert
AFTER INSERT ON chunks
BEGIN
    INSERT INTO chunks_fts (content, chunk_id, artifact_id, case_id, locator)
    VALUES (new.content, new.id, new.artifact_id, new.case_id, new.locator);
END;

CREATE TRIGGER chunks_fts_after_delete
AFTER DELETE ON chunks
BEGIN
    DELETE FROM chunks_fts WHERE chunk_id = old.id;
END;

CREATE TRIGGER chunks_reject_update
BEFORE UPDATE ON chunks
BEGIN
    SELECT RAISE(ABORT, 'chunks are append-only');
END;

CREATE TABLE evidence_refs (
    id TEXT PRIMARY KEY,
    case_id TEXT NOT NULL REFERENCES cases (id) ON DELETE CASCADE,
    artifact_id TEXT NOT NULL REFERENCES artifacts (id) ON DELETE CASCADE,
    chunk_id TEXT REFERENCES chunks (id) ON DELETE SET NULL,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    confidence TEXT NOT NULL CHECK (confidence IN ('observed', 'inferred', 'assumed')),
    locator TEXT NOT NULL CHECK (length(trim(locator)) BETWEEN 1 AND 1024),
    note TEXT NOT NULL CHECK (length(note) <= 4000),
    created_at TEXT NOT NULL
) STRICT;

CREATE INDEX evidence_refs_case_created_at_idx
    ON evidence_refs (case_id, created_at DESC);
