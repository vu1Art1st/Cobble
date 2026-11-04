PRAGMA user_version = 17;

CREATE TABLE idempotency_records (
    id TEXT PRIMARY KEY,
    schema_version TEXT NOT NULL CHECK (schema_version = '1.0'),
    principal TEXT NOT NULL CHECK (length(trim(principal)) BETWEEN 1 AND 128),
    method TEXT NOT NULL CHECK (method IN ('POST', 'PUT', 'PATCH', 'DELETE')),
    route TEXT NOT NULL CHECK (length(trim(route)) BETWEEN 1 AND 2048),
    idempotency_key TEXT NOT NULL CHECK (length(trim(idempotency_key)) BETWEEN 1 AND 256),
    request_sha256 TEXT NOT NULL
        CHECK (length(request_sha256) = 64 AND request_sha256 NOT GLOB '*[^0-9a-f]*'),
    state TEXT NOT NULL CHECK (state IN ('processing', 'completed')),
    response_status INTEGER CHECK (response_status BETWEEN 100 AND 599),
    response_headers_json TEXT CHECK (
        response_headers_json IS NULL OR json_valid(response_headers_json)
    ),
    response_body BLOB,
    created_at TEXT NOT NULL,
    completed_at TEXT,
    expires_at TEXT NOT NULL,
    UNIQUE (principal, method, route, idempotency_key)
) STRICT;

CREATE INDEX idempotency_records_expires_at_idx
    ON idempotency_records (expires_at);
