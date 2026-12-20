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
