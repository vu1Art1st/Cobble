PRAGMA user_version = 32;

CREATE TABLE auth_users (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    password_salt TEXT NOT NULL,
    password_params TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(password_params)),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    password_changed_at INTEGER NOT NULL,
    terms_accepted_at INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE auth_sessions (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES auth_users (id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    csrf_token TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    idle_expires_at INTEGER NOT NULL,
    absolute_expires_at INTEGER NOT NULL,
    revoked_at INTEGER NOT NULL DEFAULT 0,
    ip TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX auth_sessions_user_idx ON auth_sessions (user_id, revoked_at);

CREATE TABLE auth_login_attempts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL,
    ip TEXT NOT NULL DEFAULT '',
    success INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
) STRICT;

CREATE INDEX auth_login_attempts_lookup_idx
    ON auth_login_attempts (username, ip, created_at);

CREATE TABLE auth_gateway_config (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    basic_enabled INTEGER NOT NULL DEFAULT 0,
    basic_username TEXT NOT NULL DEFAULT '',
    basic_password_hash TEXT NOT NULL DEFAULT '',
    basic_password_salt TEXT NOT NULL DEFAULT '',
    basic_password_params TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(basic_password_params)),
    updated_at INTEGER NOT NULL DEFAULT 0
) STRICT;

INSERT INTO auth_gateway_config (
    id, basic_enabled, basic_username, basic_password_hash, basic_password_salt,
    basic_password_params, updated_at
) VALUES (1, 0, '', '', '', '{}', 0);
