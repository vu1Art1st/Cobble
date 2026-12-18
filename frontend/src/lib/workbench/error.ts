import { errorMessage, t } from "@/i18n";
import { WorkbenchApiError } from "./http";

/**
 * Product-facing error text comes from the stable backend code (ADR-0032 /
 * Phase 5 Chinese UI). The raw message, hint and request id stay in the
 * technical-details fold, produced by `errorDetailText`.
 */
export interface ErrorDetail {
  code: string | null;
  message: string | null;
  hint: string | null;
  requestId: string | null;
}

export function errorText(error: unknown): string {
  if (error instanceof WorkbenchApiError) return errorMessage(error.code);
  if (error instanceof Error) return error.message || t("api.unknownRequestFailure");
  if (typeof error === "string" && error.trim()) return error;
  return t("api.unknownRequestFailure");
}

/**
 * Structured technical details for the fold. The product copy never inspects
 * `message`; it is carried here verbatim for operators.
 */
export function errorDetails(error: unknown): ErrorDetail {
  if (error instanceof WorkbenchApiError) {
    return {
      code: error.code || null,
      message: error.message || null,
      hint: error.hint || null,
      requestId: error.requestId || null,
    };
  }
  if (error instanceof Error) {
    return { code: null, message: error.message || null, hint: null, requestId: null };
  }
  if (typeof error === "string" && error.trim()) {
    return { code: null, message: error, hint: null, requestId: null };
  }
  return { code: null, message: null, hint: null, requestId: null };
}

export function errorDetailText(error: unknown): string {
  if (error instanceof WorkbenchApiError) return `${error.code} | ${error.message} | ${error.detail}`;
  if (error instanceof Error) return error.message;
  return String(error);
}

/**
 * Turn a persisted backend failure record into the same typed error shape the
 * HTTP layer uses, so the product message still comes from its `code`.
 */
export function errorFromFailure(failure: Record<string, unknown> | null | undefined): unknown {
  if (!failure) return null;
  const text = (value: unknown): string => (typeof value === "string" ? value : "");
  const code = text(failure.code);
  const message = text(failure.message) || text(failure.reason) || JSON.stringify(failure);
  return new WorkbenchApiError(message, 0, code, text(failure.request_id), text(failure.hint) || undefined);
}

/** A stored backend error code (health last_error, attempt failure code). */
export function errorFromCode(code: string | null | undefined): unknown {
  if (!code) return null;
  return new WorkbenchApiError(code, 0, code, "");
}
