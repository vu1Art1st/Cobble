/**
 * BFF security-domain client.
 *
 * Sessions live in an HttpOnly cookie; the CSRF token is returned by
 * status/login/init/change-password and mirrored in memory for state-changing
 * same-origin requests. A 401 from a protected API surfaces as a
 * `cobble:auth-expired` window event so the shell can fall back to /#login
 * without each caller repeating the redirect.
 */

export interface AuthSessionInfo {
  id: string;
  created_at: number;
  last_seen_at: number;
  idle_expires_at: number;
  absolute_expires_at: number;
  ip: string;
  user_agent: string;
  current?: boolean;
  revoked?: boolean;
}

export interface AuthStatus {
  initialized: boolean;
  authenticated: boolean;
  username: string | null;
  auth_disabled: boolean;
  basic_auth_enabled: boolean;
  basic_auth_username: string;
  version: string;
  build_id: string;
  terms_version: string;
  csrf_token: string | null;
  session: AuthSessionInfo | null;
}

export interface AuthResult {
  authenticated: boolean;
  username: string;
  csrf_token: string;
  session: AuthSessionInfo;
}

export interface BasicAuthState {
  enabled: boolean;
  username: string;
  password_set: boolean;
  updated_at: number;
}

export interface LegalDocument {
  key: string;
  title: string;
  path: string;
  markdown: string;
  available: boolean;
}

export interface LegalManifest {
  license: string;
  source_url: string;
  version: string;
  build_id: string;
  documents: LegalDocument[];
}

export interface TermsDocument {
  version: string;
  document: string;
  markdown: string;
  source_url: string;
}

export class AuthApiError extends Error {
  readonly code: string;
  readonly status: number;
  readonly requestId: string;

  constructor(message: string, code: string, status: number, requestId = "") {
    super(message);
    this.name = "AuthApiError";
    this.code = code;
    this.status = status;
    this.requestId = requestId;
  }
}

export const AUTH_EXPIRED_EVENT = "cobble:auth-expired";
export const CSRF_FIELD = "X-CSRF-Token";
const TERMS_STORAGE_PREFIX = "cobble.terms.accepted.";

let csrfToken: string | null = null;
let fetchInstalled = false;

export function setCsrfToken(token: string | null): void {
  csrfToken = token;
}

export function getCsrfToken(): string | null {
  return csrfToken;
}

export function installAuthFetch(): void {
  if (fetchInstalled || typeof window === "undefined") return;
  fetchInstalled = true;
  const originalFetch = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    let url: string;
    let requestMethod = "GET";
    let requestHeaders: HeadersInit | undefined;
    if (typeof input === "string") {
      url = input;
    } else if (input instanceof URL) {
      url = input.toString();
    } else {
      url = input.url;
      requestMethod = input.method;
      requestHeaders = input.headers;
    }
    const method = (init?.method ?? requestMethod ?? "GET").toUpperCase();
    let sameOrigin = url.startsWith("/");
    if (!sameOrigin) {
      try {
        sameOrigin = new URL(url, window.location.href).origin === window.location.origin;
      } catch {
        sameOrigin = false;
      }
    }
    const headers = new Headers(init?.headers ?? requestHeaders);
    const safeMethod = method === "GET" || method === "HEAD" || method === "OPTIONS";
    if (sameOrigin && !safeMethod && csrfToken) {
      headers.set(CSRF_FIELD, csrfToken);
    }
    const response = await originalFetch(input, {
      ...init,
      headers,
      credentials: init?.credentials ?? "same-origin",
    });
    if (sameOrigin && response.status === 401 && !url.includes("/api/v1/auth/")) {
      try {
        const cloned = response.clone();
        const payload = (await cloned.json()) as { error?: { code?: string } };
        if (payload.error?.code === "auth.unauthenticated" || payload.error?.code === "auth.csrf_invalid") {
          window.dispatchEvent(new Event(AUTH_EXPIRED_EVENT));
        }
      } catch {
        // Non-JSON 401 (for example a Basic Auth challenge) is left to the caller.
      }
    }
    return response;
  };
}

async function authRequest<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  if (init.body !== undefined && !(init.body instanceof FormData)) {
    headers.set("Content-Type", "application/json");
  }
  if (csrfToken && init.method && init.method !== "GET") {
    headers.set(CSRF_FIELD, csrfToken);
  }
  let response: Response;
  try {
    response = await fetch(path, { ...init, headers });
  } catch {
    throw new AuthApiError("NETWORK", "auth.network_unavailable", 0);
  }
  if (!response.ok) {
    let code = `http.${response.status}`;
    let message = "";
    try {
      const payload = (await response.json()) as {
        error?: { code?: string; message?: string; request_id?: string };
      };
      code = payload.error?.code ?? code;
      message = payload.error?.message ?? "";
    } catch {
      // Keep the HTTP fallback.
    }
    throw new AuthApiError(message, code, response.status);
  }
  return (await response.json()) as T;
}

function remember(result: { csrf_token?: string | null }): void {
  if (result.csrf_token) setCsrfToken(result.csrf_token);
}

export const authApi = {
  status: async (signal?: AbortSignal): Promise<AuthStatus> => {
    const status = await authRequest<AuthStatus>("/api/v1/auth/status", { signal });
    if (status.csrf_token) setCsrfToken(status.csrf_token);
    if (!status.authenticated) setCsrfToken(null);
    return status;
  },
  init: async (input: { username?: string; password: string; terms_accepted: boolean }): Promise<AuthResult> => {
    const result = await authRequest<AuthResult>("/api/v1/auth/init", {
      method: "POST",
      body: JSON.stringify(input),
    });
    remember(result);
    return result;
  },
  login: async (input: { username: string; password: string; terms_accepted?: boolean }): Promise<AuthResult> => {
    const result = await authRequest<AuthResult>("/api/v1/auth/login", {
      method: "POST",
      body: JSON.stringify(input),
    });
    remember(result);
    return result;
  },
  logout: async (): Promise<void> => {
    try {
      await authRequest<{ ok: boolean }>("/api/v1/auth/logout", { method: "POST" });
    } finally {
      setCsrfToken(null);
    }
  },
  changePassword: async (input: { current_password: string; new_password: string }): Promise<AuthResult> => {
    const result = await authRequest<AuthResult>("/api/v1/auth/change-password", {
      method: "POST",
      body: JSON.stringify(input),
    });
    remember(result);
    return result;
  },
  sessions: async (signal?: AbortSignal): Promise<AuthSessionInfo[]> =>
    (await authRequest<{ sessions: AuthSessionInfo[] }>("/api/v1/auth/sessions", { signal })).sessions,
  revokeSession: async (id: string): Promise<void> => {
    await authRequest<{ ok: boolean }>(`/api/v1/auth/sessions/${encodeURIComponent(id)}`, {
      method: "DELETE",
    });
  },
  revokeOtherSessions: async (): Promise<void> => {
    await authRequest<{ ok: boolean }>("/api/v1/auth/sessions/revoke-others", { method: "POST" });
  },
  revokeAllSessions: async (): Promise<void> => {
    await authRequest<{ ok: boolean }>("/api/v1/auth/sessions/revoke-all", { method: "POST" });
  },
  basic: async (signal?: AbortSignal): Promise<BasicAuthState> =>
    authRequest<BasicAuthState>("/api/v1/auth/basic", { signal }),
  putBasic: async (input: { enabled: boolean; username?: string; password?: string }): Promise<BasicAuthState> =>
    authRequest<BasicAuthState>("/api/v1/auth/basic", {
      method: "PUT",
      body: JSON.stringify(input),
    }),
  terms: async (signal?: AbortSignal): Promise<TermsDocument> =>
    authRequest<TermsDocument>("/api/v1/legal/terms", { signal }),
  legalManifest: async (signal?: AbortSignal): Promise<LegalManifest> =>
    authRequest<LegalManifest>("/api/v1/legal/manifest", { signal }),
};

export function hasAcceptedTerms(version: string): boolean {
  try {
    return window.localStorage.getItem(`${TERMS_STORAGE_PREFIX}${version}`) === "1";
  } catch {
    return false;
  }
}

export function acceptTerms(version: string): void {
  try {
    window.localStorage.setItem(`${TERMS_STORAGE_PREFIX}${version}`, "1");
  } catch {
    // Storage may be unavailable in private modes; the modal simply repeats.
  }
}

export const authEvents = {
  expired: AUTH_EXPIRED_EVENT,
};
