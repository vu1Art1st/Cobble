import { afterEach, describe, expect, it, vi } from "vitest";
import { UNAVAILABLE_FRONTEND } from "./capabilities";
import { buildModelOverridePayload, deleteModelOverride, getModelResolution, overrideValuesFromLayer, putModelOverride, saveProjectDefaultModel } from "./model-resolution";
import { reopenChallenge } from "./challenges";

afterEach(() => vi.unstubAllGlobals());
const json = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });

describe("phase 5 model resolution adapters", () => {
  it("reads the resolution document for the selected scope", async () => {
    const fetchMock = vi.fn().mockResolvedValue(json({ environment: "production", project_id: "p1", task_id: null, session_id: null, agent_profile_id: null, profile_id: "m1", profile_source: "project_default", effective: { model: "x" }, source: { model: "project_default" }, mapping: { path: "/chat/completions" }, layers: {} }));
    vi.stubGlobal("fetch", fetchMock);
    const resolution = await getModelResolution({ task_id: "t1", agent_profile_id: "a1" });
    expect(fetchMock.mock.calls[0][0]).toBe("/api/v1/workbench/model-resolution?task_id=t1&agent_profile_id=a1");
    expect(resolution.profile_source).toBe("project_default");
  });

  it("writes task and session overrides with one operator key", async () => {
    const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(json({ scope_type: "task", scope_id: "t1", overrides: { model: "x" }, created_at: "a", updated_at: "b" })));
    vi.stubGlobal("fetch", fetchMock);
    await putModelOverride("task", "t1", { model: "x" }, "override-key");
    expect(fetchMock.mock.calls[0][0]).toBe("/api/v1/workbench/tasks/t1/model-override");
    expect(fetchMock.mock.calls[0][1].method).toBe("PUT");
    expect(fetchMock.mock.calls[0][1].headers["Idempotency-Key"]).toBe("override-key");
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({ model: "x" });
    await deleteModelOverride("session", "s1", "clear-key");
    expect(fetchMock.mock.calls[1][0]).toBe("/api/v1/workbench/sessions/s1/model-override");
    expect(fetchMock.mock.calls[1][1].method).toBe("DELETE");
    expect(fetchMock.mock.calls[1][1].headers["Idempotency-Key"]).toBe("clear-key");
  });

  it("updates the project default with If-Match and keeps it separate from is_default", async () => {
    const fetchMock = vi.fn().mockResolvedValue(json({ id: "p1", revision: 3 }));
    vi.stubGlobal("fetch", fetchMock);
    await saveProjectDefaultModel("p1", "m2", 2, "project-key");
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe("/api/v1/workbench/projects/p1");
    expect(init.method).toBe("PATCH");
    expect(init.headers["If-Match"]).toBe('"2"');
    expect(init.headers["Idempotency-Key"]).toBe("project-key");
    expect(JSON.parse(init.body)).toEqual({ default_model_id: "m2" });
  });

  it("keeps unavailable frontend capabilities declared instead of faked", () => {
    expect(UNAVAILABLE_FRONTEND.map(item => item.key)).toContain("session.attachments");
  });

  it("builds partial override payloads with typed numbers and rejects invalid values", () => {
    expect(buildModelOverridePayload({ model: "p5-model", max_tokens: "123", proxy: "  " })).toEqual({
      ok: true,
      overrides: { model: "p5-model", max_tokens: 123 },
    });
    expect(buildModelOverridePayload({ max_tokens: "12.5x" })).toEqual({
      ok: false,
      error: { field: "max_tokens", code: "invalid_number" },
    });
    expect(buildModelOverridePayload({ model: " ", proxy: "" })).toEqual({
      ok: false,
      error: { field: "", code: "empty" },
    });
  });

  it("renders a stored layer as editable strings", () => {
    expect(overrideValuesFromLayer({ model: "p5-model", max_tokens: 123, proxy: null })).toEqual({
      model: "p5-model",
      max_tokens: "123",
      proxy: "",
    });
  });

  it("posts a reopen through core's feedback path with If-Match and one key", async () => {
    const fetchMock = vi.fn().mockResolvedValue(json({ challenge: { id: "ch1" }, reopened: true, feedback_fact_id: 12, feedback_fact_source: "reopen:operator", feedback_fact_content: "reopen" }));
    vi.stubGlobal("fetch", fetchMock);
    const result = await reopenChallenge("ch1", "new evidence arrived", "operator", 4, { idempotencyKey: "reopen-key" });
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe("/api/v1/workbench/challenges/ch1/reopen");
    expect(init.method).toBe("POST");
    expect(init.headers["If-Match"]).toBe('"4"');
    expect(init.headers["Idempotency-Key"]).toBe("reopen-key");
    expect(JSON.parse(init.body)).toEqual({ reason: "new evidence arrived", source: "operator" });
    expect(result.reopened).toBe(true);
    expect(result.feedback_fact_id).toBe(12);
  });
});
