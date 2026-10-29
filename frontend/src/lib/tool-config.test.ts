import { describe, expect, it } from "vitest";

import { createDefaultToolConfig, validateToolConfig } from "@/lib/tool-config";

describe("tool config validation", () => {
  it("accepts the checked-in catalog draft by default", () => {
    const issues = validateToolConfig(createDefaultToolConfig());

    expect(issues).toEqual([]);
  });

  it("exposes native shell, web, and subagent actions", () => {
    const draft = createDefaultToolConfig();
    expect(draft.actions.map((action) => action.id)).toEqual(
      expect.arrayContaining([
        "shell.run",
        "web.fetch",
        "subagent.spawn",
        "subagent.status",
        "subagent.cancel",
      ]),
    );
    expect(draft.actions.find((action) => action.id === "shell.run")?.risk).toBe("r3");
    expect(draft.actions.find((action) => action.id === "web.fetch")?.approval_required).toBe(true);
  });

  it("requires an allowlisted executable for external process actions", () => {
    const draft = createDefaultToolConfig();
    draft.actions[0] = {
      ...draft.actions[0],
      executor: "external_process",
      executable_ref: "",
    };

    const issues = validateToolConfig(draft);

    expect(issues).toContainEqual(
      expect.objectContaining({
        actionId: "case.status",
        field: "executable_ref",
        severity: "error",
      }),
    );
  });

  it("keeps writer actions in the approval path", () => {
    const draft = createDefaultToolConfig();
    const writer = draft.actions.find((action) => action.writer);
    expect(writer).toBeDefined();
    if (writer === undefined) {
      throw new Error("default catalog must include a writer action");
    }
    writer.approval_required = false;

    const issues = validateToolConfig(draft);

    expect(issues).toContainEqual(
      expect.objectContaining({
        actionId: writer.id,
        field: "approval_required",
        severity: "error",
      }),
    );
  });
});
