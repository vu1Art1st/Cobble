# ADR-0001: Control-plane configuration and migration foundation

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

CairnRE currently exposes only a static health endpoint. Before case, task, evidence,
and agent workflows can be added, the control plane needs one authoritative way to load
configuration and one deterministic way to establish and verify its SQLite schema.

The backend standard requires configuration to flow through `SettingsStore`, SQL to stay
inside `storage`, external access to bind to loopback by default, and every schema change
to have an ADR, migration checks, and rollback documentation. The project also has no Git
history yet, so this ADR establishes the initial persistence contract rather than
changing an existing deployed schema.

## Decision

The control plane uses an immutable Pydantic configuration model loaded by
`SettingsStore`. `backend/config/app.yaml` is the checked-in baseline, and a small,
explicit set of `CAIRNRE_*` environment variables may override deployment values.
Relative data and migration paths are resolved against the configuration file directory.
The P0 HTTP host must be a loopback IP address.

SQLite connections are short-lived, configured with foreign keys enabled, WAL journaling,
normal synchronous mode, and the configured busy timeout. SQL remains in `storage`.

Schema migrations are ordered `.sql` files with matching `.down.sql` files. The migration
runner:

1. Creates and owns `schema_migrations`.
2. Applies pending migrations in version order inside `BEGIN IMMEDIATE` transactions.
3. Stores a SHA256 checksum for every applied migration.
4. Rejects startup if an applied migration file changed.
5. Supports explicit rollback of the latest migration through its down script.

The initial migration creates `cases` and `case_settings`. It does not create agent,
tool, usage, or evidence tables; those require their own accepted ADR and migration.

`GET /api/v1/health` keeps its existing wire shape, but now performs a storage
connectivity check through the storage layer. Domain failures use the standard error
envelope with a stable code, category, safe message, and request ID.

## Alternatives considered

- Load configuration directly from scattered environment variables. Rejected because it
  violates the `SettingsStore` boundary and makes startup behavior hard to reproduce.
- Create tables at application startup. Rejected because schema changes would bypass
  ordered migrations, checksum verification, and rollback.
- Use an ORM migration framework. Rejected for P0 because it adds another runtime and
  schema-history system before the repository needs ORM behavior.
- Start with the complete P0 schema. Rejected because unresolved agent, tool, and audit
  contracts would be frozen prematurely.

## Consequences

### Positive

- Configuration has one validated entry point and a reproducible source order.
- Migration history is auditable and detects edited applied migrations.
- The database can fail fast before serving requests.
- The first domain schema remains deliberately small.

### Negative

- Every future schema change must ship both up and down scripts.
- The migration runner remains deliberately small and does not support branching.
- Deployment overrides require adding an explicit environment binding.

### Security and privacy

- The P0 server host is restricted to loopback addresses.
- Migration scripts are application-owned files, never runtime input.
- Startup errors must not include secrets or full user paths in API responses.

## Migration and compatibility

This is a greenfield schema with no persisted production data. The application refuses
to start when configuration is invalid, a migration is missing, or an applied checksum
does not match. `0001_control_plane.down.sql` removes the first domain tables.

The health endpoint remains backward compatible. The error envelope follows
`docs/backend-engineering-standard.md`; any later field change requires a new ADR.

## Verification

- Unit tests cover YAML loading, environment overrides, path resolution, loopback
  validation, and invalid configuration.
- Storage tests cover WAL and foreign-key settings, migration apply/status, checksum
  tamper detection, and rollback.
- API tests cover lifespan startup, health success, and safe error serialization.
- `mise run lint`, `mise run typecheck`, and `mise run test` must pass.
