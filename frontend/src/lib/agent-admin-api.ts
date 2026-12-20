// Core agent management API client (phase 3 Tier 1.5). Every call goes through
// the same-origin BFF proxy to Cobble core, which is the only writer.
import { agentJson } from "./agent-api";

export interface NetworkSettings { allow_private: boolean; allowed_hosts: string[] }
export interface TrafficSettings {
  enabled: boolean; listen: string; max_body_bytes: number; max_entries: number; quota_bytes: number;
  retain_seconds: number; redact: boolean; redact_headers: string[];
}
export interface WebSearchSettings {
  backend: string; endpoint: string; method: string; api_key_secret: string; max_results: number;
  timeout_seconds: number; result_path: string; headers: Record<string, string>;
}
export interface BrowserSettings {
  enabled: boolean; node_path: string; script_path: string; executable_path: string; headless: boolean;
  ignore_https_errors: boolean; timeout_seconds: number;
}
export interface JudgeSettings { enabled: boolean; model_profile_id: string; timeout_seconds: number; fail_action: string }
export interface PTYSettings { idle_timeout_seconds: number; wall_seconds: number; max_sessions: number; max_output_bytes: number; default_shell: string }
export interface ApprovalSettings { timeout_seconds: number }
export interface AgentSettings {
  network: NetworkSettings; traffic: TrafficSettings; web_search: WebSearchSettings; browser: BrowserSettings;
  judge: JudgeSettings; pty: PTYSettings; approval: ApprovalSettings;
}
export interface SettingsSnapshot { settings: AgentSettings; capabilities: Record<string, unknown> }

export interface PolicyRule {
  id: string; name: string; tool_pattern: string; input_regex: string; priority: number;
  action: "allow" | "deny" | "ask" | string; enabled: boolean; timeout_seconds: number;
  created_at: number; updated_at: number;
}
export interface CustomTool {
  key: string; name: string; description: string; kind: "command" | "script" | "http" | "shell" | string;
  template: string; input_schema: Record<string, unknown>; timeout_seconds: number;
  http_method: string; http_url: string; http_headers: Record<string, string>; http_body: string;
  use_proxy: boolean; deferred: boolean; enabled: boolean; roles: string[];
  default_args: Record<string, unknown>; created_at: number; updated_at: number;
}
export interface SkillSummary {
  name: string; description: string; allowed_tools: string[]; mcps: string[]; files: string[];
  roles: string[]; hidden: boolean;
  usage: { calls: number; misses: number; last_called_at: number; last_miss_at: number };
  mcp_gated_servers: string[];
}
export interface SkillDetail extends Omit<SkillSummary, "mcp_gated_servers" | "usage"> {
  content: string; usage: Array<{ skill: string; role_key: string; calls: number; misses: number; last_called_at: number; last_miss_at: number }>;
}
export interface MCPServer {
  name: string; transport: "stdio" | "http" | "sse" | string; command: string; args: string[];
  env: Record<string, string>; url: string; headers: Record<string, string>; enabled: boolean;
  roles: string[]; timeout_seconds: number; deferred: boolean; last_health: string; last_error: string;
  last_discovered_at: number; created_at: number; updated_at: number;
  gated_by_skill?: boolean;
  tools: Array<{ name: string; description: string; input_schema: Record<string, unknown>; annotations: Record<string, unknown>; discovered_at: number }>;
}
export interface SecretRecord { name: string; hint: string; scope: string; status: string; current_version: number; key_fingerprint: string; created_at: string; updated_at: string }
export interface AuditEntry { seq: number; session_id: string; actor: string; action: string; subject: string; payload_json: string; prev_hash: string; hash: string; created_at: number }
export interface ToolCatalogEntry { name: string; description: string; read_only: boolean; source: string; risk: string; default_action: string }
export interface UsageSummary {
  session_id: string; totals: { turns: number; input_tokens: number; output_tokens: number; tool_runs: number; approvals: number };
  tools: Array<{ name: string; count: number; completed: number; failed: number; denied: number; errors: number }>;
  approvals_by_status: Record<string, number>;
  skills: Array<{ skill: string; role_key: string; calls: number; misses: number; last_called_at: number; last_miss_at: number }>;
  traffic: { entries: number; blob_count: number; blob_bytes: number; oldest_at: number; newest_at: number };
  generated_at: number;
}
export interface TrafficEntry {
  id: number; session_id: string; root_session_id: string; method: string; scheme: string; host: string; port: string;
  path: string; url: string; status: number; req_bytes: number; resp_bytes: number; content_type: string;
  duration_ms: number; redacted: boolean; error: string; created_at: number; req_preview: string; resp_preview: string;
}

const withQuery = (path: string, query: Record<string, string | number | boolean | undefined>): string => {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined && value !== "") params.set(key, String(value));
  }
  const qs = params.toString();
  return qs ? `${path}?${qs}` : path;
};

export const agentAdminApi = {
  getSettings: (signal?: AbortSignal) => agentJson<SettingsSnapshot>("/settings", {}, signal),
  putSetting: (key: string, value: unknown) => agentJson<{ key: string; value: unknown }>(`/settings/${encodeURIComponent(key)}`, { method: "PUT", body: JSON.stringify(value) }),

  listPolicyRules: (signal?: AbortSignal) => agentJson<{ rules: PolicyRule[] }>("/policy/rules", {}, signal).then(r => r.rules),
  createPolicyRule: (rule: Partial<PolicyRule>) => agentJson<{ rule: PolicyRule }>("/policy/rules", { method: "POST", body: JSON.stringify(rule) }).then(r => r.rule),
  updatePolicyRule: (id: string, rule: Partial<PolicyRule>) => agentJson<{ rule: PolicyRule }>(`/policy/rules/${encodeURIComponent(id)}`, { method: "PUT", body: JSON.stringify(rule) }).then(r => r.rule),
  deletePolicyRule: (id: string) => agentJson<{ deleted: boolean }>(`/policy/rules/${encodeURIComponent(id)}`, { method: "DELETE" }),

  getToolCatalog: (role: string, signal?: AbortSignal) => agentJson<{ role: string; tools: ToolCatalogEntry[] }>(withQuery("/tools/catalog", { role }), {}, signal).then(r => r.tools),
  listCustomTools: (signal?: AbortSignal) => agentJson<{ tools: CustomTool[] }>("/tools/custom", {}, signal).then(r => r.tools),
  createCustomTool: (tool: Partial<CustomTool>) => agentJson<{ tool: CustomTool }>("/tools/custom", { method: "POST", body: JSON.stringify(tool) }).then(r => r.tool),
  updateCustomTool: (key: string, tool: Partial<CustomTool>) => agentJson<{ tool: CustomTool }>(`/tools/custom/${encodeURIComponent(key)}`, { method: "PUT", body: JSON.stringify(tool) }).then(r => r.tool),
  deleteCustomTool: (key: string) => agentJson<{ deleted: boolean }>(`/tools/custom/${encodeURIComponent(key)}`, { method: "DELETE" }),
  testCustomTool: (body: { key?: string; tool?: Partial<CustomTool>; input?: unknown; session_id?: string }) =>
    agentJson<{ tool_run: { id: string; status: string; is_error: boolean; exit_code: number; duration_ms: number; output: string; artifact_id: string; evidence_id: string } }>("/tools/custom/test", { method: "POST", body: JSON.stringify(body) }),

  listSkills: (signal?: AbortSignal) => agentJson<{ skills: SkillSummary[]; root: string }>("/skills", {}, signal),
  getSkill: (name: string, signal?: AbortSignal) => agentJson<SkillDetail>(`/skills/${encodeURIComponent(name)}`, {}, signal),
  createSkill: (name: string, content: string) => agentJson<{ skill: { name: string } }>("/skills", { method: "POST", body: JSON.stringify({ name, content }) }),
  updateSkillMeta: (name: string, body: { roles: string[]; hidden: boolean }) =>
    agentJson<{ skill: string }>(`/skills/${encodeURIComponent(name)}`, { method: "PUT", body: JSON.stringify(body) }),
  deleteSkill: (name: string) => agentJson<{ deleted: boolean }>(`/skills/${encodeURIComponent(name)}`, { method: "DELETE" }),
  renameSkill: (name: string, newName: string) =>
    agentJson<{ name: string }>(`/skills/${encodeURIComponent(name)}/rename`, { method: "POST", body: JSON.stringify({ new_name: newName }) }),
  getSkillFile: (name: string, filePath: string, signal?: AbortSignal) =>
    agentJson<{ content: string }>(withQuery(`/skills/${encodeURIComponent(name)}/file`, { path: filePath }), {}, signal).then(r => r.content),
  putSkillFile: (name: string, filePath: string, content: string) =>
    agentJson<{ name: string; path: string }>(`/skills/${encodeURIComponent(name)}/file`, { method: "PUT", body: JSON.stringify({ path: filePath, content }) }),
  uploadSkill: (name: string, overwrite: boolean, file: File) => {
    const form = new FormData();
    form.append("name", name);
    form.append("overwrite", overwrite ? "true" : "false");
    form.append("file", file, file.name);
    return agentJson<{ name: string; files: number }>("/skills/upload", { method: "POST", body: form });
  },

  listMCPServers: (signal?: AbortSignal) => agentJson<{ servers: MCPServer[] }>("/mcp/servers", {}, signal).then(r => r.servers),
  createMCPServer: (server: Partial<MCPServer>) => agentJson<{ server: MCPServer }>("/mcp/servers", { method: "POST", body: JSON.stringify(server) }).then(r => r.server),
  updateMCPServer: (name: string, server: Partial<MCPServer>) => agentJson<{ server: MCPServer }>(`/mcp/servers/${encodeURIComponent(name)}`, { method: "PUT", body: JSON.stringify(server) }).then(r => r.server),
  deleteMCPServer: (name: string) => agentJson<{ deleted: boolean }>(`/mcp/servers/${encodeURIComponent(name)}`, { method: "DELETE" }),
  testMCPServer: (name: string) => agentJson<{ ok: boolean; tools: number; error?: string }>(`/mcp/servers/${encodeURIComponent(name)}/test`, { method: "POST", body: "{}" }),
  discoverMCPServer: (name: string) => agentJson<{ ok: boolean; tools: number; error?: string; server?: MCPServer }>(`/mcp/servers/${encodeURIComponent(name)}/discover`, { method: "POST", body: "{}" }),
  setMCPServerEnabled: (name: string, enabled: boolean) => agentJson<{ server: MCPServer }>(`/mcp/servers/${encodeURIComponent(name)}/enabled`, { method: "POST", body: JSON.stringify({ enabled }) }),

  listSecrets: (signal?: AbortSignal) => agentJson<{ available: boolean; secrets: SecretRecord[] }>("/secrets", {}, signal),
  setSecret: (name: string, value: string, hint: string) => agentJson<{ secret: SecretRecord }>("/secrets", { method: "POST", body: JSON.stringify({ name, value, hint }) }),
  deleteSecret: (name: string) => agentJson<{ deleted: boolean }>(`/secrets/${encodeURIComponent(name)}`, { method: "DELETE" }),

  listAudit: (query: { session_id?: string; limit?: number }, signal?: AbortSignal) =>
    agentJson<{ entries: AuditEntry[] }>(withQuery("/audit", query), {}, signal).then(r => r.entries),
  verifyAudit: () => agentJson<{ valid: boolean; broken_seq: number }>("/audit/verify"),
  getUsage: (sessionId?: string, signal?: AbortSignal) => agentJson<UsageSummary>(withQuery("/usage", { session_id: sessionId }), {}, signal),
  listTraffic: (query: { session_id?: string; scope?: string; host?: string; query?: string; limit?: number }, signal?: AbortSignal) =>
    agentJson<{ entries: TrafficEntry[]; total: number; stats: { entries: number; blob_count: number; blob_bytes: number }; scope: string }>(withQuery("/traffic", query), {}, signal),
  cleanupTraffic: () => agentJson<{ deleted_entries: number; deleted_blobs: number }>("/traffic/cleanup", { method: "POST" }),
  purgeTraffic: () => agentJson<{ purged: boolean }>("/traffic", { method: "DELETE" }),
};

/* ------------------------------------------------------------------ */
/* Phase 4: role editing, prompt versions, visibility, workspace, library */
/* ------------------------------------------------------------------ */

export interface AgentRoleDetail {
  key: string; name: string; description: string; system_prompt: string;
  run_seconds: number; max_turns: number; default_model_profile_id: string;
  enabled: boolean; builtin: boolean; version: number; created_at: number; updated_at: number;
  default_name?: string; default_description?: string; default_run_seconds?: number;
  default_max_turns?: number; default_system_prompt?: string; is_default?: boolean;
}
export interface AgentRoleVersion {
  id: number; role_key: string; version: number; name: string; description: string;
  system_prompt: string; run_seconds: number; max_turns: number; default_model_profile_id: string;
  enabled: boolean; note: string; source: string; created_at: number;
}
export interface RolePreview {
  role_key: string; effective_prompt: string; editable_prompt: string;
  fixed_sections: { method_card: string; evidence_priority: string; collaboration: string; research_protocol: boolean; research_gate_text: string; runtime_prompt: string };
  variables_supported: boolean; variables: Record<string, string>; sample_values?: Record<string, string>; note: string;
}
export interface RoleVisibilityResource { name: string; allowed: boolean; roles: string[]; enabled?: boolean; hidden?: boolean; key?: string; kind?: string; transport?: string }
export interface RoleVisibility {
  role_key: string; mcp: RoleVisibilityResource[]; skills: RoleVisibilityResource[];
  custom_tools: RoleVisibilityResource[]; builtin_tools: Array<{ name: string; source: string }>;
  worker_tools_readonly: boolean;
}
export interface WorkspaceEntry { name: string; path: string; type: "dir" | "file" | "symlink" | "other" | string; size: number; modified: number; blocked?: boolean }
export interface WorkspaceListing {
  root: string; session_id: string; path: string; readonly: boolean; entries: WorkspaceEntry[];
  roots: Array<{ root: string; readonly: boolean }>; read_limit_bytes: number; write_limit_bytes: number;
}
export interface WorkspaceFile {
  root: string; session_id: string; path: string; readonly: boolean; size: number;
  truncated: boolean; binary: boolean; read_limit_bytes: number; sha256: string; content: string;
}
export interface LibraryFile { name: string; size: number; sha256: string }
export interface LibraryChallenge {
  id: string; title: string; description: string; source: string; category: string;
  flag_format: string; tags: string[]; files: LibraryFile[]; created_at: number; updated_at: number;
  files_base?: string;
}

const workspaceQuery = (root: string, path: string, extra?: Record<string, string>) => {
  const params = new URLSearchParams();
  if (root) params.set("root", root);
  if (path) params.set("path", path);
  for (const [key, value] of Object.entries(extra ?? {})) params.set(key, value);
  const qs = params.toString();
  return qs ? `?${qs}` : "";
};
const workspaceBase = (sessionId: string | null) =>
  sessionId ? `/sessions/${encodeURIComponent(sessionId)}/workspace` : "/workspace";

export const phase4AdminApi = {
  listRoles: (signal?: AbortSignal) => agentJson<{ roles: AgentRoleDetail[] }>("/roles", {}, signal).then(r => r.roles),
  putRole: (key: string, body: Partial<AgentRoleDetail> & { note?: string }) =>
    agentJson<{ role: AgentRoleDetail; version: AgentRoleVersion }>(`/roles/${encodeURIComponent(key)}`, { method: "PUT", body: JSON.stringify(body) }),
  listRoleVersions: (key: string, signal?: AbortSignal) =>
    agentJson<{ role_key: string; versions: AgentRoleVersion[]; current_version: number; current_prompt_sha256: string }>(`/roles/${encodeURIComponent(key)}/versions`, {}, signal),
  getRoleVersion: (key: string, version: number, signal?: AbortSignal) =>
    agentJson<{ version: AgentRoleVersion }>(`/roles/${encodeURIComponent(key)}/versions/${version}`, {}, signal).then(r => r.version),
  restoreRoleVersion: (key: string, version: number, note?: string) =>
    agentJson<{ role: AgentRoleDetail; version: AgentRoleVersion }>(`/roles/${encodeURIComponent(key)}/versions/${version}/restore`, { method: "POST", body: JSON.stringify({ note: note ?? "" }) }),
  restoreRoleDefault: (key: string) =>
    agentJson<{ role: AgentRoleDetail; version: AgentRoleVersion }>(`/roles/${encodeURIComponent(key)}/restore-default`, { method: "POST", body: JSON.stringify({}) }),
  previewRolePrompt: (key: string, systemPrompt?: string) =>
    agentJson<RolePreview>(`/roles/${encodeURIComponent(key)}/prompt/preview`, { method: "POST", body: JSON.stringify(systemPrompt === undefined ? {} : { system_prompt: systemPrompt }) }),
  getRoleVisibility: (key: string, signal?: AbortSignal) =>
    agentJson<RoleVisibility>(`/roles/${encodeURIComponent(key)}/visibility`, {}, signal),
  setRoleVisibility: (key: string, body: { kind: "mcp" | "skill" | "custom_tool"; name: string; allowed: boolean }) =>
    agentJson<{ role_key: string; kind: string; name: string; allowed: boolean; roles: string[] }>(`/roles/${encodeURIComponent(key)}/visibility`, { method: "POST", body: JSON.stringify(body) }),

  listWorkspace: (sessionId: string | null, root: string, path: string, signal?: AbortSignal) =>
    agentJson<WorkspaceListing>(`${workspaceBase(sessionId)}${workspaceQuery(root, path)}`, {}, signal),
  readWorkspaceFile: (sessionId: string | null, root: string, path: string, signal?: AbortSignal) =>
    agentJson<WorkspaceFile>(`${workspaceBase(sessionId)}/file${workspaceQuery(root, path)}`, {}, signal),
  writeWorkspaceFile: (sessionId: string | null, root: string, path: string, content: string) =>
    agentJson<{ ok: boolean; path: string; size: number; sha256: string }>(
      `${workspaceBase(sessionId)}/file${workspaceQuery(root, "")}`,
      { method: "PUT", body: JSON.stringify({ path, content }) },
    ),
  mkdirWorkspace: (sessionId: string | null, root: string, path: string) =>
    agentJson<{ ok: boolean; path: string }>(`${workspaceBase(sessionId)}/mkdir${workspaceQuery(root, "")}`, { method: "POST", body: JSON.stringify({ path }) }),
  renameWorkspace: (sessionId: string | null, root: string, from: string, to: string) =>
    agentJson<{ ok: boolean; from: string; to: string }>(`${workspaceBase(sessionId)}/rename${workspaceQuery(root, from)}`, { method: "POST", body: JSON.stringify({ from, to }) }),
  deleteWorkspace: (sessionId: string | null, root: string, path: string, recursive: boolean) =>
    agentJson<{ ok: boolean }>(`${workspaceBase(sessionId)}${workspaceQuery(root, path, recursive ? { recursive: "1" } : undefined)}`, { method: "DELETE" }),
  uploadWorkspace: (sessionId: string | null, root: string, path: string, files: File[]) => {
    const form = new FormData();
    for (const file of files) form.append("files", file, file.name);
    return agentJson<{ root: string; path: string; uploads: Array<{ name: string; path: string; size: number; sha256: string }> }>(
      `${workspaceBase(sessionId)}/upload${workspaceQuery(root, path)}`,
      { method: "POST", body: form },
    );
  },
  workspaceDownloadUrl: (sessionId: string | null, root: string, path: string) =>
    `/api/v1/agent${workspaceBase(sessionId)}/download${workspaceQuery(root, path)}`,

  listLibrary: (query: string, signal?: AbortSignal) =>
    agentJson<{ challenges: LibraryChallenge[] }>(`/library${query ? `?q=${encodeURIComponent(query)}` : ""}`, {}, signal).then(r => r.challenges),
  getLibrary: (id: string, signal?: AbortSignal) =>
    agentJson<{ challenge: LibraryChallenge }>(`/library/${encodeURIComponent(id)}`, {}, signal).then(r => r.challenge),
  importLibraryForm: (form: FormData) => agentJson<{ challenge: LibraryChallenge }>("/library/import", { method: "POST", body: form }),
  importLibraryJson: (body: { title: string; description?: string; source?: string; category?: string; flag_format?: string; tags?: string[]; files?: Array<{ filename: string; content_base64: string }> }) =>
    agentJson<{ challenge: LibraryChallenge }>("/library/import", { method: "POST", body: JSON.stringify(body) }),
  importLibraryCTFd: (body: { base_url?: string; challenge_id?: string; url?: string; token?: string; cookie?: string }) =>
    agentJson<{ challenge: LibraryChallenge }>("/library/import/ctfd", { method: "POST", body: JSON.stringify(body) }).then(r => r.challenge),
  libraryExportUrl: (id: string) => `/api/v1/agent/library/${encodeURIComponent(id)}/export`,
  deleteLibrary: (id: string) => agentJson<{ deleted: boolean }>(`/library/${encodeURIComponent(id)}`, { method: "DELETE" }),
  libraryFileUrl: (id: string, name: string, inline = false) =>
    `/api/v1/agent/library/${encodeURIComponent(id)}/files/${encodeURIComponent(name)}${inline ? "?inline=1" : ""}`,
  attachLibraryFiles: (sessionId: string, challengeId: string, files?: string[]) =>
    agentJson<{ uploads: Array<{ id: string; name: string; original_name?: string; size: number; path: string; sha256?: string }> }>(
      `/sessions/${encodeURIComponent(sessionId)}/uploads/from-library`,
      { method: "POST", body: JSON.stringify({ challenge_id: challengeId, files: files ?? [] }) },
    ),
};
