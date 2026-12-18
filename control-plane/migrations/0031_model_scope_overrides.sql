PRAGMA user_version = 31;

-- Phase 5 P1: partial per-task / per-session model overrides. Each row stores
-- only the fields that layer overrides; absent fields fall back to the next
-- layer instead of copying a whole ModelProfile.
CREATE TABLE model_scope_overrides (
    scope_type     TEXT NOT NULL CHECK (scope_type IN ('session', 'task')),
    scope_id       TEXT NOT NULL CHECK (length(trim(scope_id)) > 0),
    overrides_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(overrides_json)),
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL,
    PRIMARY KEY (scope_type, scope_id)
) STRICT;
