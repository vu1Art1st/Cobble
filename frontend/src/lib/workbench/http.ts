const baseUrl = (import.meta.env.VITE_WORKBENCH_API_BASE_URL ?? "").replace(/\/$/, "");
export const WORKBENCH_PATH = `${baseUrl}/api/v1/workbench`;
export const WORKBENCH_ENVIRONMENT = import.meta.env.VITE_WORKBENCH_ENVIRONMENT === "test" ? "test" : "production";
export const COMPATIBILITY_PATH = `${baseUrl}/api/v1`;
export interface Collection<T> { items: T[]; next_cursor: string | null; has_more: boolean }
/**
 * `revision` is the numeric concurrency token configuration resources use.
 * `ifMatch` carries a token the caller already holds verbatim (an MCP tool's
 * schema-bound etag, which is compared byte for byte and is not a number).
 */
export interface RequestOptions { signal?: AbortSignal; timeoutMs?: number; idempotencyKey?: string; revision?: number; ifMatch?: string }
interface ErrorEnvelope { error?: { code?: unknown; message?: unknown; hint?: unknown; request_id?: unknown }; detail?: unknown }
export class WorkbenchApiError extends Error {
  constructor(message: string, readonly status: number, readonly code: string, readonly requestId: string, readonly hint?: string) {
    super(message);
    this.name = "WorkbenchApiError";
  }
  get detail(): string { return `${this.code} | request_id: ${this.requestId || "not returned"}${this.hint ? ` | ${this.hint}` : ""}`; }
}
export const newIdempotencyKey = () => globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(16).slice(2)}`;
export async function request(path: string, init: RequestInit = {}, options: RequestOptions = {}): Promise<Response> {
  const timeout = new AbortController();
  const timed = options.timeoutMs !== 0;
  const timer = timed ? setTimeout(() => timeout.abort("timeout"), options.timeoutMs ?? 15_000) : undefined;
  const abort = () => timeout.abort(options.signal?.reason);
  options.signal?.addEventListener("abort", abort, { once: true });
  try {
    const response = await fetch(path, { ...init, headers: {
      Accept: "application/json", ...(init.body ? { "Content-Type": "application/json" } : {}),
      ...(options.idempotencyKey ? { "Idempotency-Key": options.idempotencyKey } : {}),
      ...(options.ifMatch ? { "If-Match": options.ifMatch } : options.revision !== undefined ? { "If-Match": `"${options.revision}"` } : {}), ...init.headers,
    }, signal: options.signal ? (timed ? AbortSignal.any([options.signal, timeout.signal]) : options.signal) : timeout.signal });
    if (response.ok) return response;
    let envelope: ErrorEnvelope = {};
    try { envelope = await response.json() as ErrorEnvelope; } catch { /* Proxy errors may not be JSON. */ }
    const error = envelope.error;
    throw new WorkbenchApiError(
      (typeof error?.message === "string" && error.message) || (typeof envelope.detail === "string" && envelope.detail) || `Request failed (${response.status})`,
      response.status, (typeof error?.code === "string" && error.code) || `http.${response.status}`,
      (typeof error?.request_id === "string" && error.request_id) || response.headers.get("X-Request-ID") || "",
      typeof error?.hint === "string" ? error.hint : undefined,
    );
  } catch (cause) {
    if (cause instanceof WorkbenchApiError) throw cause;
    const timedOut = timed && timeout.signal.aborted && !options.signal?.aborted;
    throw new WorkbenchApiError(timedOut ? "The backend did not respond before the request timeout." : "The Workbench backend is unreachable.", 0, timedOut ? "client.timeout" : "client.network_unavailable", "", "Check the service or retry. No local business state was changed.");
  } finally { if (timer) clearTimeout(timer); options.signal?.removeEventListener("abort", abort); }
}
export async function getJson<T>(path: string, options?: RequestOptions): Promise<T> { return (await request(path, {}, options)).json() as Promise<T>; }
export async function getText(path: string, options?: RequestOptions): Promise<string> { return (await request(path, { headers: { Accept: "text/markdown, text/plain" } }, options)).text(); }
export async function mutateJson<T>(method: "POST" | "PUT" | "PATCH" | "DELETE", path: string, body?: unknown, options?: RequestOptions): Promise<T> {
  // The key belongs to the user intent, not to the attempt: it is minted once
  // here and reused by every retry, so a retried write is replayed rather than
  // applied twice. Callers that already hold a key (a dialog the operator opened)
  // pass it in and keep it across their own retries too.
  const idempotencyKey = options?.idempotencyKey ?? newIdempotencyKey();
  const init: RequestInit = { method, ...(body === undefined ? {} : { body: JSON.stringify(body) }) };
  let lastError: unknown;
  for (let attempt = 0; attempt < 2; attempt += 1) {
    try {
      const response = await request(path, init, { ...options, idempotencyKey });
      return response.status === 204 ? undefined as T : response.json() as Promise<T>;
    } catch (cause) {
      lastError = cause;
      // Only a transport failure is retried; a 4xx/5xx is the backend's answer.
      const retryable = cause instanceof WorkbenchApiError && (cause.code === "client.network_unavailable" || cause.code === "client.timeout");
      if (!retryable || attempt === 1) throw cause;
    }
  }
  throw lastError;
}
export function query(values: Record<string, string | number | readonly string[] | undefined>): string {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(values)) {
    if (Array.isArray(value)) value.forEach(item => params.append(key, item));
    else if (value !== undefined) params.set(key, String(value));
  }
  const encoded = params.toString(); return encoded ? `?${encoded}` : "";
}
export async function allPages<T>(path: string, values: Record<string, string | number | readonly string[] | undefined> = {}, signal?: AbortSignal): Promise<T[]> {
  const items: T[] = []; let cursor: string | undefined;
  do {
    const page = await getJson<Collection<T>>(`${path}${query({ ...values, limit: 200, cursor })}`, { signal });
    items.push(...page.items); cursor = page.next_cursor ?? undefined;
  } while (cursor);
  return items;
}

