# ADR-0015: Context Plans, Phase Summaries, and Cold Digests

> Status: accepted
> Date: 2026-10-25
> Owners: CairnRE maintainers
> Supersedes: none

## Context

CairnRE already stores case-scoped evidence chunks and FTS rows, bounded Tool Run outcomes,
and immutable Context Policy revisions. Agent turns still lack a deterministic way to choose
which facts enter dynamic context, measure their budget, and compact old Tool Runs without
copying raw evidence into SQLite or relying on a real model.

Development remains on the fake-provider path. Compaction therefore needs an explicit
deterministic fake generator whose outputs are useful for contract and recovery tests but are
never represented as model-generated analysis.

## Decision

CairnRE adds these append-only records:

- `context_plans`: one bounded selection snapshot for a task turn.
- `context_summaries`: immutable phase summaries and cold digests.
- `context_summary_members`: typed source membership and source hashes.

Context Plan payloads contain source IDs, kind, locator metadata, content SHA256, estimated
tokens, truncation flags, and drop reasons. Evidence and tool-result bodies stay in their
existing stores; the business database does not receive a second raw-evidence copy.

Context selection priority is:

1. Current user request.
2. Case scope and task goal.
3. Active phase summaries and cold digests.
4. Recent Tool Run summaries.
5. Recent explicit evidence references.
6. Case-scoped FTS chunks relevant to the current request.

The planner uses a conservative character estimate: ASCII runs contribute approximately one
token per four characters and non-ASCII characters contribute one token each. Every persisted
result is marked `estimated=true`; this is not Provider Usage.

The selected pre-trim token count determines the existing Context Policy state. At `compact`,
retrieval candidates are reduced. At `trim`, FTS results are removed and only recent Tool Runs
and the newest active summary remain. At `block`, the plan is stored with `sendable=false` and
must not be sent to a model.

Summaries have two kinds:

- `phase_summary` covers unsummarized completed, failed, cancelled, or interrupted Tool Runs
  and explicit evidence references.
- `cold_digest` covers unsummarized `phase_summary` records.

An unsummarized member is one absent from `context_summary_members`. Creating a summary and
all membership rows is one SQLite transaction. Summaries and plans reject update and delete.

The only enabled summarizer is `deterministic-fake-v1`. It produces a bounded, source-attributed
transcript with no hypotheses, conclusions, confidence upgrades, or invented facts. Real
model summarization remains disabled until a later ADR enables the pinned DSH path.

Context Policy gains:

- `summary_batch_size`: minimum unsummarized source members for a phase summary.
- `cold_digest_batch_size`: minimum unsummarized phase summaries for a cold digest.
- `active_summary_limit`: maximum summaries admitted to one Context Plan.
- `summary_max_chars`: deterministic summary body bound.

New internal/API surface:

```text
POST /api/v1/tasks/{task_id}/context/plan
POST /api/v1/tasks/{task_id}/context/compact
GET  /api/v1/tasks/{task_id}/context/summaries
```

## Alternatives considered

- Put selected evidence text into `context_plans`. Rejected because it duplicates raw evidence,
  expands the secret-bearing database, and weakens the Artifact/Evidence boundary.
- Use a real summarizer through DSH now. Rejected because this stage intentionally uses the fake
  provider and a real summary must not be simulated by deterministic test output.
- Treat all summaries as ordinary chat messages. Rejected because source generations, coverage,
  and cold-digest lineage must be auditable.
- Update one summary row as more Tool Runs arrive. Rejected because revision history and source
  coverage would become ambiguous.

## Consequences

### Positive

- Context selection and compaction are deterministic offline.
- FTS retrieval remains case-scoped and bounded.
- Summary lineage is queryable without duplicating raw evidence.
- Block and recovery behavior can be tested without a model.

### Negative

- The deterministic fake summary is not an analytical capability.
- Phase summary quality is limited until a pinned model-backed summarizer is enabled.
- Additional Context Policy fields require lock and API updates.

### Security and privacy

- FTS queries include an exact case filter.
- Tool output and evidence text remain untrusted dynamic data.
- Context Plan rows store hashes and references, not evidence bodies.
- The summary API returns only bounded deterministic source transcripts.

## Migration and compatibility

`0008_context_planning.sql` adds the three append-only tables and their indexes/triggers. Its
down script removes them. Context Policy values are stored as JSON, so new fields do not alter
the `context_policies` table. Existing revisions remain readable; new policy revisions include
the added fields. The checked-in seed advances from `ctx-default-local@1` to
`ctx-default-local@2`; version 1 is never rewritten on an existing database.

## Verification

- FTS selection remains inside one case and ranks matching chunks deterministically.
- Plans persist source references and hashes without evidence body copies.
- Policy boundaries produce normal, summarize, compact, trim, and block plans.
- Phase summaries cover only unsummarized source members.
- Cold digests cover only unsummarized phase summaries.
- Deterministic summaries contain source IDs and hashes and no model-claiming fields.
- SQL triggers reject update and delete on plans, summaries, and members.
