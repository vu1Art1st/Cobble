import { useCallback, useEffect, useMemo, useState } from "react";
import { Activity, CheckCircle2, CirclePlus, RefreshCw, Save, Server, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Badge, Empty, Field, Notice, PageHeader } from "@/components/workbench/Primitives";
import { agentApi } from "@/lib/agent-api";
import type {
  AgentModelProfile,
  AgentModelProfilePayload,
  AgentModelUsage,
  AgentModelUsageTotals,
  AgentRole,
} from "@/lib/agent-api";
import type { ModelProfile } from "@/lib/workbench-types";
import { t } from "@/i18n";

export interface Draft extends AgentModelProfilePayload {
  id?: string;
  name: string;
  format: string;
  base_url: string;
  model: string;
  context_window: number;
  max_tokens: number;
  reasoning_effort: string;
  thinking_type: string;
  request_timeout_ms: number;
  max_retries: number;
  retry_interval_ms: number;
  proxy: string;
  priority: number;
  pool_enabled: boolean;
  enabled: boolean;
  rate_limit_per_sec: number;
  rate_limit_per_min: number;
  session_header_key: string;
  cache_enabled: boolean;
  secret_name: string;
  is_default: boolean;
}

export function draftFrom(profile?: AgentModelProfile): Draft {
  if (!profile) {
    return {
      name: "", format: "openai", base_url: "", model: "", context_window: 131072, max_tokens: 8192,
      reasoning_effort: "", thinking_type: "enabled", request_timeout_ms: 120000, max_retries: 3,
      retry_interval_ms: 0, proxy: "", priority: 100, pool_enabled: true, enabled: true,
      rate_limit_per_sec: 0, rate_limit_per_min: 0, session_header_key: "", cache_enabled: true,
      secret_name: "", is_default: false,
    };
  }
  return {
    id: profile.id, name: profile.name, format: profile.format, base_url: profile.base_url,
    model: profile.model, context_window: profile.context_window ?? 131072, max_tokens: profile.max_tokens ?? 8192,
    reasoning_effort: profile.reasoning_effort ?? "", thinking_type: profile.thinking_type || "enabled",
    request_timeout_ms: profile.request_timeout_ms ?? 120000, max_retries: profile.max_retries ?? 3,
    retry_interval_ms: profile.retry_interval_ms ?? 0, proxy: profile.proxy ?? "", priority: profile.priority ?? 100,
    pool_enabled: profile.pool_enabled ?? true, enabled: profile.enabled ?? true,
    rate_limit_per_sec: profile.rate_limit_per_sec ?? 0, rate_limit_per_min: profile.rate_limit_per_min ?? 0,
    session_header_key: profile.session_header_key ?? "", cache_enabled: profile.cache_enabled ?? true,
    // Keep the full core credential reference (secret: or env:). It is written
    // back on save, so editing other fields never clears an env: reference.
    secret_name: profile.credential_ref ?? "", is_default: profile.is_default,
  };
}

export function isReadOnlyModelProfile(profile?: { id?: string } | null): boolean {
  return profile?.id === "default" || profile?.id === "fake";
}

/** Prefer an editable DB profile; fall back to the built-in read-only rows. */
export function pickSelectedModelId(profiles: AgentModelProfile[], current = ""): string {
  if (current && profiles.some(item => item.id === current)) return current;
  const editable = profiles.filter(item => !isReadOnlyModelProfile(item));
  return editable.find(item => item.is_default)?.id
    ?? editable[0]?.id
    ?? profiles.find(item => item.is_default)?.id
    ?? profiles[0]?.id
    ?? "";
}

/** Build the PATCH/POST body; an explicit api_key wins over the stored reference. */
export function buildModelProfilePayload(draft: Draft, apiKey: string): AgentModelProfilePayload {
  return {
    ...draft,
    secret_name: draft.secret_name.trim(),
    api_key: apiKey.trim() || undefined,
  };
}

export function CoreModelsView({ navigate, legacyModels }: { navigate: (route: "agents") => void; legacyModels: ModelProfile[] }): JSX.Element {
  const [profiles, setProfiles] = useState<AgentModelProfile[]>([]);
  const [roles, setRoles] = useState<AgentRole[]>([]);
  const [usage, setUsage] = useState<AgentModelUsage[]>([]);
  const [totals, setTotals] = useState<AgentModelUsageTotals[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [message, setMessage] = useState("");
  const [selectedId, setSelectedId] = useState<string>("");
  const [draft, setDraft] = useState<Draft | null>(null);
  const [apiKey, setApiKey] = useState("");
  const [busy, setBusy] = useState("");
  const [testResult, setTestResult] = useState<Record<string, unknown> | null>(null);
  const [discovered, setDiscovered] = useState<string[]>([]);
  const [probes, setProbes] = useState<Array<{ effort: string; supported: boolean; detail: string }>>([]);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setError(null);
    try {
      const [list, roleList, usageResult] = await Promise.all([
        agentApi.listModels(signal),
        agentApi.listRoles(signal).catch(() => [] as AgentRole[]),
        agentApi.listModelUsage("", signal).catch(() => ({ usage: [] as AgentModelUsage[], totals: [] as AgentModelUsageTotals[] })),
      ]);
      setProfiles(list);
      setRoles(roleList);
      setUsage(usageResult.usage.slice(0, 80));
      setTotals(usageResult.totals);
      setSelectedId(current => pickSelectedModelId(list, current));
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

  const selected = useMemo(() => profiles.find(item => item.id === selectedId) ?? null, [profiles, selectedId]);
  // Built-in env/fake rows are read-only; a new-profile form stays editable even
  // if the operator types a reserved id (core will reject it with a clear error).
  const readOnly = isReadOnlyModelProfile(selected);
  useEffect(() => {
    setDraft(draftFrom(selected ?? undefined));
    setApiKey("");
    setTestResult(null);
    setDiscovered([]);
    setProbes([]);
  }, [selectedId, selected]);

  const update = <K extends keyof Draft>(key: K, value: Draft[K]) => setDraft(current => current ? { ...current, [key]: value } : current);

  const startNew = () => {
    setSelectedId("");
    setDraft(draftFrom());
    setApiKey("");
    setTestResult(null);
    setDiscovered([]);
    setProbes([]);
    setMessage("");
  };

  const save = async () => {
    if (!draft || readOnly) return;
    setBusy("save"); setError(null); setMessage("");
    try {
      const payload = buildModelProfilePayload(draft, apiKey);
      if (draft.id) {
        const saved = await agentApi.updateModelProfile(draft.id, payload);
        setSelectedId(saved.id);
        setMessage(t("models.saved"));
      } else {
        const saved = await agentApi.createModelProfile(payload);
        setSelectedId(saved.id);
        setMessage(t("models.saved"));
      }
      setApiKey("");
      await load();
    } catch (cause) { setError(cause); } finally { setBusy(""); }
  };

  const remove = async () => {
    if (!selected || readOnly || !window.confirm(t("modelsCore.deleteConfirm"))) return;
    setBusy("delete"); setError(null);
    try {
      await agentApi.deleteModelProfile(selected.id);
      setSelectedId("");
      await load();
      setMessage(t("modelsCore.deleted"));
    } catch (cause) { setError(cause); } finally { setBusy(""); }
  };

  const makeDefault = async () => {
    if (!selected) return;
    setBusy("default"); setError(null);
    try {
      await agentApi.setDefaultModelProfile(selected.id);
      await load();
      setMessage(t("modelsCore.defaultSet"));
    } catch (cause) { setError(cause); } finally { setBusy(""); }
  };

  const test = async () => {
    if (!selected) return;
    setBusy("test"); setError(null); setTestResult(null);
    try { setTestResult(await agentApi.testModelProfile(selected.id) as unknown as Record<string, unknown>); }
    catch (cause) { setError(cause); } finally { setBusy(""); }
  };

  const discover = async () => {
    if (!selected) return;
    setBusy("discover"); setError(null);
    try {
      const models = await agentApi.discoverModelProfile(selected.id);
      setDiscovered(models);
      setMessage(t("models.discovered", { count: String(models.length) }));
    } catch (cause) { setError(cause); } finally { setBusy(""); }
  };

  const probeEfforts = async () => {
    if (!selected) return;
    setBusy("probe"); setError(null);
    try {
      const result = await agentApi.probeModelEffort(selected.id, {
        efforts: ["low", "medium", "high", "max"],
        thinking_type: draft?.thinking_type ?? "",
      });
      setProbes(result.probes);
      await load();
    } catch (cause) { setError(cause); } finally { setBusy(""); }
  };

  const resetHealth = async () => {
    if (!selected) return;
    setBusy("health"); setError(null);
    try {
      await agentApi.resetModelHealth(selected.id);
      await load();
      setMessage(t("modelsCore.healthReset"));
    } catch (cause) { setError(cause); } finally { setBusy(""); }
  };

  return (
    <div className="page models-page" data-testid="page-models">
      <PageHeader
        title={t("modelsCore.title")}
        description={t("modelsCore.description")}
        action={<Button data-testid="model-create" onClick={startNew}><CirclePlus size={15} />{t("models.new")}</Button>}
      />
      <Notice testId="models-core-authority">{t("modelsCore.authorityNote")}</Notice>
      {error !== null && <ErrorNotice error={error} retry={() => void load()} />}
      {message && <Notice tone="success" testId="models-core-message">{message}</Notice>}
      <div className="admin-split">
        <section className="panel" data-testid="models-core-list">
          <div className="list-heading">{t("models.profiles")}<Badge>{profiles.length}</Badge></div>
          {loading && <p className="muted-copy">{t("common.loading")}</p>}
          {!loading && profiles.length === 0 && <Empty title={t("models.noProfiles")} detail={t("models.noProfilesDetail")} />}
          {profiles.map(profile => (
            <button
              key={profile.id}
              type="button"
              className={profile.id === selectedId ? "admin-row selected" : "admin-row"}
              data-testid={`model-profile-row-${profile.id}`}
              onClick={() => setSelectedId(profile.id)}
            >
              <div>
                <strong>{profile.name || profile.id}</strong>{" "}
                {profile.is_default && <Badge tone="blue">{t("models.defaultBadge")}</Badge>}
                {profile.fake && <Badge>{t("agent.models.fake")}</Badge>}
                {isReadOnlyModelProfile(profile) && <Badge>{t("evidence.readOnly")}</Badge>}
                {!profile.configured && <Badge tone="amber">{t("agent.models.unconfigured")}</Badge>}
                <div className="muted-copy">{profile.id} · {profile.format} · {profile.model}</div>
                <div className="muted-copy">
                  {t("modelsCore.poolHint", { priority: String(profile.priority ?? 100), state: profile.health?.state ?? t("modelsCore.unknown") })}
                </div>
              </div>
            </button>
          ))}
          <div className="panel-actions">
            <Button variant="outline" size="sm" data-testid="models-core-refresh" onClick={() => void load()}><RefreshCw size={14} />{t("common.refresh")}</Button>
            <Button variant="outline" size="sm" onClick={() => navigate("agents")}>{t("modelsCore.openRoles")}</Button>
          </div>
        </section>

        <section className="panel" data-testid="models-core-editor">
          {draft === null ? <p className="muted-copy">{t("modelsCore.selectHint")}</p> : (
            <>
              <div className="editor-heading">
                <div><h2>{draft.name || t("modelsCore.newProfile")}</h2><p>{t("models.credentialsWriteOnly")}</p></div>
                {draft.id && <Badge>{draft.id}</Badge>}
              </div>
              {readOnly && <Notice testId="models-core-readonly">{draft.id} · {t("evidence.readOnly")} · {t("settings.notWritableHere")}</Notice>}
              <div className="form-grid">
                {!draft.id && <Field label={t("modelsCore.field.id")}><input data-testid="model-id" value={draft.id ?? ""} disabled={readOnly} onChange={event => update("id", event.target.value)} placeholder={t("modelsCore.idPlaceholder")} /></Field>}
                <Field label={t("models.field.name")}><input data-testid="model-name" value={draft.name} disabled={readOnly} onChange={event => update("name", event.target.value)} /></Field>
                <Field label={t("models.field.format")}><select data-testid="model-format" value={draft.format} disabled={readOnly} onChange={event => update("format", event.target.value)}><option value="openai">OpenAI Chat</option><option value="anthropic">Anthropic</option><option value="openai-responses">OpenAI Responses</option></select></Field>
                <Field label={t("models.field.baseUrl")}><input data-testid="model-base-url" value={draft.base_url} disabled={readOnly} onChange={event => update("base_url", event.target.value)} /></Field>
                <Field label={t("models.field.model")}><div className="field-with-action"><input data-testid="model-model" value={draft.model} disabled={readOnly} onChange={event => update("model", event.target.value)} /><Button data-testid="model-discover" variant="outline" size="sm" disabled={readOnly || !draft.id || busy !== ""} onClick={() => void discover()}>{busy === "discover" ? t("models.discovering") : t("models.discover")}</Button></div></Field>
                {discovered.length > 0 && <Field label={t("models.useDiscovered")}><select data-testid="model-discovered-select" value={draft.model} disabled={readOnly} onChange={event => update("model", event.target.value)}>{discovered.map(item => <option key={item} value={item}>{item}</option>)}</select></Field>}
                <Field label={t("models.field.apiKey")} hint={selected?.credential_ref || ""}><input data-testid="model-api-key" type="password" autoComplete="new-password" value={apiKey} disabled={readOnly} onChange={event => setApiKey(event.target.value)} placeholder={selected?.has_api_key ? t("models.apiKeyPlaceholder") : t("models.apiKeyPlaceholderEmpty")} /></Field>
                <Field label={t("modelsCore.field.secretRef")}><input data-testid="model-secret-ref" value={draft.secret_name} disabled={readOnly} onChange={event => update("secret_name", event.target.value)} placeholder="secret:model-key / env:COBBLE_MODEL_API_KEY" /></Field>
                <Field label={t("models.field.contextWindow")}><input data-testid="model-context-window" type="number" value={draft.context_window} disabled={readOnly} onChange={event => update("context_window", Number(event.target.value))} /></Field>
                <Field label={t("models.field.maxTokens")}><input data-testid="model-max-tokens" type="number" value={draft.max_tokens} disabled={readOnly} onChange={event => update("max_tokens", Number(event.target.value))} /></Field>
                <Field label={t("models.field.thinking")}><select data-testid="model-thinking" value={draft.thinking_type} disabled={readOnly} onChange={event => update("thinking_type", event.target.value)}><option value="enabled">{t("models.thinking.enabled")}</option><option value="disabled">{t("models.thinking.disabled")}</option><option value="">{t("modelsCore.modelDefault")}</option></select></Field>
                <Field label={t("models.field.effort")} hint={selected?.verified_efforts?.length ? t("modelsCore.verifiedEfforts", { list: selected.verified_efforts.join(", ") }) : t("modelsCore.unverifiedEffort")}><select data-testid="model-effort" value={draft.reasoning_effort} disabled={readOnly} onChange={event => update("reasoning_effort", event.target.value)}><option value="">{t("modelsCore.modelDefault")}</option>{["low", "medium", "high", "max"].map(value => <option key={value} value={value}>{value}</option>)}</select></Field>
                <Field label={t("modelsCore.field.timeoutMs")}><input data-testid="model-timeout-ms" type="number" value={draft.request_timeout_ms} disabled={readOnly} onChange={event => update("request_timeout_ms", Number(event.target.value))} /></Field>
                <Field label={t("models.field.retries")}><input data-testid="model-retries" type="number" value={draft.max_retries} disabled={readOnly} onChange={event => update("max_retries", Number(event.target.value))} /></Field>
                <Field label={t("modelsCore.field.retryInterval")}><input data-testid="model-retry-interval" type="number" value={draft.retry_interval_ms} disabled={readOnly} onChange={event => update("retry_interval_ms", Number(event.target.value))} /></Field>
                <Field label={t("models.field.ratePerSecond")}><input data-testid="model-rate-sec" type="number" value={draft.rate_limit_per_sec} disabled={readOnly} onChange={event => update("rate_limit_per_sec", Number(event.target.value))} /></Field>
                <Field label={t("models.field.rateLimit")}><input data-testid="model-rate-min" type="number" value={draft.rate_limit_per_min} disabled={readOnly} onChange={event => update("rate_limit_per_min", Number(event.target.value))} /></Field>
                <Field label={t("models.field.proxy")}><input data-testid="model-proxy" value={draft.proxy} disabled={readOnly} onChange={event => update("proxy", event.target.value)} /></Field>
                <Field label={t("modelsCore.field.priority")}><input data-testid="model-priority" type="number" value={draft.priority} disabled={readOnly} onChange={event => update("priority", Number(event.target.value))} /></Field>
                <Field label={t("modelsCore.field.sessionHeader")}><input data-testid="model-session-header" value={draft.session_header_key} disabled={readOnly} onChange={event => update("session_header_key", event.target.value)} /></Field>
              </div>
              <div className="toggle-row">
                <label className="toggle-label"><input data-testid="model-enabled" type="checkbox" checked={draft.enabled} disabled={readOnly} onChange={event => update("enabled", event.target.checked)} />{t("modelsCore.field.enabled")}</label>
                <label className="toggle-label"><input data-testid="model-pool" type="checkbox" checked={draft.pool_enabled} disabled={readOnly} onChange={event => update("pool_enabled", event.target.checked)} />{t("modelsCore.field.pool")}</label>
                <label className="toggle-label"><input data-testid="model-cache" type="checkbox" checked={draft.cache_enabled} disabled={readOnly} onChange={event => update("cache_enabled", event.target.checked)} />{t("modelsCore.field.cache")}</label>
                <label className="toggle-label"><input data-testid="model-default" type="checkbox" checked={draft.is_default} disabled={readOnly} onChange={event => update("is_default", event.target.checked)} />{t("models.isDefault")}</label>
              </div>
              <div className="panel-actions">
                <Button data-testid="model-save" disabled={readOnly || busy !== "" || !draft.name.trim() || !draft.model.trim()} onClick={() => void save()}><Save size={14} />{busy === "save" ? t("common.saving") : t("models.saveProfile")}</Button>
                {draft.id && <Button variant="outline" data-testid="model-test" disabled={busy !== ""} onClick={() => void test()}><Activity size={14} />{busy === "test" ? t("models.probing") : t("modelsCore.test")}</Button>}
                {draft.id && !selected?.is_default && <Button variant="outline" data-testid="model-set-default" disabled={busy !== "" || draft.id === "fake"} onClick={() => void makeDefault()}><CheckCircle2 size={14} />{t("modelsCore.setDefault")}</Button>}
                {draft.id && <Button variant="outline" data-testid="model-probe-effort" disabled={readOnly || busy !== ""} onClick={() => void probeEfforts()}><Server size={14} />{t("modelsCore.probeEffort")}</Button>}
                {draft.id && selected?.health && <Button variant="outline" data-testid="model-reset-health" disabled={busy !== ""} onClick={() => void resetHealth()}>{t("modelsCore.resetHealth")}</Button>}
                {draft.id && <Button variant="destructive" data-testid="model-delete" disabled={readOnly || busy !== ""} onClick={() => void remove()}><Trash2 size={14} />{t("modelsCore.delete")}</Button>}
              </div>
              {testResult && (
                <Notice tone={testResult.ok ? "success" : "error"} testId="model-test-result">
                  {testResult.ok
                    ? t("modelsCore.testOk", { reply: String(testResult.reply ?? ""), latency: String(testResult.latency_ms ?? 0) })
                    : t("modelsCore.testFail", { reason: `${String(testResult.error_class ?? "")}: ${String(testResult.message ?? "")}` })}
                </Notice>
              )}
              {probes.length > 0 && (
                <div className="muted-copy" data-testid="model-probe-results">
                  {probes.map(item => `${item.effort}:${item.supported ? "✓" : "✗"}`).join(" · ")}
                </div>
              )}
              {selected?.health && (
                <div className="muted-copy" data-testid="model-health">
                  {t("modelsCore.healthLine", { state: selected.health.state, failures: String(selected.health.consecutive_failures), cooldown: selected.health.cooldown_until ? new Date(selected.health.cooldown_until * 1000).toLocaleString() : "—" })}
                </div>
              )}
            </>
          )}
        </section>
      </div>

      <section className="panel" data-testid="models-core-roles">
        <h3>{t("modelsCore.roleBinding")}</h3>
        <p className="muted-copy">{t("modelsCore.roleBindingHint")}</p>
        <table className="data-table">
          <thead><tr><th>{t("modelsCore.role")}</th><th>{t("modelsCore.roleModel")}</th></tr></thead>
          <tbody>{roles.map(role => <tr key={role.key}><td>{role.key}</td><td><code>{role.default_model_profile_id || "default"}</code></td></tr>)}</tbody>
        </table>
      </section>

      <section className="panel" data-testid="models-core-usage">
        <h3>{t("modelsCore.usage")}</h3>
        {totals.length === 0 ? <p className="muted-copy">{t("modelsCore.noUsage")}</p> : (
          <table className="data-table">
            <thead><tr><th>{t("modelsCore.profile")}</th><th>{t("modelsCore.calls")}</th><th>{t("modelsCore.failures")}</th><th>{t("modelsCore.transfers")}</th><th>{t("modelsCore.tokens")}</th><th>{t("modelsCore.cacheTokens")}</th></tr></thead>
            <tbody>{totals.map(row => <tr key={row.profile_id}><td>{row.profile_id}</td><td>{row.calls}</td><td>{row.failures}</td><td>{row.transfers}</td><td>{row.input_tokens + row.output_tokens}</td><td>{row.cache_read_tokens}/{row.cache_write_tokens}</td></tr>)}</tbody>
          </table>
        )}
        {usage.length > 0 && (
          <details>
            <summary>{t("modelsCore.usageDetail")}</summary>
            <table className="data-table">
              <thead><tr><th>{t("modelsCore.time")}</th><th>{t("modelsCore.profile")}</th><th>{t("modelsCore.status")}</th><th>{t("modelsCore.errorClass")}</th><th>{t("modelsCore.transferredFrom")}</th><th>{t("modelsCore.latency")}</th><th>{t("modelsCore.tokens")}</th></tr></thead>
              <tbody>{usage.slice(0, 40).map(row => <tr key={row.id}><td>{new Date(row.created_at * 1000).toLocaleTimeString()}</td><td>{row.profile_id}</td><td>{row.status}</td><td>{row.error_class || "—"}</td><td>{row.transferred_from || "—"}</td><td>{row.latency_ms}ms</td><td>{row.input_tokens + row.output_tokens}</td></tr>)}</tbody>
            </table>
          </details>
        )}
      </section>

      <section className="panel" data-testid="models-legacy-bff">
        <h3>{t("modelsCore.legacyTitle")}</h3>
        <p className="muted-copy">{t("modelsCore.legacyNote")}</p>
        <p className="muted-copy"><code>python -m cobble.legacy_model_migrate --control-plane-db control-plane/data/cobble.sqlite3 --core-url http://127.0.0.1:8766</code></p>
        {legacyModels.length === 0 ? <p className="muted-copy">{t("common.none")}</p> : (
          <table className="data-table">
            <thead><tr><th>{t("models.field.name")}</th><th>{t("models.field.model")}</th><th>{t("models.field.baseUrl")}</th><th>{t("modelsCore.roleModel")}</th></tr></thead>
            <tbody>{legacyModels.map(model => <tr key={model.id}><td>{model.name}</td><td><code>{model.model}</code></td><td>{model.baseUrl}</td><td><code>{model.id}</code></td></tr>)}</tbody>
          </table>
        )}
      </section>
    </div>
  );
}
