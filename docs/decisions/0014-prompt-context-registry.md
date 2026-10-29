# ADR-0014: Versioned Prompt Registry and Context Policy

> Status: accepted
> Date: 2026-10-25
> Owners: CairnRE maintainers
> Supersedes: none

## Context

CairnRE uses fake-provider development until local model routing is explicitly enabled.
Prompt assembly must still be deterministic now, because DSH Session Log, cache-prefix
stability, context budgeting, and later local-model behavior depend on immutable Prompt
versions.

Prompt templates are static policy and role contracts, not case evidence. Context Policy is
a local user setting and changes more frequently. They must not be mixed into one cacheable
prefix.

## Decision

Prompt templates live under `backend/prompts/templates`.
`backend/config/prompts.lock.json` pins each file path, role, version, and SHA256.
CairnRE resolves the template directory and lock through `SettingsStore`.
At startup CairnRE:

1. Verifies every template checksum.
2. Rejects missing, duplicate, or unknown roles.
3. Registers immutable Prompt versions in SQLite.

The six roles are `planner`, `device_worker`, `static_worker`, `network_worker`,
`summarizer`, and `reporter`. All roles share one immutable common system policy. The
`common` template is registered as its own immutable Prompt version.

The stable cache prefix contains only:

- Common system policy.
- Role contract.
- Output contract.
- Role/version IDs.
- Tool catalog version.

Case IDs, task IDs, timestamps, device state, user text, evidence text, and context-policy
revisions never enter the prefix.

Dynamic context is rendered separately and marked as untrusted data. Its hash is tracked
independently. A missing required variable or unknown variable fails rendering.

The stable prefix hash is SHA256 over canonical JSON containing only common template ID,
version and policy, role template ID, version, role and output contracts, schema version, and
tool catalog version. The rendered text is separately hashed after appending the cache
boundary and dynamic context.

Context Policy is configured in `backend/config/context-policy.yaml`, pinned by SHA256, and
stored as immutable revisions in SQLite. The API exposes the active policy and creates a new
revision on PUT.

Budget thresholds are validated and ordered:

```text
warn < compact < trim < block < 1
```

The planner reports `normal`, `summarize`, `compact`, `trim`, or `block` from the configured
input budget.

New APIs:

```text
GET /api/v1/prompts
GET /api/v1/settings/context-policy
PUT /api/v1/settings/context-policy
```

Prompt rendering itself remains an internal component until Agent turn integration.

## Alternatives considered

- Assemble Prompt strings inside the Agent adapter. Rejected because versions, hashes, and
  Golden Tests would not have one source of truth.
- Store only Prompt text in SQLite. Rejected because reviewable templates and lock hashes
  must exist in Git.
- Put case/evidence into the cache prefix. Rejected because every case would destroy prefix
  cache reuse.
- Mutate one context-policy row. Rejected because changes need an auditable revision history.

## Consequences

### Positive

- Cache-prefix stability is testable without a model.
- Prompt and policy changes have explicit versions and hashes.
- Context budgets are deterministic before DSH Token Meter integration.

### Negative

- Every Prompt change requires a new version, lock update, and Golden snapshot.
- Context Policy has a small local revision store.

### Security and privacy

- Dynamic evidence is explicitly untrusted and excluded from stable policy hash.
- Prompt versions contain static policy only, not case data.
- Context policy API never returns secrets or filesystem paths.

## Migration and compatibility

`0007_prompt_context_registry.sql` adds immutable `prompt_versions` and append-only
`context_policies`. Its down script removes both tables. Existing Session and mirror tables
are unchanged.

Prompt rows are active-only and fully immutable. Publishing a replacement requires a new
template version and lock entry; retirement or rollback selection is a separate future
selection concern, not an in-place update.

## Verification

- Six-role Golden fixtures pin prefix hashes and stable output hashes.
- Changing time, case ID, or evidence changes only the dynamic hash.
- Missing variables and unknown variables fail.
- Context budget boundaries and policy validation are unit tested.
- API tests cover Prompt listing and context-policy revisions.
- `scripts/check.ps1` and all fake-provider tests pass.
