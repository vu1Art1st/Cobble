import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { WorkbenchApiError } from "./http";
import { errorDetails, errorFromFailure, errorText } from "./error";

describe("unified error presentation", () => {
  it("maps a backend code to the Chinese product message", () => {
    const error = new WorkbenchApiError("Revision mismatch", 409, "resource.revision_conflict", "req_1", "reload and retry");
    expect(errorText(error)).toBe("资源已被其他操作修改，请刷新后重试。");
    expect(errorDetails(error)).toEqual({
      code: "resource.revision_conflict",
      message: "Revision mismatch",
      hint: "reload and retry",
      requestId: "req_1",
    });
  });

  it("falls back to 操作失败 for an unknown code and keeps the technical details", () => {
    const error = new WorkbenchApiError("opaque backend English text", 500, "brand.new_code", "req_9");
    expect(errorText(error)).toBe("操作失败");
    expect(errorDetails(error).code).toBe("brand.new_code");
    expect(errorDetails(error).message).toBe("opaque backend English text");
  });

  it("never derives the product message from the raw message text", () => {
    const error = new WorkbenchApiError("resource.revision_conflict", 409, "auth.forbidden", "req_2");
    expect(errorText(error)).toBe("没有权限执行该操作。");
  });

  it("turns a persisted failure record into a code-mapped error", () => {
    const error = errorFromFailure({ code: "report.generation_failed", message: "upstream died", request_id: "req_r" });
    expect(errorText(error)).toBe("报告生成失败。");
    expect(errorDetails(error)).toMatchObject({ code: "report.generation_failed", requestId: "req_r" });
  });

  it("renders the product message in the body and keeps message/hint/request_id in the fold", () => {
    const error = new WorkbenchApiError("raw message body", 409, "resource.revision_conflict", "req_fold", "raw hint");
    const html = renderToStaticMarkup(<ErrorNotice error={error} />);
    expect(html).toContain('data-testid="error-message"');
    expect(html).toContain("资源已被其他操作修改，请刷新后重试。");
    expect(html).toContain('data-testid="error-details"');
    expect(html).toContain("<details");
    expect(html).toContain('data-testid="error-code"');
    expect(html).toContain("resource.revision_conflict");
    expect(html).toContain("raw message body");
    expect(html).toContain("raw hint");
    expect(html).toContain("req_fold");
    // The raw message is not the product message shown before the fold.
    const beforeFold = html.split('<details')[0];
    expect(beforeFold).not.toContain("raw message body");
  });

  it("shows 操作失败 and missing placeholders for a plain string error", () => {
    const html = renderToStaticMarkup(<ErrorNotice error="local validation text" />);
    expect(html).toContain("local validation text");
    expect(html).toContain("未返回");
  });
});
