import { describe, expect, it } from "vitest";
import { buildModelProfilePayload, draftFrom, isReadOnlyModelProfile, pickSelectedModelId } from "./CoreModelsView";
import type { AgentModelProfile } from "@/lib/agent-api";

function profile(overrides: Partial<AgentModelProfile> = {}): AgentModelProfile {
  return {
    id: "mp-1",
    name: "Primary",
    format: "openai",
    base_url: "https://api.example.test/v1",
    model: "model-a",
    is_default: false,
    configured: true,
    has_api_key: true,
    fake: false,
    ...overrides,
  };
}

describe("CoreModelsView model draft helpers", () => {
  it("preserves full env: and secret: credential references", () => {
    expect(draftFrom(profile({ credential_ref: "env:MY_MODEL_KEY" })).secret_name).toBe("env:MY_MODEL_KEY");
    expect(draftFrom(profile({ credential_ref: "secret:model-mp-1" })).secret_name).toBe("secret:model-mp-1");
    expect(draftFrom(profile({ credential_ref: "" })).secret_name).toBe("");
  });

  it("keeps max_retries=0 and sends the env reference on save", () => {
    const draft = draftFrom(profile({ credential_ref: "env:MY_MODEL_KEY", max_retries: 0 }));
    expect(draft.max_retries).toBe(0);
    const payload = buildModelProfilePayload(draft, "");
    expect(payload.secret_name).toBe("env:MY_MODEL_KEY");
    expect(payload.max_retries).toBe(0);
    expect(payload.api_key).toBeUndefined();
  });

  it("sends a new api_key when entered while keeping the current reference", () => {
    const draft = draftFrom(profile({ credential_ref: "env:MY_MODEL_KEY" }));
    const payload = buildModelProfilePayload(draft, "  new-key  ");
    expect(payload.api_key).toBe("new-key");
    expect(payload.secret_name).toBe("env:MY_MODEL_KEY");
  });

  it("marks only built-in default/fake rows read-only and prefers editable selection", () => {
    expect(isReadOnlyModelProfile({ id: "default" })).toBe(true);
    expect(isReadOnlyModelProfile({ id: "fake" })).toBe(true);
    expect(isReadOnlyModelProfile({ id: "mp-1" })).toBe(false);

    const envDefault = profile({ id: "default", name: "Env Default", is_default: true, credential_ref: "env:COBBLE_MODEL_API_KEY" });
    const fake = profile({ id: "fake", name: "Fake", fake: true });
    const primary = profile({ id: "mp-1", is_default: true, credential_ref: "env:MY_MODEL_KEY" });
    const secondary = profile({ id: "mp-0" });
    expect(pickSelectedModelId([envDefault, fake, primary, secondary])).toBe("mp-1");
    expect(pickSelectedModelId([envDefault, fake, primary, secondary], "mp-0")).toBe("mp-0");
    expect(pickSelectedModelId([envDefault, fake])).toBe("default");
  });
});
