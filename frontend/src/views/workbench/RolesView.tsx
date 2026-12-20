import { useCallback, useEffect, useMemo, useState } from "react";
import { Bot, Check, History, RefreshCw, Save, Search, X } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Badge, Notice, PageHeader } from "@/components/workbench/Primitives";
import { agentApi, type AgentModelProfile } from "@/lib/agent-api";
import {
  phase4AdminApi,
  type AgentRoleDetail,
  type AgentRoleVersion,
  type RolePreview,
  type RoleVisibility,
  type RoleVisibilityResource,
} from "@/lib/agent-admin-api";
import { diffLines, isDiffEmpty } from "@/lib/diff";
import { dateLabel } from "@/lib/workbench/contracts";
import type { Route } from "@/lib/workbench-types";
import { t } from "@/i18n";

interface RoleDraft {
  name: string;
  description: string;
  system_prompt: string;
  run_seconds: number;
  max_turns: number;
  default_model_profile_id: string;
  enabled: boolean;
}

function draftFromRole(role: AgentRoleDetail): RoleDraft {
  return {
    name: role.name,
    description: role.description,
    system_prompt: role.system_prompt,
    run_seconds: role.run_seconds,
    max_turns: role.max_turns,
    default_model_profile_id: role.default_model_profile_id || "default",
    enabled: role.enabled,
  };
}

function draftDiffers(a: RoleDraft, b: RoleDraft): boolean {
  return (
    a.name !== b.name || a.description !== b.description || a.system_prompt !== b.system_prompt ||
    a.run_seconds !== b.run_seconds || a.max_turns !== b.max_turns ||
    a.default_model_profile_id !== b.default_model_profile_id || a.enabled !== b.enabled
  );
}

type SheetTab = "config" | "visibility" | "versions";

const PROMPT_VARIABLES = ["Now", "NowTurn", "AgentKey", "Workspace"] as const;

export function RolesView({ navigate }: { navigate: (route: Route) => void }): JSX.Element {
  const [roles, setRoles] = useState<AgentRoleDetail[]>([]);
  const [models, setModels] = useState<AgentModelProfile[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [search, setSearch] = useState("");
  const [selectedKey, setSelectedKey] = useState<string | null>(null);
  const [original, setOriginal] = useState<AgentRoleDetail | null>(null);
  const [draft, setDraft] = useState<RoleDraft | null>(null);
  const [tab, setTab] = useState<SheetTab>("config");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [sheetError, setSheetError] = useState<unknown>(null);
  const [note, setNote] = useState("");
  const [preview, setPreview] = useState<RolePreview | null>(null);
  const [previewBusy, setPreviewBusy] = useState(false);
  const [visibility, setVisibility] = useState<RoleVisibility | null>(null);
  const [visibilityBusy, setVisibilityBusy] = useState("");
  const [versions, setVersions] = useState<AgentRoleVersion[] | null>(null);
  const [versionDetail, setVersionDetail] = useState<AgentRoleVersion | null>(null);
  const [diffVersion, setDiffVersion] = useState<AgentRoleVersion | null>(null);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setError(null);
    try {
      const [roleList, profileList] = await Promise.all([
        phase4AdminApi.listRoles(signal),
        agentApi.listModels(signal).catch(() => [] as AgentModelProfile[]),
      ]);
      setRoles(roleList);
      setModels(profileList);
    } catch (cause) {
      if (!signal?.aborted) setError(cause);
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);

  const dirty = original !== null && draft !== null && draftDiffers(draft, draftFromRole(original));

  useEffect(() => {
    if (!dirty) return;
    const beforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = "";
    };
    window.addEventListener("beforeunload", beforeUnload);
    return () => window.removeEventListener("beforeunload", beforeUnload);
  }, [dirty]);

  const filtered = useMemo(() => {
    const needle = search.trim().toLowerCase();
    if (!needle) return roles;
    return roles.filter(role =>
      `${role.key} ${role.name} ${role.description}`.toLowerCase().includes(needle),
    );
  }, [roles, search]);

  const refreshRole = (updated: AgentRoleDetail) => {
    setRoles(current => current.map(role => role.key === updated.key ? updated : role));
    setOriginal(updated);
    setDraft(draftFromRole(updated));
  };

  const openRole = (role: AgentRoleDetail) => {
    setSelectedKey(role.key);
    setOriginal(role);
    setDraft(draftFromRole(role));
    setTab("config");
    setMessage("");
    setSheetError(null);
    setNote("");
    setPreview(null);
    setVisibility(null);
    setVersions(null);
    setVersionDetail(null);
    setDiffVersion(null);
  };

  const closeSheet = () => {
    if (dirty && !window.confirm(t("roles.unsaved"))) return;
    setSelectedKey(null);
    setOriginal(null);
    setDraft(null);
  };

  const loadVisibility = useCallback(async (key: string) => {
    try {
      setVisibility(await phase4AdminApi.getRoleVisibility(key));
    } catch (cause) {
      setSheetError(cause);
    }
  }, []);

  const loadVersions = useCallback(async (key: string) => {
    try {
      setVersions((await phase4AdminApi.listRoleVersions(key)).versions);
    } catch (cause) {
      setSheetError(cause);
    }
  }, []);

  useEffect(() => {
    if (!selectedKey) return;
    if (tab === "visibility" && visibility === null) void loadVisibility(selectedKey);
    if (tab === "versions" && versions === null) void loadVersions(selectedKey);
  }, [selectedKey, tab, visibility, versions, loadVisibility, loadVersions]);

  useEffect(() => {
    if (!selectedKey || !original) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") closeSheet();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selectedKey, original, dirty]);

  const save = async () => {
    if (!selectedKey || !draft) return;
    setBusy(true);
    setSheetError(null);
    setMessage("");
    try {
      const result = await phase4AdminApi.putRole(selectedKey, { ...draft, note: note.trim() });
      refreshRole(result.role);
      setNote("");
      setMessage(t("roles.saved", { version: result.version.version }));
      setVersions(null);
      setPreview(null);
    } catch (cause) {
      setSheetError(cause);
    } finally {
      setBusy(false);
    }
  };

  const restoreDefault = async () => {
    if (!selectedKey) return;
    if (!window.confirm(t("roles.restoreDefaultConfirm"))) return;
    setBusy(true);
    setSheetError(null);
    setMessage("");
    try {
      const result = await phase4AdminApi.restoreRoleDefault(selectedKey);
      refreshRole(result.role);
      setVersions(null);
      setMessage(t("roles.saved", { version: result.version.version }));
    } catch (cause) {
      setSheetError(cause);
    } finally {
      setBusy(false);
    }
  };

  const runPreview = async () => {
    if (!selectedKey || !draft) return;
    setPreviewBusy(true);
    setSheetError(null);
    try {
      setPreview(await phase4AdminApi.previewRolePrompt(selectedKey, draft.system_prompt));
    } catch (cause) {
      setSheetError(cause);
    } finally {
      setPreviewBusy(false);
    }
  };

  const toggleVisibility = async (kind: "mcp" | "skill" | "custom_tool", resource: RoleVisibilityResource) => {
    if (!selectedKey) return;
    const key = `${kind}:${resource.name}`;
    setVisibilityBusy(key);
    setSheetError(null);
    setMessage("");
    try {
      const result = await phase4AdminApi.setRoleVisibility(selectedKey, { kind, name: resource.name, allowed: !resource.allowed });
      setVisibility(current => {
        if (!current) return current;
        const listKey = kind === "mcp" ? "mcp" : kind === "skill" ? "skills" : "custom_tools";
        return {
          ...current,
          [listKey]: current[listKey].map(item => item.name === resource.name ? { ...item, allowed: result.allowed, roles: result.roles } : item),
        };
      });
      setMessage(t("roles.visibilitySaved"));
    } catch (cause) {
      setSheetError(cause);
    } finally {
      setVisibilityBusy("");
    }
  };

  const viewVersion = async (version: number) => {
    if (!selectedKey) return;
    setSheetError(null);
    try {
      setVersionDetail(await phase4AdminApi.getRoleVersion(selectedKey, version));
      setDiffVersion(null);
    } catch (cause) {
      setSheetError(cause);
    }
  };

  const showDiff = async (version: number) => {
    if (!selectedKey) return;
    setSheetError(null);
    try {
      const detail = await phase4AdminApi.getRoleVersion(selectedKey, version);
      setDiffVersion(detail);
      setVersionDetail(null);
    } catch (cause) {
      setSheetError(cause);
    }
  };

  const loadVersionIntoEditor = async (version: number) => {
    if (!selectedKey) return;
    setSheetError(null);
    try {
      const detail = await phase4AdminApi.getRoleVersion(selectedKey, version);
      setDraft({
        name: detail.name,
        description: detail.description,
        system_prompt: detail.system_prompt,
        run_seconds: detail.run_seconds,
        max_turns: detail.max_turns,
        default_model_profile_id: detail.default_model_profile_id || "default",
        enabled: detail.enabled,
      });
      setTab("config");
      setMessage(t("roles.versionLoaded", { version }));
    } catch (cause) {
      setSheetError(cause);
    }
  };

  const restoreVersion = async (version: number) => {
    if (!selectedKey) return;
    setBusy(true);
    setSheetError(null);
    setMessage("");
    try {
      const result = await phase4AdminApi.restoreRoleVersion(selectedKey, version, "");
      refreshRole(result.role);
      setVersions(null);
      setMessage(t("roles.saved", { version: result.version.version }));
    } catch (cause) {
      setSheetError(cause);
    } finally {
      setBusy(false);
    }
  };

  const modelOptions = useMemo(() => {
    const options: Array<{ id: string; label: string }> = [{ id: "default", label: t("roles.modelDefault") }];
    for (const profile of models) {
      if (profile.id === "default") continue;
      options.push({ id: profile.id, label: `${profile.name || profile.id} · ${profile.model}` });
    }
    if (!options.some(option => option.id === "fake") && (models.some(profile => profile.id === "fake") || draft?.default_model_profile_id === "fake")) {
      options.push({ id: "fake", label: t("roles.modelFake") });
    }
    if (draft && !options.some(option => option.id === draft.default_model_profile_id)) {
      options.push({ id: draft.default_model_profile_id, label: draft.default_model_profile_id });
    }
    return options;
  }, [models, draft]);

  const insertVariable = (name: string) => {
    if (!draft) return;
    updateDraft({ system_prompt: `${draft.system_prompt}${draft.system_prompt.endsWith("\n") || draft.system_prompt === "" ? "" : " "}{{.${name}}}` });
  };

  const updateDraft = (patch: Partial<RoleDraft>) => {
    setDraft(current => current ? { ...current, ...patch } : current);
  };

  const promptDiff = diffVersion && draft ? diffLines(diffVersion.system_prompt, draft.system_prompt) : [];

  return (
    <div className="page" data-testid="page-agents">
      <PageHeader
        title={t("roles.title")}
        description={t("roles.description")}
        action={<Button variant="outline" size="sm" onClick={() => void load()}><RefreshCw size={14} />{t("workspace.refresh")}</Button>}
      />
      {error !== null && <ErrorNotice error={error} retry={() => void load()} />}
      {loading && <Notice>{t("roles.loading")}</Notice>}
      <div className="roles-toolbar">
        <label className="roles-search">
          <Search size={15} />
          <input
            data-testid="roles-search"
            aria-label={t("roles.search")}
            placeholder={t("roles.search")}
            value={search}
            onChange={event => setSearch(event.target.value)}
          />
        </label>
        <span className="muted-copy">{t("roles.takeEffect")}</span>
      </div>
      {!loading && filtered.length === 0 && <Notice testId="roles-empty">{t("roles.empty")}</Notice>}
      <div className="role-card-grid">
        {filtered.map(role => (
          <article key={role.key} className="role-card" data-testid={`role-card-${role.key}`}>
            <header>
              <span className="role-card-icon"><Bot size={18} /></span>
              <div className="role-card-title">
                <span className="agent-mono-label">{role.key}</span>
                <h2>{role.name}</h2>
              </div>
              <div className="role-card-badges">
                {role.is_default && <Badge tone="green">{t("roles.defaultBadge")}</Badge>}
                <Badge tone={role.enabled ? "green" : "red"}>{role.enabled ? t("roles.enabled") : t("roles.disabled")}</Badge>
              </div>
            </header>
            <p className="role-card-description">{role.description}</p>
            <dl className="role-card-meta">
              <div><dt>{t("roles.version", { version: role.version })}</dt><dd>{dateLabel(new Date(role.updated_at * 1000).toISOString())}</dd></div>
              <div><dt>{t("roles.runSeconds")}</dt><dd>{role.run_seconds}</dd></div>
              <div><dt>{t("roles.maxTurns")}</dt><dd>{role.max_turns}</dd></div>
              <div><dt>{t("roles.model")}</dt><dd>{role.default_model_profile_id || "default"}</dd></div>
            </dl>
            <footer>
              <Button size="sm" data-testid={`role-edit-${role.key}`} onClick={() => openRole(role)}>{t("roles.edit")}</Button>
            </footer>
          </article>
        ))}
      </div>
      <p className="muted-copy roles-legacy-note">
        {t("roles.legacyNote")}{" "}
        <button type="button" className="text-button" data-testid="roles-open-legacy" onClick={() => navigate("legacy-agents")}>{t("roles.legacyLink")}</button>
      </p>

      {selectedKey && original && draft && (
        <div className="modal-layer roles-sheet-layer" role="dialog" aria-modal="true" aria-label={t("roles.edit")} data-testid="roles-sheet">
          <button type="button" className="drawer-scrim" aria-label={t("roles.close")} onClick={closeSheet} />
          <aside className="roles-sheet">
            <header className="roles-sheet-head">
              <div>
                <span className="agent-mono-label">{original.key}</span>
                <h2>{original.name}</h2>
                <small>{t("roles.version", { version: original.version })}{dirty ? ` · ${t("roles.dirty")}` : ""}</small>
              </div>
              <Button variant="ghost" size="icon-sm" data-testid="roles-sheet-close" aria-label={t("roles.close")} onClick={closeSheet}><X size={18} /></Button>
            </header>
            <div className="roles-sheet-tabs" role="tablist">
              {(["config", "visibility", "versions"] as SheetTab[]).map(item => (
                <button
                  key={item}
                  type="button"
                  role="tab"
                  aria-selected={tab === item}
                  data-testid={`role-tab-${item}`}
                  className={tab === item ? "active" : undefined}
                  onClick={() => setTab(item)}
                >
                  {item === "config" ? t("roles.tab.config") : item === "visibility" ? t("roles.tab.visibility") : t("roles.tab.versions")}
                </button>
              ))}
            </div>
            <div className="roles-sheet-body">
              {sheetError !== null && <ErrorNotice error={sheetError} />}
              {message && <Notice tone="success" testId="role-message">{message}</Notice>}

              {tab === "config" && (
                <div className="roles-config">
                  <label className="field"><span>{t("roles.name")}</span><input data-testid="role-name" maxLength={80} value={draft.name} onChange={event => updateDraft({ name: event.target.value })} /></label>
                  <label className="field"><span>{t("roles.descriptionField")}</span><textarea data-testid="role-description" rows={3} maxLength={600} value={draft.description} onChange={event => updateDraft({ description: event.target.value })} /></label>
                  <div className="form-grid">
                    <label className="field"><span>{t("roles.model")}</span>
                      <select data-testid="role-model" value={draft.default_model_profile_id} onChange={event => updateDraft({ default_model_profile_id: event.target.value })}>
                        {modelOptions.map(option => <option key={option.id} value={option.id}>{option.label}</option>)}
                      </select>
                    </label>
                    <label className="field"><span>{t("roles.runSeconds")}</span><input data-testid="role-run-seconds" type="number" min={60} max={86400} value={draft.run_seconds} onChange={event => updateDraft({ run_seconds: Number(event.target.value) })} /></label>
                    <label className="field"><span>{t("roles.maxTurns")}</span><input data-testid="role-max-turns" type="number" min={1} max={2000} value={draft.max_turns} onChange={event => updateDraft({ max_turns: Number(event.target.value) })} /></label>
                    <label className="toggle-label"><input data-testid="role-enabled" type="checkbox" checked={draft.enabled} onChange={event => updateDraft({ enabled: event.target.checked })} />{t("roles.enabledField")}</label>
                  </div>
                  <label className="field">
                    <span>{t("roles.systemPrompt")} <small>{t("roles.promptChars", { count: draft.system_prompt.length })}</small></span>
                    <textarea data-testid="role-prompt" className="mono-textarea" rows={14} value={draft.system_prompt} placeholder={t("roles.noPrompt")} onChange={event => updateDraft({ system_prompt: event.target.value })} />
                    <small>{t("roles.promptHint")}</small>
                  </label>
                  <div className="role-variables" data-testid="role-variables">
                    <p className="muted-copy">{t("roles.variablesHint")}</p>
                    <div className="role-variable-buttons">
                      {PROMPT_VARIABLES.map(name => (
                        <button
                          key={name}
                          type="button"
                          className="role-variable-button"
                          data-testid={`role-variable-${name}`}
                          onClick={() => insertVariable(name)}
                          title={t(`roles.vars.${name}` as "roles.vars.Now")}
                        >
                          <code>{`{{.${name}}}`}</code>
                          <small>{t(`roles.vars.${name}` as "roles.vars.Now")}</small>
                        </button>
                      ))}
                    </div>
                  </div>
                  <label className="field"><span>{t("roles.saveNote")}</span><input data-testid="role-note" maxLength={500} value={note} onChange={event => setNote(event.target.value)} /></label>
                  <div className="roles-actions">
                    <Button data-testid="role-save" disabled={busy || !dirty} onClick={() => void save()}><Save size={14} />{busy ? t("roles.saving") : t("roles.save")}</Button>
                    <Button variant="outline" data-testid="role-preview" disabled={previewBusy} onClick={() => void runPreview()}><Check size={14} />{t("roles.preview")}</Button>
                    <Button variant="outline" data-testid="role-restore-default" disabled={busy} onClick={() => void restoreDefault()}>{t("roles.restoreDefault")}</Button>
                  </div>
                  {preview && (
                    <section className="panel">
                      <h3>{t("roles.previewTitle")}</h3>
                      <p className="muted-copy">{preview.note}</p>
                      <p className="muted-copy">{t("roles.previewNote")}</p>
                      {preview.sample_values && (
                        <p className="muted-copy" data-testid="role-preview-sample-values">
                          {Object.entries(preview.sample_values).map(([key, value]) => `${key}=${value}`).join(" · ")}
                        </p>
                      )}
                      <pre className="legal-text role-preview-output" data-testid="role-preview-output" tabIndex={0}>{preview.effective_prompt}</pre>
                    </section>
                  )}
                </div>
              )}

              {tab === "visibility" && (
                <div className="roles-visibility">
                  <p className="muted-copy">{t("roles.visibilityHint")}</p>
                  {visibility === null && <Notice>{t("common.loading")}</Notice>}
                  {visibility && (
                    <>
                      {(
                        [
                          ["mcp", t("roles.visibilityMcp"), visibility.mcp],
                          ["skill", t("roles.visibilitySkills"), visibility.skills],
                          ["custom_tool", t("roles.visibilityCustom"), visibility.custom_tools],
                        ] as Array<["mcp" | "skill" | "custom_tool", string, RoleVisibilityResource[]]>
                      ).map(([kind, label, list]) => (
                        <section className="panel" key={kind}>
                          <h3>{label}</h3>
                          {list.length === 0 && <p className="muted-copy">{t("roles.visibilityEmpty")}</p>}
                          {list.map(resource => (
                            <label className="visibility-row" key={`${kind}:${resource.name}`} data-testid={`visibility-${kind}-${resource.name}`}>
                              <input
                                type="checkbox"
                                checked={resource.allowed}
                                disabled={visibilityBusy === `${kind}:${resource.name}` || (kind === "skill" && resource.hidden === true)}
                                onChange={() => void toggleVisibility(kind, resource)}
                              />
                              <span className="visibility-name">{resource.name}</span>
                              {kind === "mcp" && <span className="agent-mono-label">{resource.transport}</span>}
                              {resource.enabled === false && <Badge tone="amber">{t("roles.disabled")}</Badge>}
                              {resource.hidden === true && <Badge tone="amber">{t("roles.hidden")}</Badge>}
                              <span className="visibility-roles">{resource.roles.join(" · ")}</span>
                            </label>
                          ))}
                        </section>
                      ))}
                      <section className="panel">
                        <h3>{t("roles.visibilityBuiltin")}</h3>
                        <p className="muted-copy">{t("roles.visibilityHint")}</p>
                        <div className="visibility-builtin">
                          {visibility.builtin_tools.map(tool => <Badge key={`${tool.source}:${tool.name}`} tone="neutral">{tool.name}</Badge>)}
                        </div>
                      </section>
                    </>
                  )}
                </div>
              )}

              {tab === "versions" && (
                <div className="roles-versions">
                  <div className="roles-actions">
                    <Button variant="outline" size="sm" onClick={() => void loadVersions(selectedKey)}><RefreshCw size={14} />{t("workspace.refresh")}</Button>
                  </div>
                  {versions === null && <Notice>{t("common.loading")}</Notice>}
                  {versions && versions.length === 0 && <Notice>{t("roles.visibilityEmpty")}</Notice>}
                  {versions && versions.map(version => (
                    <article className="version-row" key={version.version} data-testid={`role-version-${version.version}`}>
                      <header>
                        <strong>v{version.version}</strong>
                        {version.version === original.version && <Badge tone="green">{t("roles.versionCurrent")}</Badge>}
                        <span className="agent-mono-label">{dateLabel(new Date(version.created_at * 1000).toISOString())}</span>
                      </header>
                      <p>{version.name}</p>
                      {version.note && <small>{t("roles.versionNote", { note: version.note })}</small>}
                      <small>{t("roles.versionSource", { source: version.source })}</small>
                      <div className="version-actions">
                        <Button size="sm" variant="ghost" data-testid={`role-version-view-${version.version}`} onClick={() => void viewVersion(version.version)}>{t("roles.versionView")}</Button>
                        <Button size="sm" variant="ghost" data-testid={`role-version-diff-${version.version}`} onClick={() => void showDiff(version.version)}>{t("roles.versionDiff")}</Button>
                        <Button size="sm" variant="ghost" data-testid={`role-version-load-${version.version}`} onClick={() => void loadVersionIntoEditor(version.version)}>{t("roles.versionLoad")}</Button>
                        <Button size="sm" variant="outline" data-testid={`role-version-restore-${version.version}`} disabled={busy} onClick={() => void restoreVersion(version.version)}><History size={14} />{t("roles.versionRestore")}</Button>
                      </div>
                    </article>
                  ))}
                  {versionDetail && (
                    <section className="panel" data-testid="role-version-detail">
                      <h3>{t("roles.versionView")} v{versionDetail.version}</h3>
                      <pre className="legal-text" tabIndex={0}>{versionDetail.system_prompt || t("roles.noPrompt")}</pre>
                    </section>
                  )}
                  {diffVersion && (
                    <section className="panel" data-testid="role-diff">
                      <h3>{t("roles.diffTitle", { v: diffVersion.version })}</h3>
                      {isDiffEmpty(promptDiff) ? <p className="muted-copy">{t("roles.diffEmpty")}</p> : (
                        <pre className="diff-view" tabIndex={0}>
                          {promptDiff.map((line, index) => (
                            <span key={index} className={`diff-line ${line.type}`}>{line.type === "add" ? "+ " : line.type === "del" ? "- " : "  "}{line.text}{"\n"}</span>
                          ))}
                        </pre>
                      )}
                    </section>
                  )}
                </div>
              )}
            </div>
          </aside>
        </div>
      )}
    </div>
  );
}
