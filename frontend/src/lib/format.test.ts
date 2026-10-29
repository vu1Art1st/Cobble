import { describe, expect, it } from "vitest";

import { errorSummary, findArtifactId, findEvidenceId } from "@/lib/format";

describe("format helpers", () => {
  it("extracts evidence identifiers from nested tool payloads", () => {
    expect(findEvidenceId({ artifacts: [{ evidence_id: "ev_test" }] })).toBe("ev_test");
  });

  it("extracts artifact identifiers from nested tool payloads", () => {
    expect(findArtifactId({ result: { artifact_id: "art_test" } })).toBe("art_test");
  });

  it("uses stable error messages", () => {
    expect(errorSummary({ code: "tool.failed", message: "Tool failed" })).toBe("Tool failed");
    expect(errorSummary({ code: "tool.failed" })).toBe("tool.failed");
  });
});
