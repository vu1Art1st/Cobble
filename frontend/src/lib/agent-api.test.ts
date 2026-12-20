import { afterEach, describe, expect, it, vi } from "vitest";
import { agentApi } from "./agent-api";
import { WorkbenchApiError } from "./workbench/http";

afterEach(() => vi.unstubAllGlobals());

describe("native agent API adapter", () => {
  it("maps a transport failure to the core-unavailable error code", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")));
    await expect(agentApi.listSessions()).rejects.toMatchObject({ code: "agent.core_unavailable", status: 0 });
  });

  it("preserves the core error code and message for busy sessions", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: { code: "agent.session_busy", message: "busy" } }), {
            status: 409,
            headers: { "Content-Type": "application/json" },
          }),
        ),
      ),
    );
    const operation = agentApi.sendMessage("s-1", { content: "hi" });
    await expect(operation).rejects.toBeInstanceOf(WorkbenchApiError);
    await expect(agentApi.sendMessage("s-1", { content: "hi" })).rejects.toMatchObject({ code: "agent.session_busy", status: 409 });
  });

  it("reads sessions from the same-origin agent path", async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ sessions: [{ id: "s-1", title: "t" }] }), { status: 200 }),
    );
    vi.stubGlobal("fetch", fetchMock);
    await expect(agentApi.listSessions()).resolves.toEqual([{ id: "s-1", title: "t" }]);
    expect(String(fetchMock.mock.calls[0][0])).toContain("/api/v1/agent/sessions");
  });
});
