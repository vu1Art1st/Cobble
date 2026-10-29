# ADR-0013: Strata local runtime and pinned provider route

> Status: accepted
> Date: 2026-10-25
> Owners: CairnRE maintainers
> Supersedes: none

## Context

CairnRE requires a local, offline-capable primary model for deep mobile reverse
engineering. Strata 0.2.5 provides the pinned Qwen3.8-Flash-Next IQ3_XXS runtime and
exposes both OpenAI Chat Completions and stateless OpenAI Responses APIs on loopback.

The workstation has an RTX 5070 Ti Laptop with 12 GB VRAM and 64 GB system RAM. The
NVIDIA 617.42 driver supports Strata's signed CUDA 13 engine. The verified runtime uses
approximately 11 GB VRAM and 42.5 GB system RAM at a 32K context.

## Decision

Deploy Strata as an independent local process with:

- Strata 0.2.5 and engine 0.1.50, variant `cuda13`
- Qwen3.8-Flash-Next IQ3_XXS at revision
  `ed59f92082b1e93c0e96d60a8b11aab089b52f09`
- 32,768-token context, 4,096-token output cap, INT8 KV cache
- MTP draft layer enabled
- one request at a time
- vision disabled
- loopback-only access on `127.0.0.1:8080`

DSH reaches Strata only through `dsh-llm-pi-ai` using provider `local-strata`,
wire format `openai-responses`, and model id `strata`. The provider requires the
non-secret placeholder credential `CAIRN_STRATA_API_KEY` because the OpenAI-compatible
client requires an API key even when the loopback server does not validate one.

The CairnRE mapping uses DSH thinking level `minimal` for Strata's `none` wire value.
`low`, `medium`, and `high` map to their same-named Strata values.

Strata and LM Studio 30B remain mutually exclusive. Strata owns the model runtime and
DSH owns the agent loop, Session Log, prompt assembly, compaction, and tool execution.

## Alternatives considered

- Use LM Studio as the primary model now. Rejected because the current P0 main-model
  choice is Strata IQ3_XXS and its Responses route has passed the capability checks.
- Call Strata directly from the Python backend. Rejected because all model requests must
  continue through DSH and `dsh-llm-pi-ai`.
- Enable LAN access or image input. Rejected for P0 because it expands the local attack
  surface and consumes scarce VRAM.
- Depend on the automatic update feed after installation. Rejected because runtime,
  engine, model, and profile must remain pinned and auditable.

## Consequences

### Positive

- The primary model works fully offline through the required DSH/pi-ai boundary.
- 32K context leaves enough RAM for the OS and reverse-engineering tools on this host.
- MTP improves output throughput without changing model weights.

### Negative

- The model consumes nearly the full 12 GB VRAM, leaving limited room for other GPU tools.
- Switching between Strata and LM Studio requires stopping one heavy model first.
- The current provider is text-only; vision remains a separate profile.

### Security and privacy

- Strata binds only to loopback and does not create a LAN API key.
- The DSH credential is a non-secret placeholder and is not stored in configuration.
- Strata web tools, telemetry, and arbitrary shell access are not exposed to CairnRE.
- Raw evidence and complete prompts remain in local storage and are not sent online.

## Migration and compatibility

This additive route does not change the database schema or REST wire contract. Existing
fake-provider tests remain valid. The pinned model, engine, and provider profile are
recorded in `manifests/strata.lock.json`.

## Verification

- `/health` reports `loaded=true`, the IQ3_XXS model, 32K context, and images disabled.
- The OpenAI Responses API returns a valid completed response with Usage.
- Strata's Pi compatibility check passes both a prompt and a tool call.
- A 192-token completion measured 63.8 output tokens/second and 81.3 prompt
  tokens/second on the target workstation.
