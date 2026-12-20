import { useEffect, useMemo, useState } from "react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Field, Notice, PageHeader } from "@/components/workbench/Primitives";
import { enumLabel, t } from "@/i18n";
import {
  agentAdminApi,
  type AuditEntry,
  type CustomTool,
  type MCPServer,
  type PolicyRule,
  type SecretRecord,
  type SettingsSnapshot,
  type SkillDetail,
  type SkillSummary,
  type ToolCatalogEntry,
  type TrafficEntry,
  type UsageSummary,
} from "@/lib/agent-admin-api";

const ROLES = ["triage", "command", "solver", "writeup"] as const;

function parseJson<T>(text: string, fallback: T): T {
  try {
    return JSON.parse(text) as T;
  } catch {
    return fallback;
  }
}

function AdminPanel({ title, testId, children }: { title: string; testId?: string; children: React.ReactNode }) {
  return (
    <section className="panel" data-testid={testId}>
      <h3>{title}</h3>
      {children}
    </section>
  );
}

function RolePicker({ roles, onChange, testPrefix }: { roles: string[]; onChange: (roles: string[]) => void; testPrefix: string }) {
  return (
    <div className="admin-role-row">
      {ROLES.map(role => (
        <label key={role} className="toggle-label">
          <input
            type="checkbox"
            data-testid={`${testPrefix}-role-${role}`}
            checked={roles.includes(role)}
            onChange={event => onChange(event.target.checked ? [...roles, role] : roles.filter(r => r !== role))}
          />
          {role}
        </label>
      ))}
    </div>
  );
}

// ---------- Agent tools (custom tools + catalog) ----------

function defaultToolDraft(): CustomTool {
  return {
    key: "", name: "", description: "", kind: "command", template: "", input_schema: { type: "object", properties: {} },
    timeout_seconds: 60, http_method: "GET", http_url: "", http_headers: {}, http_body: "", use_proxy: false,
    deferred: false, enabled: true, roles: ["command", "solver"], default_args: {}, created_at: 0, updated_at: 0,
  };
}

export function AgentToolsView({ embedded = false }: { embedded?: boolean } = {}) {
  const [tools, setTools] = useState<CustomTool[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [message, setMessage] = useState("");
  const [draft, setDraft] = useState<CustomTool | null>(null);
  const [editingKey, setEditingKey] = useState("");
  const [schemaText, setSchemaText] = useState("{}");
  const [headersText, setHeadersText] = useState("{}");
  const [defaultsText, setDefaultsText] = useState("{}");
  const [testInput, setTestInput] = useState("{}");
  const [testOutput, setTestOutput] = useState("");
  const [pendingDelete, setPendingDelete] = useState("");
  const [catalogRole, setCatalogRole] = useState("command");
  const [catalog, setCatalog] = useState<ToolCatalogEntry[]>([]);
  const [busy, setBusy] = useState(false);

  const load = async () => {
    setError(null);
    try {
      const list = await agentAdminApi.listCustomTools();
      setTools(list);
      setLoading(false);
    } catch (cause) {
      setError(cause);
      setLoading(false);
    }
  };
  const loadCatalog = async (role: string) => {
    try {
      setCatalog(await agentAdminApi.getToolCatalog(role));
    } catch (cause) {
      setError(cause);
    }
  };
  useEffect(() => { void load(); }, []);
  useEffect(() => { void loadCatalog(catalogRole); }, [catalogRole]);

  const startCreate = () => {
    const next = defaultToolDraft();
    setEditingKey("");
    setDraft(next);
    setSchemaText(JSON.stringify(next.input_schema));
    setHeadersText("{}");
    setDefaultsText("{}");
    setTestOutput("");
    setMessage("");
  };
  const startEdit = (tool: CustomTool) => {
    setEditingKey(tool.key);
    setDraft({ ...tool });
    setSchemaText(JSON.stringify(tool.input_schema ?? {}, null, 2));
    setHeadersText(JSON.stringify(tool.http_headers ?? {}, null, 2));
    setDefaultsText(JSON.stringify(tool.default_args ?? {}, null, 2));
    setTestOutput("");
    setMessage("");
  };

  const buildPayload = (): Partial<CustomTool> | null => {
    if (!draft) return null;
    let schema: unknown;
    let headers: unknown;
    let defaults: unknown;
    try {
      schema = JSON.parse(schemaText || "{}");
      headers = JSON.parse(headersText || "{}");
      defaults = JSON.parse(defaultsText || "{}");
    } catch {
      setError(t("admin.badJson"));
      return null;
    }
    return {
      ...draft, key: draft.key.trim(), input_schema: schema as Record<string, unknown>,
      http_headers: headers as Record<string, string>, default_args: defaults as Record<string, unknown>,
    };
  };

  const save = async () => {
    const payload = buildPayload();
    if (!payload) return;
    setBusy(true);
    setMessage("");
    setError(null);
    try {
      if (editingKey) {
        await agentAdminApi.updateCustomTool(editingKey, payload);
        setMessage(t("admin.saved"));
      } else {
        await agentAdminApi.createCustomTool(payload);
        setMessage(t("admin.created"));
        setEditingKey(String(payload.key ?? ""));
      }
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };

  const testRun = async () => {
    const payload = buildPayload();
    if (!payload) return;
    let input: unknown;
    try {
      input = JSON.parse(testInput || "{}");
    } catch {
      setError(t("admin.badJson"));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const result = await agentAdminApi.testCustomTool({ tool: payload, input });
      setTestOutput(`${result.tool_run.status}${result.tool_run.is_error ? " (error)" : ""} · ${result.tool_run.duration_ms}ms\n${result.tool_run.output}`);
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };

  const remove = async (key: string) => {
    setBusy(true);
    try {
      await agentAdminApi.deleteCustomTool(key);
      setPendingDelete("");
      if (editingKey === key) setDraft(null);
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className={embedded ? "agent-admin-embedded" : "page"} data-testid={embedded ? "agent-tools-section" : "page-agent-tools"}>
      {!embedded && <PageHeader title={t("nav.agentTools")} description={t("admin.tools.description")} action={<Button data-testid="custom-tool-new" onClick={startCreate}>{t("common.new")}</Button>} />}
      {embedded && <div className="section-actions"><Button data-testid="custom-tool-new" onClick={startCreate}>{t("common.new")}</Button></div>}
      {error !== null && <ErrorNotice error={error} dismiss={() => setError(null)} />}
      {message && <Notice tone="success" testId="admin-message">{message}</Notice>}
      <div className="admin-split">
        <AdminPanel title={t("admin.tools.customList")} testId="custom-tool-list">
          {loading && <p role="status">{t("common.loading")}</p>}
          {!loading && tools.length === 0 && <p className="muted-copy">{t("admin.tools.empty")}</p>}
          {tools.map(tool => (
            <div key={tool.key} className={editingKey === tool.key ? "admin-row selected" : "admin-row"} data-testid={`custom-tool-row-${tool.key}`}>
              <div>
                <strong>{tool.key}</strong> <span className="agent-pill">{tool.kind}</span>
                {!tool.enabled && <span className="agent-pill bad">{t("admin.disabled")}</span>}
                {tool.deferred && <span className="agent-pill warn">{t("admin.deferred")}</span>}
                <div className="muted-copy">{tool.description}</div>
              </div>
              <div className="admin-row-actions">
                <Button size="sm" variant="outline" data-testid={`custom-tool-edit-${tool.key}`} onClick={() => startEdit(tool)}>{t("admin.edit")}</Button>
                {pendingDelete === tool.key ? (
                  <>
                    <Button size="sm" variant="destructive" data-testid={`custom-tool-delete-confirm-${tool.key}`} disabled={busy} onClick={() => void remove(tool.key)}>{t("admin.confirmDelete")}</Button>
                    <Button size="sm" variant="ghost" onClick={() => setPendingDelete("")}>{t("common.cancel")}</Button>
                  </>
                ) : (
                  <Button size="sm" variant="destructive" data-testid={`custom-tool-delete-${tool.key}`} onClick={() => setPendingDelete(tool.key)}>{t("admin.delete")}</Button>
                )}
              </div>
            </div>
          ))}
        </AdminPanel>

        {draft && (
          <AdminPanel title={editingKey ? t("admin.tools.editTitle") : t("admin.tools.createTitle")} testId="custom-tool-editor">
            <div className="admin-form-grid">
              <Field label={t("admin.tools.key")} hint="[a-z0-9_-]{1,64}">
                <input data-testid="custom-tool-key" value={draft.key} disabled={Boolean(editingKey)} onChange={e => setDraft({ ...draft, key: e.target.value })} />
              </Field>
              <Field label={t("admin.tools.name")}><input data-testid="custom-tool-name" value={draft.name} onChange={e => setDraft({ ...draft, name: e.target.value })} /></Field>
              <Field label={t("admin.tools.kind")}>
                <select data-testid="custom-tool-kind" value={draft.kind} onChange={e => setDraft({ ...draft, kind: e.target.value })}>
                  {["command", "script", "http", "shell"].map(kind => <option key={kind} value={kind}>{kind}</option>)}
                </select>
              </Field>
              <Field label={t("admin.tools.timeout")}><input data-testid="custom-tool-timeout" type="number" min={1} max={900} value={draft.timeout_seconds} onChange={e => setDraft({ ...draft, timeout_seconds: Number(e.target.value) })} /></Field>
            </div>
            <Field label={t("admin.tools.descriptionLabel")}><input data-testid="custom-tool-description" value={draft.description} onChange={e => setDraft({ ...draft, description: e.target.value })} /></Field>
            <Field label={draft.kind === "shell" ? t("admin.tools.shellDeclaration") : t("admin.tools.template")} hint={t("admin.tools.templateHint")}>
              <textarea data-testid="custom-tool-template" rows={5} value={draft.template} onChange={e => setDraft({ ...draft, template: e.target.value })} />
            </Field>
            {draft.kind === "http" && (
              <>
                <div className="admin-form-grid">
                  <Field label={t("admin.tools.httpMethod")}>
                    <select data-testid="custom-tool-http-method" value={draft.http_method} onChange={e => setDraft({ ...draft, http_method: e.target.value })}>
                      {["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"].map(m => <option key={m} value={m}>{m}</option>)}
                    </select>
                  </Field>
                  <Field label={t("admin.tools.httpUrl")}><input data-testid="custom-tool-http-url" value={draft.http_url} onChange={e => setDraft({ ...draft, http_url: e.target.value })} /></Field>
                </div>
                <Field label={t("admin.tools.httpHeaders")} hint={t("admin.tools.secretHint")}>
                  <textarea data-testid="custom-tool-http-headers" rows={2} value={headersText} onChange={e => setHeadersText(e.target.value)} />
                </Field>
                <Field label={t("admin.tools.httpBody")}>
                  <textarea data-testid="custom-tool-http-body" rows={2} value={draft.http_body} onChange={e => setDraft({ ...draft, http_body: e.target.value })} />
                </Field>
              </>
            )}
            <Field label={t("admin.tools.inputSchema")} hint={t("admin.tools.schemaHint")}>
              <textarea data-testid="custom-tool-schema" rows={4} value={schemaText} onChange={e => setSchemaText(e.target.value)} />
            </Field>
            <Field label={t("admin.tools.defaultArgs")}>
              <textarea data-testid="custom-tool-defaults" rows={2} value={defaultsText} onChange={e => setDefaultsText(e.target.value)} />
            </Field>
            <div className="admin-form-grid">
              <div>
                <span className="agent-mono-label">{t("admin.roles")}</span>
                <RolePicker roles={draft.roles} onChange={roles => setDraft({ ...draft, roles })} testPrefix="custom-tool" />
              </div>
              <div className="admin-checks">
                <label className="toggle-label"><input data-testid="custom-tool-enabled" type="checkbox" checked={draft.enabled} onChange={e => setDraft({ ...draft, enabled: e.target.checked })} />{t("admin.enabled")}</label>
                <label className="toggle-label"><input data-testid="custom-tool-deferred" type="checkbox" checked={draft.deferred} onChange={e => setDraft({ ...draft, deferred: e.target.checked })} />{t("admin.deferred")}</label>
              </div>
            </div>
            <div className="admin-row-actions">
              <Button data-testid="custom-tool-save" disabled={busy} onClick={() => void save()}>{t("common.save")}</Button>
              {draft.kind !== "shell" && <Button variant="outline" data-testid="custom-tool-test" disabled={busy} onClick={() => void testRun()}>{t("admin.test")}</Button>}
              <Button variant="ghost" onClick={() => setDraft(null)}>{t("common.close")}</Button>
            </div>
            {draft.kind !== "shell" && (
              <Field label={t("admin.tools.testInput")}>
                <textarea data-testid="custom-tool-test-input" rows={2} value={testInput} onChange={e => setTestInput(e.target.value)} />
              </Field>
            )}
            {testOutput && <pre className="agent-code-block" data-testid="custom-tool-test-output">{testOutput}</pre>}
          </AdminPanel>
        )}
      </div>

      <AdminPanel title={t("admin.tools.catalog")} testId="agent-tool-catalog">
        <Field label={t("admin.roles")}>
          <select data-testid="tool-catalog-role" value={catalogRole} onChange={e => setCatalogRole(e.target.value)}>
            {ROLES.map(role => <option key={role} value={role}>{role}</option>)}
          </select>
        </Field>
        <div className="data-table-wrap">
          <table className="data-table">
          <thead><tr><th>{t("admin.tools.colName")}</th><th>{t("admin.tools.colSource")}</th><th>{t("admin.tools.colRisk")}</th><th>{t("admin.tools.colAction")}</th><th>{t("admin.tools.colDescription")}</th></tr></thead>
          <tbody>
            {catalog.map(item => (
              <tr key={item.name} data-testid={`agent-tool-${item.name}`}>
                <td><code>{item.name}</code></td><td>{item.source}</td><td>{item.risk || "-"}</td><td>{item.default_action || "-"}</td>
                <td className="muted-copy">{item.description}</td>
              </tr>
            ))}
          </tbody>
        </table>
        </div>
      </AdminPanel>
    </div>
  );
}

// ---------- Skills ----------

export function AgentSkillsView() {
  const [skills, setSkills] = useState<SkillSummary[]>([]);
  const [root, setRoot] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [message, setMessage] = useState("");
  const [selected, setSelected] = useState("");
  const [detail, setDetail] = useState<SkillDetail | null>(null);
  const [file, setFile] = useState("SKILL.md");
  const [content, setContent] = useState("");
  const [roles, setRoles] = useState<string[]>([]);
  const [hidden, setHidden] = useState(false);
  const [newName, setNewName] = useState("");
  const [renameTo, setRenameTo] = useState("");
  const [uploadName, setUploadName] = useState("");
  const [uploadFile, setUploadFile] = useState<File | null>(null);
  const [overwrite, setOverwrite] = useState(false);
  const [pendingDelete, setPendingDelete] = useState("");
  const [busy, setBusy] = useState(false);

  const loadList = async () => {
    setError(null);
    try {
      const result = await agentAdminApi.listSkills();
      setSkills(result.skills);
      setRoot(result.root);
      setLoading(false);
    } catch (cause) {
      setError(cause);
      setLoading(false);
    }
  };
  const openSkill = async (name: string, nextFile = "SKILL.md") => {
    setError(null);
    try {
      const info = await agentAdminApi.getSkill(name);
      setSelected(name);
      setDetail(info);
      setRoles(info.roles ?? []);
      setHidden(Boolean(info.hidden));
      setFile(nextFile);
      setRenameTo(name);
      const fileContent = nextFile === "SKILL.md" ? info.content : await agentAdminApi.getSkillFile(name, nextFile);
      setContent(fileContent);
    } catch (cause) {
      setError(cause);
    }
  };
  useEffect(() => { void loadList(); }, []);

  const saveFile = async () => {
    if (!selected) return;
    setBusy(true);
    setMessage("");
    setError(null);
    try {
      await agentAdminApi.putSkillFile(selected, file, content);
      setMessage(t("admin.saved"));
      await loadList();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const saveMeta = async () => {
    if (!selected) return;
    setBusy(true);
    setError(null);
    try {
      await agentAdminApi.updateSkillMeta(selected, { roles, hidden });
      setMessage(t("admin.saved"));
      await loadList();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const createSkill = async () => {
    if (!newName.trim()) return;
    setBusy(true);
    setError(null);
    try {
      await agentAdminApi.createSkill(newName.trim(), "");
      setNewName("");
      await loadList();
      await openSkill(newName.trim());
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const upload = async () => {
    if (!uploadName.trim() || !uploadFile) return;
    setBusy(true);
    setError(null);
    try {
      await agentAdminApi.uploadSkill(uploadName.trim(), overwrite, uploadFile);
      setUploadFile(null);
      setMessage(t("admin.skills.uploaded"));
      await loadList();
      await openSkill(uploadName.trim());
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const rename = async () => {
    if (!selected || !renameTo.trim() || renameTo === selected) return;
    setBusy(true);
    setError(null);
    try {
      await agentAdminApi.renameSkill(selected, renameTo.trim());
      await loadList();
      await openSkill(renameTo.trim());
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const remove = async () => {
    if (!selected) return;
    setBusy(true);
    setError(null);
    try {
      await agentAdminApi.deleteSkill(selected);
      setPendingDelete("");
      setSelected("");
      setDetail(null);
      await loadList();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="page" data-testid="page-skills">
      <PageHeader title={t("nav.skills")} description={t("admin.skills.description")} />
      {error !== null && <ErrorNotice error={error} dismiss={() => setError(null)} />}
      {message && <Notice tone="success" testId="admin-message">{message}</Notice>}
      <div className="admin-split">
        <AdminPanel title={t("admin.skills.list")} testId="skills-list">
          <p className="muted-copy">{root}</p>
          {loading && <p role="status">{t("common.loading")}</p>}
          {!loading && skills.length === 0 && <p className="muted-copy">{t("admin.skills.empty")}</p>}
          {skills.map(skill => (
            <button key={skill.name} type="button" className={selected === skill.name ? "admin-row selected" : "admin-row"} data-testid={`skill-row-${skill.name}`} onClick={() => void openSkill(skill.name)}>
              <strong>{skill.name}</strong>
              {skill.hidden && <span className="agent-pill bad">{t("admin.hidden")}</span>}
              <span className="agent-pill">{t("admin.skills.calls", { count: skill.usage.calls })}</span>
              <span className="agent-pill">{t("admin.skills.misses", { count: skill.usage.misses })}</span>
              <div className="muted-copy">{skill.description}</div>
            </button>
          ))}
          <div className="admin-create-row">
            <input data-testid="skill-new-name" aria-label={t("admin.skills.newNameAria")} placeholder={t("admin.skills.newName")} value={newName} onChange={e => setNewName(e.target.value)} />
            <Button size="sm" data-testid="skill-create" disabled={busy} onClick={() => void createSkill()}>{t("common.new")}</Button>
          </div>
          <Field label={t("admin.skills.uploadZip")} hint={t("admin.skills.uploadHint")}>
            <input data-testid="skill-upload-name" aria-label={t("admin.skills.newNameAria")} placeholder={t("admin.skills.newName")} value={uploadName} onChange={e => setUploadName(e.target.value)} />
            <input data-testid="skill-upload-file" type="file" accept=".zip,application/zip" aria-label={t("admin.skills.uploadZip")} onChange={e => setUploadFile(e.target.files?.[0] ?? null)} />
            <label className="toggle-label"><input data-testid="skill-upload-overwrite" type="checkbox" checked={overwrite} onChange={e => setOverwrite(e.target.checked)} />{t("admin.skills.overwrite")}</label>
            <Button size="sm" data-testid="skill-upload" disabled={busy || !uploadFile || !uploadName.trim()} onClick={() => void upload()}>{t("admin.skills.upload")}</Button>
          </Field>
        </AdminPanel>

        {detail && (
          <AdminPanel title={selected} testId="skill-editor">
            <p className="muted-copy">{detail.description}</p>
            <div className="admin-checks">
              <RolePicker roles={roles} onChange={setRoles} testPrefix="skill" />
              <label className="toggle-label"><input data-testid="skill-hidden" type="checkbox" checked={hidden} onChange={e => setHidden(e.target.checked)} />{t("admin.hidden")}</label>
              <Button size="sm" data-testid="skill-meta-save" disabled={busy} onClick={() => void saveMeta()}>{t("admin.skills.saveVisibility")}</Button>
            </div>
            <p className="muted-copy" data-testid="skill-mcps">{t("admin.skills.mcps")}: {detail.mcps.length ? detail.mcps.join(", ") : "-"}</p>
            <div className="admin-row-actions">
              <input data-testid="skill-rename-input" aria-label={t("admin.skills.renameAria")} value={renameTo} onChange={e => setRenameTo(e.target.value)} />
              <Button size="sm" variant="outline" data-testid="skill-rename" disabled={busy} onClick={() => void rename()}>{t("admin.skills.rename")}</Button>
              {pendingDelete === selected ? (
                <>
                  <Button size="sm" variant="destructive" data-testid="skill-delete-confirm" disabled={busy} onClick={() => void remove()}>{t("admin.confirmDelete")}</Button>
                  <Button size="sm" variant="ghost" onClick={() => setPendingDelete("")}>{t("common.cancel")}</Button>
                </>
              ) : (
                <Button size="sm" variant="destructive" data-testid="skill-delete" onClick={() => setPendingDelete(selected)}>{t("admin.delete")}</Button>
              )}
            </div>
            <div className="admin-skill-files">
              {detail.files.map(item => (
                <button key={item} type="button" className={file === item ? "admin-file selected" : "admin-file"} data-testid={`skill-file-${item.replace(/[^a-zA-Z0-9_-]/g, "-")}`} onClick={() => void openSkill(selected, item)}>{item}</button>
              ))}
            </div>
            <Field label={file}>
              <textarea data-testid="skill-file-content" rows={14} value={content} onChange={e => setContent(e.target.value)} />
            </Field>
            <Button data-testid="skill-file-save" disabled={busy} onClick={() => void saveFile()}>{t("common.save")}</Button>
          </AdminPanel>
        )}
      </div>
    </div>
  );
}

// ---------- MCP ----------

function defaultMcpDraft(): MCPServer {
  return {
    name: "", transport: "stdio", command: "", args: [], env: {}, url: "", headers: {}, enabled: true,
    roles: [], timeout_seconds: 30, deferred: false, last_health: "unknown", last_error: "",
    last_discovered_at: 0, created_at: 0, updated_at: 0, tools: [],
  };
}

export function AgentMcpView() {
  const [servers, setServers] = useState<MCPServer[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [message, setMessage] = useState("");
  const [draft, setDraft] = useState<MCPServer | null>(null);
  const [editing, setEditing] = useState("");
  const [argsText, setArgsText] = useState("");
  const [envText, setEnvText] = useState("{}");
  const [headersText, setHeadersText] = useState("{}");
  const [busy, setBusy] = useState(false);
  const [pendingDelete, setPendingDelete] = useState("");

  const load = async () => {
    setError(null);
    try {
      setServers(await agentAdminApi.listMCPServers());
      setLoading(false);
    } catch (cause) {
      setError(cause);
      setLoading(false);
    }
  };
  useEffect(() => { void load(); }, []);

  const startCreate = () => {
    const next = defaultMcpDraft();
    setEditing("");
    setDraft(next);
    setArgsText("");
    setEnvText("{}");
    setHeadersText("{}");
    setMessage("");
  };
  const startEdit = (server: MCPServer) => {
    setEditing(server.name);
    setDraft({ ...server });
    setArgsText((server.args ?? []).join("\n"));
    setEnvText(JSON.stringify(server.env ?? {}, null, 2));
    setHeadersText(JSON.stringify(server.headers ?? {}, null, 2));
    setMessage("");
  };

  const buildPayload = (): Partial<MCPServer> | null => {
    if (!draft) return null;
    let env: unknown;
    let headers: unknown;
    try {
      env = JSON.parse(envText || "{}");
      headers = JSON.parse(headersText || "{}");
    } catch {
      setError(t("admin.badJson"));
      return null;
    }
    return {
      ...draft, name: draft.name.trim(),
      args: argsText.split("\n").map(line => line.trim()).filter(Boolean),
      env: env as Record<string, string>, headers: headers as Record<string, string>,
    };
  };

  const save = async () => {
    const payload = buildPayload();
    if (!payload) return;
    setBusy(true);
    setError(null);
    setMessage("");
    try {
      if (editing) {
        await agentAdminApi.updateMCPServer(editing, payload);
      } else {
        await agentAdminApi.createMCPServer(payload);
        setEditing(String(payload.name ?? ""));
      }
      setMessage(t("admin.saved"));
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const test = async (name: string) => {
    setBusy(true);
    setError(null);
    try {
      const result = await agentAdminApi.testMCPServer(name);
      setMessage(result.ok ? t("admin.mcp.testOk", { count: result.tools }) : t("admin.mcp.testFailed", { error: result.error ?? "" }));
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const discover = async (name: string) => {
    setBusy(true);
    setError(null);
    try {
      const result = await agentAdminApi.discoverMCPServer(name);
      setMessage(result.ok ? t("admin.mcp.discoverOk", { count: result.tools }) : t("admin.mcp.testFailed", { error: result.error ?? "" }));
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const toggle = async (server: MCPServer, enabled: boolean) => {
    setBusy(true);
    try {
      await agentAdminApi.setMCPServerEnabled(server.name, enabled);
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const remove = async (name: string) => {
    setBusy(true);
    try {
      await agentAdminApi.deleteMCPServer(name);
      setPendingDelete("");
      if (editing === name) setDraft(null);
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="page" data-testid="page-agent-mcp">
      <PageHeader title={t("nav.mcp")} description={t("admin.mcp.description")} action={<Button data-testid="mcp-server-new" onClick={startCreate}>{t("common.new")}</Button>} />
      <Notice testId="mcp-legacy-note">{t("admin.mcp.legacyNote")}</Notice>
      {error !== null && <ErrorNotice error={error} dismiss={() => setError(null)} />}
      {message && <Notice tone="success" testId="mcp-message">{message}</Notice>}
      <div className="admin-split">
        <AdminPanel title={t("admin.mcp.servers")} testId="mcp-server-list">
          {loading && <p role="status">{t("common.loading")}</p>}
          {!loading && servers.length === 0 && <p className="muted-copy">{t("admin.mcp.empty")}</p>}
          {servers.map(server => (
            <div key={server.name} className={editing === server.name ? "admin-row selected" : "admin-row"} data-testid={`mcp-server-row-${server.name}`}>
              <div>
                <strong>{server.name}</strong> <span className="agent-pill">{server.transport}</span>
                <span className={`agent-pill ${server.last_health === "healthy" ? "ok" : server.last_health === "unhealthy" ? "bad" : "idle"}`} data-state={server.last_health} data-testid={`mcp-health-${server.name}`}>{enumLabel(server.last_health)}</span>
                {server.gated_by_skill && <span className="agent-pill warn">{t("admin.mcp.gated")}</span>}
                {server.deferred && <span className="agent-pill">{t("admin.deferred")}</span>}
                <div className="muted-copy">{server.last_error || `${server.url || server.command} · ${t("admin.mcp.toolCount", { count: server.tools.length })}`}</div>
              </div>
              <div className="admin-row-actions">
                <label className="toggle-label"><input data-testid={`mcp-enabled-${server.name}`} type="checkbox" checked={server.enabled} disabled={busy} onChange={e => void toggle(server, e.target.checked)} />{t("admin.enabled")}</label>
                <Button size="sm" variant="outline" data-testid={`mcp-edit-${server.name}`} onClick={() => startEdit(server)}>{t("admin.edit")}</Button>
                <Button size="sm" variant="outline" data-testid={`mcp-test-${server.name}`} disabled={busy} onClick={() => void test(server.name)}>{t("admin.test")}</Button>
                <Button size="sm" variant="outline" data-testid={`mcp-discover-${server.name}`} disabled={busy} onClick={() => void discover(server.name)}>{t("admin.mcp.discover")}</Button>
                {pendingDelete === server.name ? (
                  <>
                    <Button size="sm" variant="destructive" disabled={busy} data-testid={`mcp-delete-confirm-${server.name}`} onClick={() => void remove(server.name)}>{t("admin.confirmDelete")}</Button>
                    <Button size="sm" variant="ghost" onClick={() => setPendingDelete("")}>{t("common.cancel")}</Button>
                  </>
                ) : (
                  <Button size="sm" variant="destructive" data-testid={`mcp-delete-${server.name}`} onClick={() => setPendingDelete(server.name)}>{t("admin.delete")}</Button>
                )}
              </div>
              {server.tools.length > 0 && (
                <ul className="admin-tool-list">
                  {server.tools.map(tool => <li key={tool.name}><code>{tool.name}</code> — {tool.description}</li>)}
                </ul>
              )}
            </div>
          ))}
        </AdminPanel>

        {draft && (
          <AdminPanel title={editing ? t("admin.mcp.editTitle") : t("admin.mcp.createTitle")} testId="mcp-editor">
            <div className="admin-form-grid">
              <Field label={t("admin.mcp.name")}><input data-testid="mcp-name" disabled={Boolean(editing)} value={draft.name} onChange={e => setDraft({ ...draft, name: e.target.value })} /></Field>
              <Field label={t("admin.mcp.transport")}>
                <select data-testid="mcp-transport" value={draft.transport} onChange={e => setDraft({ ...draft, transport: e.target.value })}>
                  {["stdio", "http", "sse"].map(item => <option key={item} value={item}>{item}</option>)}
                </select>
              </Field>
              <Field label={t("admin.mcp.timeout")}><input data-testid="mcp-timeout" type="number" min={1} max={600} value={draft.timeout_seconds} onChange={e => setDraft({ ...draft, timeout_seconds: Number(e.target.value) })} /></Field>
            </div>
            {draft.transport === "stdio" ? (
              <>
                <Field label={t("admin.mcp.command")}><input data-testid="mcp-command" value={draft.command} onChange={e => setDraft({ ...draft, command: e.target.value })} /></Field>
                <Field label={t("admin.mcp.args")} hint={t("admin.mcp.argsHint")}>
                  <textarea data-testid="mcp-args" rows={3} value={argsText} onChange={e => setArgsText(e.target.value)} />
                </Field>
                <Field label={t("admin.mcp.env")} hint={t("admin.mcp.secretHint")}>
                  <textarea data-testid="mcp-env" rows={3} value={envText} onChange={e => setEnvText(e.target.value)} />
                </Field>
              </>
            ) : (
              <>
                <Field label={t("admin.mcp.url")}><input data-testid="mcp-url" value={draft.url} onChange={e => setDraft({ ...draft, url: e.target.value })} /></Field>
                <Field label={t("admin.mcp.headers")} hint={t("admin.mcp.secretHint")}>
                  <textarea data-testid="mcp-headers" rows={3} value={headersText} onChange={e => setHeadersText(e.target.value)} />
                </Field>
              </>
            )}
            <span className="agent-mono-label">{t("admin.roles")}</span>
            <RolePicker roles={draft.roles} onChange={roles => setDraft({ ...draft, roles })} testPrefix="mcp" />
            <div className="admin-checks">
              <label className="toggle-label"><input data-testid="mcp-enabled-field" type="checkbox" checked={draft.enabled} onChange={e => setDraft({ ...draft, enabled: e.target.checked })} />{t("admin.enabled")}</label>
              <label className="toggle-label"><input data-testid="mcp-deferred-field" type="checkbox" checked={draft.deferred} onChange={e => setDraft({ ...draft, deferred: e.target.checked })} />{t("admin.deferred")}</label>
            </div>
            <div className="admin-row-actions">
              <Button data-testid="mcp-save" disabled={busy} onClick={() => void save()}>{t("common.save")}</Button>
              <Button variant="ghost" onClick={() => setDraft(null)}>{t("common.close")}</Button>
            </div>
          </AdminPanel>
        )}
      </div>
    </div>
  );
}

// ---------- Agent settings (settings + rules + secrets) ----------

export function AgentSettingsView({ embedded = false }: { embedded?: boolean } = {}) {
  const [snapshot, setSnapshot] = useState<SettingsSnapshot | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const [networkHosts, setNetworkHosts] = useState("");
  const [trafficHeaders, setTrafficHeaders] = useState("");
  const [searchHeaders, setSearchHeaders] = useState("{}");
  const [rules, setRules] = useState<PolicyRule[]>([]);
  const [ruleDraft, setRuleDraft] = useState<Partial<PolicyRule>>({ name: "", tool_pattern: "*", input_regex: "", priority: 100, action: "ask", enabled: true, timeout_seconds: 0 });
  const [editingRule, setEditingRule] = useState("");
  const [pendingRuleDelete, setPendingRuleDelete] = useState("");
  const [secrets, setSecrets] = useState<SecretRecord[]>([]);
  const [secretsAvailable, setSecretsAvailable] = useState(true);
  const [secretName, setSecretName] = useState("");
  const [secretValue, setSecretValue] = useState("");
  const [secretHint, setSecretHint] = useState("");
  const [pendingSecretDelete, setPendingSecretDelete] = useState("");

  const load = async () => {
    setError(null);
    try {
      const data = await agentAdminApi.getSettings();
      setSnapshot(data);
      setNetworkHosts((data.settings.network.allowed_hosts ?? []).join("\n"));
      setTrafficHeaders((data.settings.traffic.redact_headers ?? []).join(","));
      setSearchHeaders(JSON.stringify(data.settings.web_search.headers ?? {}, null, 2));
      setRules(await agentAdminApi.listPolicyRules());
      const secretResult = await agentAdminApi.listSecrets();
      setSecretsAvailable(secretResult.available);
      setSecrets(secretResult.secrets ?? []);
    } catch (cause) {
      setError(cause);
    }
  };
  useEffect(() => { void load(); }, []);

  const update = (mutator: (draft: SettingsSnapshot) => void) => {
    if (!snapshot) return;
    const next = { settings: JSON.parse(JSON.stringify(snapshot.settings)), capabilities: snapshot.capabilities } as SettingsSnapshot;
    mutator(next);
    setSnapshot(next);
  };
  const saveSection = async (key: keyof SettingsSnapshot["settings"], value: unknown) => {
    setBusy(true);
    setError(null);
    setMessage("");
    try {
      await agentAdminApi.putSetting(key, value);
      setMessage(t("admin.saved"));
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const saveNetwork = () => {
    if (!snapshot) return;
    void saveSection("network", {
      allow_private: snapshot.settings.network.allow_private,
      allowed_hosts: networkHosts.split("\n").map(item => item.trim()).filter(Boolean),
    });
  };
  const saveTraffic = () => {
    if (!snapshot) return;
    const traffic = snapshot.settings.traffic;
    void saveSection("traffic", {
      ...traffic,
      max_body_bytes: Number(traffic.max_body_bytes), max_entries: Number(traffic.max_entries),
      quota_bytes: Number(traffic.quota_bytes), retain_seconds: Number(traffic.retain_seconds),
      redact_headers: trafficHeaders.split(",").map(item => item.trim()).filter(Boolean),
    });
  };
  const saveSearch = () => {
    if (!snapshot) return;
    let headers: unknown;
    try {
      headers = JSON.parse(searchHeaders || "{}");
    } catch {
      setError(t("admin.badJson"));
      return;
    }
    void saveSection("web_search", { ...snapshot.settings.web_search, headers: headers as Record<string, string> });
  };
  const setTraffic = (patch: Partial<SettingsSnapshot["settings"]["traffic"]>) => update(draft => { draft.settings.traffic = { ...draft.settings.traffic, ...patch }; });
  const setSearch = (patch: Partial<SettingsSnapshot["settings"]["web_search"]>) => update(draft => { draft.settings.web_search = { ...draft.settings.web_search, ...patch }; });
  const setBrowser = (patch: Partial<SettingsSnapshot["settings"]["browser"]>) => update(draft => { draft.settings.browser = { ...draft.settings.browser, ...patch }; });
  const setJudge = (patch: Partial<SettingsSnapshot["settings"]["judge"]>) => update(draft => { draft.settings.judge = { ...draft.settings.judge, ...patch }; });
  const setPty = (patch: Partial<SettingsSnapshot["settings"]["pty"]>) => update(draft => { draft.settings.pty = { ...draft.settings.pty, ...patch }; });
  const setApproval = (patch: Partial<SettingsSnapshot["settings"]["approval"]>) => update(draft => { draft.settings.approval = { ...draft.settings.approval, ...patch }; });

  const saveRule = async () => {
    setBusy(true);
    setError(null);
    try {
      if (editingRule) {
        await agentAdminApi.updatePolicyRule(editingRule, ruleDraft);
      } else {
        await agentAdminApi.createPolicyRule(ruleDraft);
      }
      setEditingRule("");
      setRuleDraft({ name: "", tool_pattern: "*", input_regex: "", priority: 100, action: "ask", enabled: true, timeout_seconds: 0 });
      setRules(await agentAdminApi.listPolicyRules());
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const deleteRule = async (id: string) => {
    setBusy(true);
    try {
      await agentAdminApi.deletePolicyRule(id);
      setPendingRuleDelete("");
      setRules(await agentAdminApi.listPolicyRules());
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const addSecret = async () => {
    setBusy(true);
    setError(null);
    try {
      await agentAdminApi.setSecret(secretName.trim(), secretValue, secretHint.trim());
      setSecretName("");
      setSecretValue("");
      setSecretHint("");
      setMessage(t("admin.saved"));
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const deleteSecret = async (name: string) => {
    setBusy(true);
    try {
      await agentAdminApi.deleteSecret(name);
      setPendingSecretDelete("");
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };

  if (!snapshot) {
    return (
      <div className={embedded ? "agent-admin-embedded" : "page"} data-testid={embedded ? "agent-settings-section" : "page-agent-settings"}>
        {!embedded && <PageHeader title={t("nav.agentSettings")} description={t("admin.settings.description")} />}
        {error !== null ? <ErrorNotice error={error} retry={() => void load()} /> : <p role="status">{t("common.loading")}</p>}
      </div>
    );
  }
  const s = snapshot.settings;
  const caps = snapshot.capabilities;
  const proxy = (caps.proxy ?? {}) as Record<string, unknown>;
  const trafficStats = (caps.traffic_stats ?? {}) as Record<string, unknown>;

  return (
    <div className={embedded ? "agent-admin-embedded" : "page"} data-testid={embedded ? "agent-settings-section" : "page-agent-settings"}>
      {!embedded && <PageHeader title={t("nav.agentSettings")} description={t("admin.settings.description")} />}
      {error !== null && <ErrorNotice error={error} dismiss={() => setError(null)} />}
      {message && <Notice tone="success" testId="admin-message">{message}</Notice>}

      <AdminPanel title={t("admin.settings.network")} testId="settings-network">
        <p className="muted-copy">{t("admin.settings.networkHint")}</p>
        <label className="toggle-label"><input data-testid="settings-network-allow-private" type="checkbox" checked={s.network.allow_private} onChange={e => update(draft => { draft.settings.network.allow_private = e.target.checked; })} />{t("admin.settings.allowPrivate")}</label>
        <Field label={t("admin.settings.allowedHosts")} hint={t("admin.settings.allowedHostsHint")}>
          <textarea data-testid="settings-network-hosts" rows={2} value={networkHosts} onChange={e => setNetworkHosts(e.target.value)} />
        </Field>
        <Button data-testid="settings-network-save" disabled={busy} onClick={saveNetwork}>{t("common.save")}</Button>
      </AdminPanel>

      <AdminPanel title={t("admin.settings.traffic")} testId="settings-traffic">
        <label className="toggle-label"><input data-testid="settings-traffic-enabled" type="checkbox" checked={s.traffic.enabled} onChange={e => setTraffic({ enabled: e.target.checked })} />{t("admin.settings.trafficEnabled")}</label>
        <div className="admin-form-grid">
          <Field label={t("admin.settings.listen")}><input data-testid="settings-traffic-listen" value={s.traffic.listen} onChange={e => setTraffic({ listen: e.target.value })} /></Field>
          <Field label={t("admin.settings.maxBody")}><input type="number" value={s.traffic.max_body_bytes} onChange={e => setTraffic({ max_body_bytes: Number(e.target.value) })} /></Field>
          <Field label={t("admin.settings.maxEntries")}><input type="number" value={s.traffic.max_entries} onChange={e => setTraffic({ max_entries: Number(e.target.value) })} /></Field>
          <Field label={t("admin.settings.quota")}><input type="number" value={s.traffic.quota_bytes} onChange={e => setTraffic({ quota_bytes: Number(e.target.value) })} /></Field>
          <Field label={t("admin.settings.retain")}><input type="number" value={s.traffic.retain_seconds} onChange={e => setTraffic({ retain_seconds: Number(e.target.value) })} /></Field>
          <Field label={t("admin.settings.redactHeaders")}><input data-testid="settings-traffic-redact-headers" value={trafficHeaders} onChange={e => setTrafficHeaders(e.target.value)} /></Field>
        </div>
        <label className="toggle-label"><input data-testid="settings-traffic-redact" type="checkbox" checked={s.traffic.redact} onChange={e => setTraffic({ redact: e.target.checked })} />{t("admin.settings.redact")}</label>
        <div className="admin-row-actions">
          <Button data-testid="settings-traffic-save" disabled={busy} onClick={saveTraffic}>{t("common.save")}</Button>
          <Button variant="outline" data-testid="settings-traffic-cleanup" disabled={busy} onClick={() => void agentAdminApi.cleanupTraffic().then(load).catch(setError)}>{t("admin.settings.cleanup")}</Button>
          <Button variant="destructive" data-testid="settings-traffic-purge" disabled={busy} onClick={() => void agentAdminApi.purgeTraffic().then(load).catch(setError)}>{t("admin.settings.purge")}</Button>
        </div>
        <p className="muted-copy" data-testid="settings-traffic-status">
          {t("admin.settings.proxyStatus", { running: String(proxy.running ?? false), listen: String(proxy.listen ?? ""), ca: String(proxy.ca_cert ?? ""), entries: Number(trafficStats.entries ?? 0) })}
        </p>
        {String(proxy.last_error ?? "") && <p className="muted-copy">{String(proxy.last_error)}</p>}
      </AdminPanel>

      <AdminPanel title={t("admin.settings.webSearch")} testId="settings-websearch">
        <div className="admin-form-grid">
          <Field label={t("admin.settings.backend")}>
            <select data-testid="settings-search-backend" value={s.web_search.backend} onChange={e => setSearch({ backend: e.target.value })}>
              {["off", "http"].map(item => <option key={item} value={item}>{item}</option>)}
            </select>
          </Field>
          <Field label={t("admin.settings.endpoint")}><input data-testid="settings-search-endpoint" value={s.web_search.endpoint} onChange={e => setSearch({ endpoint: e.target.value })} /></Field>
          <Field label={t("admin.settings.method")}>
            <select value={s.web_search.method} onChange={e => setSearch({ method: e.target.value })}>
              {["GET", "POST"].map(item => <option key={item} value={item}>{item}</option>)}
            </select>
          </Field>
          <Field label={t("admin.settings.apiKeySecret")} hint="secret:name"><input data-testid="settings-search-secret" value={s.web_search.api_key_secret} onChange={e => setSearch({ api_key_secret: e.target.value })} /></Field>
          <Field label={t("admin.settings.maxResults")}><input type="number" value={s.web_search.max_results} onChange={e => setSearch({ max_results: Number(e.target.value) })} /></Field>
          <Field label={t("admin.settings.timeout")}><input type="number" value={s.web_search.timeout_seconds} onChange={e => setSearch({ timeout_seconds: Number(e.target.value) })} /></Field>
          <Field label={t("admin.settings.resultPath")}><input data-testid="settings-search-result-path" value={s.web_search.result_path} onChange={e => setSearch({ result_path: e.target.value })} /></Field>
        </div>
        <Field label={t("admin.settings.headers")}>
          <textarea data-testid="settings-search-headers" rows={2} value={searchHeaders} onChange={e => setSearchHeaders(e.target.value)} />
        </Field>
        <Button data-testid="settings-search-save" disabled={busy} onClick={saveSearch}>{t("common.save")}</Button>
      </AdminPanel>

      <AdminPanel title={t("admin.settings.browser")} testId="settings-browser">
        <div className="admin-checks">
          <label className="toggle-label"><input data-testid="settings-browser-enabled" type="checkbox" checked={s.browser.enabled} onChange={e => setBrowser({ enabled: e.target.checked })} />{t("admin.enabled")}</label>
          <label className="toggle-label"><input type="checkbox" checked={s.browser.headless} onChange={e => setBrowser({ headless: e.target.checked })} />{t("admin.settings.headless")}</label>
          <label className="toggle-label"><input type="checkbox" checked={s.browser.ignore_https_errors} onChange={e => setBrowser({ ignore_https_errors: e.target.checked })} />{t("admin.settings.ignoreHttps")}</label>
        </div>
        <div className="admin-form-grid">
          <Field label={t("admin.settings.nodePath")}><input value={s.browser.node_path} onChange={e => setBrowser({ node_path: e.target.value })} /></Field>
          <Field label={t("admin.settings.scriptPath")}><input value={s.browser.script_path} onChange={e => setBrowser({ script_path: e.target.value })} /></Field>
          <Field label={t("admin.settings.executablePath")}><input value={s.browser.executable_path} onChange={e => setBrowser({ executable_path: e.target.value })} /></Field>
          <Field label={t("admin.settings.timeout")}><input type="number" value={s.browser.timeout_seconds} onChange={e => setBrowser({ timeout_seconds: Number(e.target.value) })} /></Field>
        </div>
        <Button data-testid="settings-browser-save" disabled={busy} onClick={() => void saveSection("browser", s.browser)}>{t("common.save")}</Button>
      </AdminPanel>

      <AdminPanel title={t("admin.settings.judge")} testId="settings-judge">
        <p className="muted-copy">{t("admin.settings.judgeHint")}</p>
        <div className="admin-checks">
          <label className="toggle-label"><input data-testid="settings-judge-enabled" type="checkbox" checked={s.judge.enabled} onChange={e => setJudge({ enabled: e.target.checked })} />{t("admin.enabled")}</label>
        </div>
        <div className="admin-form-grid">
          <Field label={t("admin.settings.modelProfile")}><input value={s.judge.model_profile_id} onChange={e => setJudge({ model_profile_id: e.target.value })} /></Field>
          <Field label={t("admin.settings.timeout")}><input type="number" value={s.judge.timeout_seconds} onChange={e => setJudge({ timeout_seconds: Number(e.target.value) })} /></Field>
          <Field label={t("admin.settings.failAction")}>
            <select value={s.judge.fail_action} onChange={e => setJudge({ fail_action: e.target.value })}>
              {["ask", "allow", "deny"].map(item => <option key={item} value={item}>{item}</option>)}
            </select>
          </Field>
        </div>
        <Button data-testid="settings-judge-save" disabled={busy} onClick={() => void saveSection("judge", s.judge)}>{t("common.save")}</Button>
      </AdminPanel>

      <AdminPanel title={t("admin.settings.pty")} testId="settings-pty">
        <div className="admin-form-grid">
          <Field label={t("admin.settings.ptyIdle")}><input type="number" value={s.pty.idle_timeout_seconds} onChange={e => setPty({ idle_timeout_seconds: Number(e.target.value) })} /></Field>
          <Field label={t("admin.settings.ptyWall")}><input type="number" value={s.pty.wall_seconds} onChange={e => setPty({ wall_seconds: Number(e.target.value) })} /></Field>
          <Field label={t("admin.settings.ptySessions")}><input type="number" value={s.pty.max_sessions} onChange={e => setPty({ max_sessions: Number(e.target.value) })} /></Field>
          <Field label={t("admin.settings.defaultShell")}><input value={s.pty.default_shell} onChange={e => setPty({ default_shell: e.target.value })} /></Field>
        </div>
        <Button data-testid="settings-pty-save" disabled={busy} onClick={() => void saveSection("pty", s.pty)}>{t("common.save")}</Button>
      </AdminPanel>

      <AdminPanel title={t("admin.settings.approval")} testId="settings-approval">
        <Field label={t("admin.settings.approvalTimeout")}>
          <input data-testid="settings-approval-timeout" type="number" min={1} max={86400} value={s.approval.timeout_seconds} onChange={e => setApproval({ timeout_seconds: Number(e.target.value) })} />
        </Field>
        <Button data-testid="settings-approval-save" disabled={busy} onClick={() => void saveSection("approval", s.approval)}>{t("common.save")}</Button>
        <p className="muted-copy">{t("admin.settings.approvalHint")}</p>
      </AdminPanel>

      <AdminPanel title={t("admin.rules.title")} testId="settings-rules">
        <p className="muted-copy">{t("admin.rules.hint")}</p>
        <div className="data-table-wrap">
          <table className="data-table">
          <thead><tr><th>{t("admin.rules.name")}</th><th>{t("admin.rules.tool")}</th><th>{t("admin.rules.regex")}</th><th>{t("admin.rules.priority")}</th><th>{t("admin.rules.action")}</th><th>{t("admin.enabled")}</th><th /></tr></thead>
          <tbody>
            {rules.map(rule => (
              <tr key={rule.id} data-testid={`policy-rule-${rule.id}`}>
                <td><strong>{rule.name}</strong></td><td><code>{rule.tool_pattern}</code></td><td><code>{rule.input_regex}</code></td><td>{rule.priority}</td><td>{rule.action}</td><td>{rule.enabled ? t("common.yes") : t("common.no")}</td>
                <td className="admin-row-actions">
                  <Button size="sm" variant="outline" data-testid={`policy-rule-edit-${rule.id}`} onClick={() => { setEditingRule(rule.id); setRuleDraft({ ...rule }); }}>{t("admin.edit")}</Button>
                  {pendingRuleDelete === rule.id ? (
                    <>
                      <Button size="sm" variant="destructive" disabled={busy} data-testid={`policy-rule-delete-confirm-${rule.id}`} onClick={() => void deleteRule(rule.id)}>{t("admin.confirmDelete")}</Button>
                      <Button size="sm" variant="ghost" onClick={() => setPendingRuleDelete("")}>{t("common.cancel")}</Button>
                    </>
                  ) : (
                    <Button size="sm" variant="destructive" data-testid={`policy-rule-delete-${rule.id}`} onClick={() => setPendingRuleDelete(rule.id)}>{t("admin.delete")}</Button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        </div>
        <div className="admin-form-grid">
          <Field label={t("admin.rules.name")}><input data-testid="policy-rule-name" value={ruleDraft.name ?? ""} onChange={e => setRuleDraft({ ...ruleDraft, name: e.target.value })} /></Field>
          <Field label={t("admin.rules.tool")} hint="Shell, mcp__*, custom__*"><input data-testid="policy-rule-tool" value={ruleDraft.tool_pattern ?? ""} onChange={e => setRuleDraft({ ...ruleDraft, tool_pattern: e.target.value })} /></Field>
          <Field label={t("admin.rules.regex")}><input data-testid="policy-rule-regex" value={ruleDraft.input_regex ?? ""} onChange={e => setRuleDraft({ ...ruleDraft, input_regex: e.target.value })} /></Field>
          <Field label={t("admin.rules.priority")}><input type="number" value={ruleDraft.priority ?? 100} onChange={e => setRuleDraft({ ...ruleDraft, priority: Number(e.target.value) })} /></Field>
          <Field label={t("admin.rules.action")}>
            <select data-testid="policy-rule-action" value={ruleDraft.action ?? "ask"} onChange={e => setRuleDraft({ ...ruleDraft, action: e.target.value })}>
              {["allow", "ask", "deny"].map(item => <option key={item} value={item}>{item}</option>)}
            </select>
          </Field>
          <Field label={t("admin.rules.timeout")}><input type="number" value={ruleDraft.timeout_seconds ?? 0} onChange={e => setRuleDraft({ ...ruleDraft, timeout_seconds: Number(e.target.value) })} /></Field>
        </div>
        <label className="toggle-label"><input type="checkbox" checked={ruleDraft.enabled !== false} onChange={e => setRuleDraft({ ...ruleDraft, enabled: e.target.checked })} />{t("admin.enabled")}</label>
        <div className="admin-row-actions">
          <Button data-testid="policy-rule-save" disabled={busy} onClick={() => void saveRule()}>{editingRule ? t("common.save") : t("common.new")}</Button>
          {editingRule && <Button variant="ghost" onClick={() => { setEditingRule(""); setRuleDraft({ name: "", tool_pattern: "*", input_regex: "", priority: 100, action: "ask", enabled: true, timeout_seconds: 0 }); }}>{t("common.cancel")}</Button>}
        </div>
      </AdminPanel>

      <AdminPanel title={t("admin.secrets.title")} testId="settings-secrets">
        {!secretsAvailable && <Notice tone="error">{t("admin.secrets.unavailable")}</Notice>}
        <p className="muted-copy">{t("admin.secrets.hint")}</p>
        <div className="data-table-wrap">
          <table className="data-table">
          <thead><tr><th>{t("admin.secrets.name")}</th><th>{t("admin.secrets.hintLabel")}</th><th>{t("admin.secrets.version")}</th><th /></tr></thead>
          <tbody>
            {secrets.map(secret => (
              <tr key={secret.name} data-testid={`secret-row-${secret.name}`}>
                <td><code>{secret.name}</code></td><td>{secret.hint}</td><td>{secret.current_version}</td>
                <td className="admin-row-actions">
                  {pendingSecretDelete === secret.name ? (
                    <>
                      <Button size="sm" variant="destructive" disabled={busy} data-testid={`secret-delete-confirm-${secret.name}`} onClick={() => void deleteSecret(secret.name)}>{t("admin.confirmDelete")}</Button>
                      <Button size="sm" variant="ghost" onClick={() => setPendingSecretDelete("")}>{t("common.cancel")}</Button>
                    </>
                  ) : (
                    <Button size="sm" variant="destructive" data-testid={`secret-delete-${secret.name}`} onClick={() => setPendingSecretDelete(secret.name)}>{t("admin.delete")}</Button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        </div>
        <div className="admin-form-grid">
          <Field label={t("admin.secrets.name")}><input data-testid="secret-name" value={secretName} onChange={e => setSecretName(e.target.value)} /></Field>
          <Field label={t("admin.secrets.hintLabel")}><input value={secretHint} onChange={e => setSecretHint(e.target.value)} /></Field>
          <Field label={t("admin.secrets.value")} hint={t("admin.secrets.writeOnly")}><input data-testid="secret-value" type="password" autoComplete="off" value={secretValue} onChange={e => setSecretValue(e.target.value)} /></Field>
        </div>
        <Button data-testid="secret-save" disabled={busy || !secretsAvailable || !secretName.trim() || !secretValue} onClick={() => void addSecret()}>{t("common.save")}</Button>
      </AdminPanel>
    </div>
  );
}

// ---------- Audit / usage / traffic (read-only) ----------

export function AgentAuditView() {
  const [entries, setEntries] = useState<AuditEntry[]>([]);
  const [verify, setVerify] = useState<{ valid: boolean; broken_seq: number } | null>(null);
  const [usage, setUsage] = useState<UsageSummary | null>(null);
  const [traffic, setTraffic] = useState<TrafficEntry[]>([]);
  const [trafficStats, setTrafficStats] = useState({ entries: 0, blob_count: 0, blob_bytes: 0 });
  const [filterHost, setFilterHost] = useState("");
  const [filterQuery, setFilterQuery] = useState("");
  const [filterSession, setFilterSession] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);

  const load = async () => {
    setError(null);
    try {
      setEntries(await agentAdminApi.listAudit({ limit: 300 }));
      setUsage(await agentAdminApi.getUsage());
      const result = await agentAdminApi.listTraffic({ host: filterHost, query: filterQuery, session_id: filterSession || undefined, scope: filterSession ? "session" : "global", limit: 50 });
      setTraffic(result.entries);
      setTrafficStats(result.stats);
    } catch (cause) {
      setError(cause);
    }
  };
  useEffect(() => { void load(); }, []);

  const runVerify = async () => {
    try {
      setVerify(await agentAdminApi.verifyAudit());
    } catch (cause) {
      setError(cause);
    }
  };
  const searchTraffic = async () => {
    setBusy(true);
    setError(null);
    try {
      const result = await agentAdminApi.listTraffic({ host: filterHost, query: filterQuery, session_id: filterSession || undefined, scope: filterSession ? "session" : "global", limit: 50 });
      setTraffic(result.entries);
      setTrafficStats(result.stats);
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };
  const cleanupTraffic = async () => {
    setBusy(true);
    try {
      await agentAdminApi.cleanupTraffic();
      await load();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };

  const approvalRows = useMemo(() => Object.entries(usage?.approvals_by_status ?? {}), [usage]);

  return (
    <div className="page" data-testid="page-audit">
      <PageHeader title={t("nav.audit")} description={t("admin.audit.description")} action={<Button variant="outline" data-testid="audit-refresh" onClick={() => void load()}>{t("admin.refresh")}</Button>} />
      {error !== null && <ErrorNotice error={error} dismiss={() => setError(null)} />}

      <AdminPanel title={t("admin.audit.chain")} testId="audit-chain">
        <div className="admin-row-actions">
          <Button data-testid="audit-verify" onClick={() => void runVerify()}>{t("admin.audit.verify")}</Button>
          {verify && (
            <span className={`agent-pill ${verify.valid ? "ok" : "bad"}`} data-testid="audit-verify-result">
              {verify.valid ? t("admin.audit.valid") : t("admin.audit.broken", { seq: verify.broken_seq })}
            </span>
          )}
        </div>
        <div className="data-table-wrap">
          <table className="data-table">
          <thead><tr><th>#</th><th>{t("admin.audit.actor")}</th><th>{t("admin.audit.action")}</th><th>{t("admin.audit.subject")}</th><th>{t("admin.audit.session")}</th><th>{t("admin.audit.hash")}</th></tr></thead>
          <tbody>
            {entries.slice().reverse().map(entry => (
              <tr key={entry.seq} data-testid={`audit-row-${entry.seq}`}>
                <td>{entry.seq}</td><td>{entry.actor}</td><td><code>{entry.action}</code></td><td>{entry.subject}</td>
                <td>{entry.session_id || "-"}</td><td><code>{entry.hash.slice(0, 12)}…</code></td>
              </tr>
            ))}
          </tbody>
        </table>
        </div>
      </AdminPanel>

      <AdminPanel title={t("admin.usage.title")} testId="usage-summary">
        {usage && (
          <>
            <p data-testid="usage-totals">
              {t("admin.usage.totals", { turns: usage.totals.turns, tools: usage.totals.tool_runs, approvals: usage.totals.approvals, tokens: usage.totals.input_tokens + usage.totals.output_tokens })}
            </p>
            <div className="data-table-wrap">
              <table className="data-table">
              <thead><tr><th scope="col">{t("admin.usage.tool")}</th><th scope="col">{t("admin.usage.count")}</th><th scope="col">{t("admin.usage.col.completed")}</th><th scope="col">{t("admin.usage.col.failed")}</th><th scope="col">{t("admin.usage.col.denied")}</th></tr></thead>
              <tbody>
                {usage.tools.map(item => (
                  <tr key={item.name}><td><code>{item.name}</code></td><td>{item.count}</td><td>{item.completed}</td><td>{item.failed}</td><td>{item.denied}</td></tr>
                ))}
              </tbody>
            </table>
            </div>
            <p className="muted-copy">{t("admin.usage.approvals")}: {approvalRows.map(([status, count]) => `${status}=${count}`).join(", ") || "-"}</p>
            <p className="muted-copy">{t("admin.usage.traffic", { entries: usage.traffic.entries, blobs: usage.traffic.blob_count, bytes: usage.traffic.blob_bytes })}</p>
          </>
        )}
      </AdminPanel>

      <AdminPanel title={t("admin.traffic.title")} testId="traffic-list">
        <div className="admin-form-grid">
          <Field label={t("admin.traffic.host")}><input data-testid="traffic-filter-host" value={filterHost} onChange={e => setFilterHost(e.target.value)} /></Field>
          <Field label={t("admin.traffic.query")}><input data-testid="traffic-filter-query" value={filterQuery} onChange={e => setFilterQuery(e.target.value)} /></Field>
          <Field label={t("admin.traffic.session")}><input data-testid="traffic-filter-session" value={filterSession} onChange={e => setFilterSession(e.target.value)} /></Field>
        </div>
        <div className="admin-row-actions">
          <Button data-testid="traffic-search" disabled={busy} onClick={() => void searchTraffic()}>{t("admin.traffic.search")}</Button>
          <Button variant="outline" data-testid="traffic-cleanup" disabled={busy} onClick={() => void cleanupTraffic()}>{t("admin.settings.cleanup")}</Button>
          <span className="muted-copy" data-testid="traffic-stats">{t("admin.traffic.stats", { entries: trafficStats.entries, blobs: trafficStats.blob_count, bytes: trafficStats.blob_bytes })}</span>
        </div>
        <div className="data-table-wrap">
          <table className="data-table">
          <thead><tr><th>#</th><th>{t("admin.traffic.method")}</th><th>{t("admin.traffic.url")}</th><th>{t("admin.traffic.status")}</th><th>{t("admin.traffic.size")}</th><th>{t("admin.traffic.session")}</th></tr></thead>
          <tbody>
            {traffic.map(entry => (
              <tr key={entry.id} data-testid={`traffic-row-${entry.id}`}>
                <td>{entry.id}</td><td>{entry.method}</td><td><code>{entry.url.slice(0, 140)}</code></td><td>{entry.status}</td>
                <td>{entry.req_bytes}/{entry.resp_bytes}</td><td>{entry.session_id ? entry.session_id.slice(0, 10) : "-"}</td>
              </tr>
            ))}
          </tbody>
        </table>
        </div>
        {traffic.length === 0 && <p className="muted-copy">{t("admin.traffic.empty")}</p>}
      </AdminPanel>
    </div>
  );
}
