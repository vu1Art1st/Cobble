PRAGMA user_version = 29;

-- The case audit chain cannot record a global act: `audit_events.case_id` is NOT
-- NULL and chains sequence per case. Phase 4B needs one - a reviewer approving an
-- MCP tool schema is a decision with no case attached, and "who approved this tool
-- and when" must survive a restart and be verifiable afterwards.
--
-- This is the same append-only hash chain over the same payload encoding, with one
-- deliberate difference: the hash material carries the constant scope `global`
-- instead of a case id. Changing the case material would invalidate every stored
-- case chain, so the two constructions stay separate by design.
CREATE TABLE audit_global_events (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    seq INTEGER NOT NULL CHECK (seq > 0),
    kind TEXT NOT NULL CHECK (length(trim(kind)) BETWEEN 1 AND 128),
    actor TEXT NOT NULL CHECK (length(trim(actor)) BETWEEN 1 AND 128),
    payload_json TEXT NOT NULL CHECK (json_valid(payload_json)),
    payload_sha256 TEXT NOT NULL
        CHECK (length(payload_sha256) = 64 AND payload_sha256 NOT GLOB '*[^0-9a-f]*'),
    prev_hash TEXT CHECK (prev_hash IS NULL OR length(prev_hash) = 64),
    event_hash TEXT NOT NULL UNIQUE
        CHECK (length(event_hash) = 64 AND event_hash NOT GLOB '*[^0-9a-f]*'),
    created_at TEXT NOT NULL,
    UNIQUE (seq)
) STRICT;

CREATE INDEX audit_global_events_seq_idx ON audit_global_events (seq);

-- Append-only, like the case chain: an audit trail that can be edited is not one.
CREATE TRIGGER audit_global_events_reject_update
BEFORE UPDATE ON audit_global_events
BEGIN
    SELECT RAISE(ABORT, 'global audit events are append-only');
END;

CREATE TRIGGER audit_global_events_reject_delete
BEFORE DELETE ON audit_global_events
BEGIN
    SELECT RAISE(ABORT, 'global audit events are append-only');
END;
