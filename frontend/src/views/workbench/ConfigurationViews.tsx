import { Bot, CirclePlus, History, PlugZap, RefreshCw, Save, Server, ThumbsDown, ThumbsUp, Trash2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Badge, Empty, Field, Notice, PageHeader, Status } from "@/components/workbench/Primitives";
import { errorDetails, errorFromCode } from "@/lib/workbench/error";
import { newIdempotencyKey, WorkbenchApiError } from "@/lib/workbench/http";
import { dateLabel, failureText, jsonText } from "@/lib/workbench/contracts";
import { enumLabel, errorMessage, formatNumber, t, zh, type MessageKey } from "@/i18n";
import {
  buildArgumentsFromSchema, initialArgumentValues, parseJsonSchema,
  type ArgumentBuildError, type ArgumentValues, type SchemaParseResult,
} from "@/lib/json-schema";
import type {
  ModelOverrideFields, ModelResolutionDto, ModelResolutionQuery,
} from "@/lib/workbench/model-resolution";
import { buildModelOverridePayload, MODEL_OVERRIDE_NUMBER_FIELDS, overrideValuesFromLayer } from "@/lib/workbench/model-resolution";
import type { AgentProfile, McpServer, ModelProfile, ValidationResult, WorkbenchData } from "@/lib/workbench-types";
import type { ConfigurationVersionDto, GlobalAuditDto, McpToolCallRequest, McpToolDecisionDto, ToolCallResultDto, ToolDefinitionDto } from "@/lib/workbench/contracts";

type SaveState = "idle" | "saving" | "saved" | "error";
const unavailable = (value: number | null) => value === null ? t("common.notProjected") : String(value);
const probeFailure = (result: ValidationResult) => result.errors.length ? result.errors.map(code => errorMessage(code)).join(" | ") : t("api.probeFailedWithoutCode");
const toolName = (value: Record<string, unknown>) => typeof value.name === "string" ? value.name : t("tools.unnamedTool");
const hasMessage = (key: string): key is MessageKey => key in zh;
const fieldLabel = (field: string): string => hasMessage(`models.resolution.field.${field}`) ? t(`models.resolution.field.${field}` as MessageKey) : t("models.resolution.field.unknown", { field });
const resolutionSourceLabel = (source: string): string => hasMessage(`models.resolution.source.${source}`) ? t(`models.resolution.source.${source}` as MessageKey) : source;
const schemaTypeLabel = (type: string): string => hasMessage(`tools.schema.type.${type}`) ? t(`tools.schema.type.${type}` as MessageKey) : type;
const schemaReasonText = (error: Extract<SchemaParseResult, { ok: false }>["error"]): string => {
  switch (error.code) {
    case "missing": return t("tools.schema.reason.missing");
    case "not_object": return t("tools.schema.reason.notObject");
    case "root_type": return t("tools.schema.reason.rootType");
    case "properties": return t("tools.schema.reason.properties");
    case "required": return t("tools.schema.reason.required");
    case "property": return t("tools.schema.reason.property", { name: error.name ?? "" });
    case "type": return t("tools.schema.reason.type", { name: error.name ?? "" });
    case "enum": return t("tools.schema.reason.enum", { name: error.name ?? "" });
    case "items": return t("tools.schema.reason.items", { name: error.name ?? "" });
    case "nested": return t("tools.schema.reason.nested", { name: error.name ?? "" });
  }
};
const schemaMessage = (parsed: SchemaParseResult): string => parsed.ok ? "" : parsed.error.code === "missing" ? t("tools.schema.unavailable") : t("tools.schema.invalid", { reason: schemaReasonText(parsed.error) });
const argumentErrorText = (error: ArgumentBuildError): string => {
  switch (error.code) {
    case "required": return t("tools.schema.requiredMissing", { field: error.field });
    case "invalid_enum": return t("tools.schema.enumInvalid", { field: error.field });
    case "invalid_array": return t("tools.schema.arrayInvalid", { field: error.field });
    case "invalid": return t("tools.schema.invalidValue", { field: error.field, type: schemaTypeLabel(error.type) });
  }
};

/**
 * Configuration resources are revisioned, and the backend serves the history,
 * a rollback to a named revision and a delete that refuses while the resource is
 * still in use. All three are real writes, so the panel offers them and reports
 * the backend's refusal instead of a generic failure.
 */
export interface ConfigLifecycle {
  listVersions: (id: string, signal?: AbortSignal) => Promise<ConfigurationVersionDto[]>;
  deleteProfile: (id: string, revision: number, idempotencyKey: string) => Promise<void>;
  rollbackProfile: (id: string, revision: number, expectedRevision: number, idempotencyKey: string) => Promise<unknown>;
  reload: () => Promise<void>;
}
function LifecyclePanel({ kind, id, revision, lifecycle }: { kind: string; id: string; revision: number; lifecycle: ConfigLifecycle }) {
  const [versions, setVersions] = useState<ConfigurationVersionDto[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [done, setDone] = useState("");
  const actionKeys = useRef<Record<string, string>>({});
  const canAct = Boolean(id) && id !== "new";
  const load = async () => { setError(null); try { setVersions(await lifecycle.listVersions(id)); } catch (cause) { setError(cause); } };
  const rollback = async (target: number) => {
    setBusy(true); setError(null); setDone("");
    try { await lifecycle.rollbackProfile(id, target, revision, crypto.randomUUID()); setDone(t("config.lifecycle.rolledBack", { kind, revision: target })); await lifecycle.reload(); await load(); }
    catch (cause) { setError(cause); }
    finally { setBusy(false); }
  };
  const remove = async () => {
    setBusy(true); setError(null); setDone("");
    const key = actionKeys.current[`delete:${id}`] ?? crypto.randomUUID();
    actionKeys.current[`delete:${id}`] = key;
    try { await lifecycle.deleteProfile(id, revision, key); delete actionKeys.current[`delete:${id}`]; setDone(t("config.lifecycle.deleted", { kind, id })); await lifecycle.reload(); }
    catch (cause) { setError(cause); }
    finally { setBusy(false); }
  };
  return (
    <div className="lifecycle-panel">
      <div className="section-heading"><div><h3>{t("config.lifecycle.title")}</h3><p>{t("config.lifecycle.description")}</p></div><Button variant="outline" size="sm" disabled={!canAct} onClick={() => void load()}><History size={14} />{t("config.lifecycle.load")}</Button></div>
      {error !== null && <ErrorNotice error={error} />}
      {done && <Notice tone="success">{done}</Notice>}
      {versions && (
        <table className="data-table"><thead><tr><th>{t("config.lifecycle.col.revision")}</th><th>{t("config.lifecycle.col.created")}</th><th>{t("config.lifecycle.col.validated")}</th><th /></tr></thead>
          <tbody>{versions.map(version => <tr key={version.revision}><td><strong>{version.revision}</strong>{version.revision === revision && <span className="table-secondary">{t("config.lifecycle.current")}</span>}</td><td>{dateLabel(version.created_at)}</td><td>{Object.keys(version.validation).length ? t("common.yes") : t("common.no")}</td><td><Button size="sm" variant="ghost" disabled={busy || version.revision === revision} onClick={() => void rollback(version.revision)}>{t("config.lifecycle.rollback")}</Button></td></tr>)}</tbody>
        </table>
      )}
      <div className="panel-actions"><Button variant="outline" size="sm" disabled={!canAct || busy} onClick={() => void remove()}><Trash2 size={14} />{t("config.lifecycle.delete", { kind })}</Button></div>
    </div>
  );
}

/**
 * The tool catalog: native actions from the checksum-locked Cobble catalog and
 * MCP tools discovered for review. Authority comes from the backend's
 * `execution_allowed` and `allowlist_status`, so a discovered MCP tool is shown
 * as reviewable-but-not-executable rather than looking callable, and observed
 * ToolRun counts stay separate from the catalog's declarations.
 */
export function ToolsView({ data, listToolDefinitions, getMcpTool, decideMcpTool, callMcpTool, getGlobalAudit, focusRunId, onClearFocus, onChanged, embedded = false }: {
  data: WorkbenchData;
  listToolDefinitions: (signal?: AbortSignal) => Promise<ToolDefinitionDto[]>;
  getMcpTool: (definitionId: string, signal?: AbortSignal) => Promise<McpToolDecisionDto>;
  decideMcpTool: (definitionId: string, decision: "approved" | "rejected", reason: string, etag: string, idempotencyKey: string) => Promise<McpToolDecisionDto>;
  callMcpTool: (request: McpToolCallRequest, idempotencyKey: string) => Promise<ToolCallResultDto>;
  getGlobalAudit: (signal?: AbortSignal) => Promise<GlobalAuditDto>;
  focusRunId: string; onClearFocus: () => void; onChanged: () => Promise<void>;
  embedded?: boolean;
}) {
  const [definitions, setDefinitions] = useState<ToolDefinitionDto[] | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [source, setSource] = useState("all");
  const [review, setReview] = useState("all");
  const [busy, setBusy] = useState("");
  const [decisionError, setDecisionError] = useState<unknown>(null);
  const [decisionDone, setDecisionDone] = useState("");
  const [rejectReason, setRejectReason] = useState("");
  const decisionKeys = useRef<Record<string, string>>({});
  const [audit, setAudit] = useState<GlobalAuditDto | null>(null);
  const [auditError, setAuditError] = useState<unknown>(null);
  const [caseId, setCaseId] = useState(data.cases[0]?.id ?? "");
  const [targetId, setTargetId] = useState("");
  const [argsText, setArgsText] = useState("{}");
  const [argMode, setArgMode] = useState<"table" | "raw">("raw");
  const [schemaValues, setSchemaValues] = useState<ArgumentValues>({});
  const [schemaErrors, setSchemaErrors] = useState<ArgumentBuildError[]>([]);
  const [execBusy, setExecBusy] = useState(false);
  const [execError, setExecError] = useState<unknown>(null);
  const [execResult, setExecResult] = useState<ToolCallResultDto | null>(null);
  const [execKey, setExecKey] = useState("");
  const load = async (signal?: AbortSignal) => { try { setDefinitions(await listToolDefinitions(signal)); setError(null); } catch (cause) { if (!signal?.aborted) setError(cause); } };
  const loadAudit = async (signal?: AbortSignal) => { try { setAudit(await getGlobalAudit(signal)); setAuditError(null); } catch (cause) { if (!signal?.aborted) setAuditError(cause); } };
  useEffect(() => { const controller = new AbortController(); void load(controller.signal); void loadAudit(controller.signal); return () => controller.abort(); }, [listToolDefinitions, getGlobalAudit]);
  const catalog = definitions ?? [];
  const rows = catalog.filter(item => (source === "all" || item.source === source) && (review === "all" || item.allowlist_status === review));
  const executable = catalog.filter(item => item.execution_allowed).length;
  const pending = catalog.filter(item => item.allowlist_status === "pending").length;
  const approved = catalog.filter(item => item.source === "mcp" && item.allowlist_status === "approved" && item.execution_allowed);
  const target = approved.find(item => item.id === targetId) ?? approved[0];
  const focused = data.toolRuns.find(run => run.id === focusRunId);
  const schemaParsed = useMemo(() => parseJsonSchema(target?.input_schema ?? null), [target?.id, target?.input_schema]);
  const builtArguments = useMemo(() => schemaParsed.ok ? buildArgumentsFromSchema(schemaParsed.fields, schemaValues) : null, [schemaParsed, schemaValues]);
  useEffect(() => {
    const parsed = parseJsonSchema(target?.input_schema ?? null);
    setArgMode(parsed.ok ? "table" : "raw");
    setSchemaValues(parsed.ok ? initialArgumentValues(parsed.fields) : {});
    setSchemaErrors([]);
    setExecError(null);
    setExecResult(null);
    setExecKey("");
    setArgsText("{}");
  }, [target?.id]);
  /**
   * A decision reads the definition first and sends its etag verbatim as
   * `If-Match`: the token pins the decision to the schema the reviewer actually
   * saw, and a rediscovery that changed it makes the token stale instead of
   * silently approving different arguments.
   */
  const decide = async (item: ToolDefinitionDto, decision: "approved" | "rejected") => {
    setDecisionError(null); setDecisionDone(""); setBusy(`${item.id}:${decision}`);
    const keyId = `${item.id}:${decision}`;
    const key = decisionKeys.current[keyId] ?? newIdempotencyKey();
    decisionKeys.current[keyId] = key;
    try {
      if (decision === "rejected" && !rejectReason.trim()) throw new Error(t("tools.rejectionNeedsReason"));
      const current = await getMcpTool(item.id);
      const result = await decideMcpTool(item.id, decision, rejectReason.trim(), current.etag, key);
      delete decisionKeys.current[keyId];
      setRejectReason("");
      // Refresh before announcing the result: the notice means the row on screen
      // already shows core's new allowlist state, not that a request returned.
      await load(); await loadAudit(); await onChanged();
      setDecisionDone(t("tools.decisionRecorded", { name: item.name, decision: enumLabel(decision), changed: String(result.changed), etag: result.etag }));
    } catch (cause) { setDecisionError(cause); }
    finally { setBusy(""); }
  };
  /**
   * Execution is core's. The table (when the tool declares a parseable schema)
   * converts typed values back to JSON; the raw editor stays available. A malformed
   * body is refused locally and never sent.
   */
  const execute = async (item: ToolDefinitionDto) => {
    setExecError(null); setExecResult(null); setSchemaErrors([]);
    if (!caseId) { setExecError(new Error(t("tools.executionNeedsCase"))); return; }
    let parsed: Record<string, unknown>;
    if (argMode === "table" && schemaParsed.ok) {
      const built = buildArgumentsFromSchema(schemaParsed.fields, schemaValues);
      if (!built.ok) { setSchemaErrors(built.errors); return; }
      parsed = built.value;
    } else {
      try {
        const value = JSON.parse(argsText) as unknown;
        if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("not an object");
        parsed = value as Record<string, unknown>;
      } catch { setExecError(new Error(t("tools.argumentsMustBeObject"))); return; }
    }
    const key = execKey || newIdempotencyKey();
    setExecKey(key);
    setExecBusy(true);
    try {
      setExecResult(await callMcpTool({ case_id: caseId, definition_id: item.id, tool_name: item.name, arguments: parsed }, key));
      setExecKey("");
      await onChanged();
    } catch (cause) { setExecError(cause); }
    finally { setExecBusy(false); }
  };
  const switchToRaw = () => {
    if (builtArguments?.ok) setArgsText(JSON.stringify(builtArguments.value, null, 2));
    setArgMode("raw");
    setExecKey("");
  };
  const switchToTable = () => {
    setArgMode("table");
    setExecKey("");
  };
  const catalogSchemaSummary = (item: ToolDefinitionDto) => {
    const parsed = parseJsonSchema(item.input_schema ?? null);
    if (parsed.ok) return t("tools.schema.summary", { count: parsed.fields.length });
    return parsed.error.code === "missing" ? t("tools.schema.notProvided") : t("tools.schema.invalidSchema");
  };
  return (
    <div className={embedded ? "agent-admin-embedded" : "page"} data-testid={embedded ? "tools-legacy-section" : undefined}>
      {!embedded && <PageHeader testId="page-tools" title={t("tools.title")} description={t("tools.description")} />}
      {embedded && <p className="muted-copy">{t("tools.legacyHint")}</p>}
      {error !== null && <ErrorNotice error={error} retry={() => void load()} />}
      <div className="config-summary">
        <div><strong>{definitions === null ? t("tools.loading") : catalog.length}</strong><span>{t("tools.catalogDefinitions")}</span></div>
        <div><strong>{definitions === null ? t("tools.loading") : executable}</strong><span>{t("tools.executionAllowed")}</span></div>
        <div><strong>{definitions === null ? t("tools.loading") : pending}</strong><span>{t("tools.awaitingReview")}</span></div>
        <div><strong>{data.toolRuns.length}</strong><span>{t("tools.observedRuns")}</span></div>
      </div>
      <Notice>{t("tools.notice")}</Notice>
      {decisionError !== null && <ErrorNotice error={decisionError} />}
      {decisionDone && <Notice tone="success">{decisionDone}</Notice>}
      <div className="table-toolbar">
        <div className="segmented-control">{["all", "native", "mcp"].map(v => <button className={source === v ? "active" : ""} key={v} data-testid={`tools-source-${v}`} onClick={() => setSource(v)}>{v === "all" ? t("tools.allSources") : enumLabel(v)}</button>)}</div>
        <select data-testid="tools-review-filter" aria-label={t("tools.filterAria")} value={review} onChange={e => setReview(e.target.value)}><option value="all">{t("tools.allAllowlistStates")}</option>{["pending", "approved", "rejected"].map(v => <option key={v} value={v}>{enumLabel(v)}</option>)}</select>
        <input data-testid="tools-reject-reason" aria-label={t("tools.rejectReasonAria")} className="reject-reason" placeholder={t("tools.rejectReasonPlaceholder")} value={rejectReason} onChange={e => setRejectReason(e.target.value)} />
        <span className="toolbar-count">{t("tools.definitionsCount", { count: rows.length })}</span>
      </div>
      <div className="data-table-wrap">
        <table className="data-table">
          <thead><tr><th>{t("tools.col.tool")}</th><th>{t("tools.col.source")}</th><th>{t("tools.col.namespace")}</th><th>{t("tools.col.risk")}</th><th>{t("tools.col.allowlist")}</th><th>{t("tools.col.execution")}</th><th>{t("tools.col.timeout")}</th><th>{t("tools.col.schema")}</th><th>{t("tools.col.review")}</th></tr></thead>
          <tbody>
            {rows.map(item => (
              <tr key={item.id} data-testid={`tool-row-${item.id}`}>
                <td><strong>{item.name}</strong><span className="table-secondary">{item.description}</span></td>
                <td><Badge>{enumLabel(item.source)}</Badge>{item.server_id && <span className="table-secondary">{item.server_id}</span>}</td>
                <td>{item.namespace}<span className="table-secondary">{item.category}</span></td>
                <td><Status value={item.risk} /></td>
                <td><Status value={item.allowlist_status} /></td>
                <td>{item.execution_allowed ? t("tools.coreAllows") : t("tools.notExecutable")}{item.writer ? ` · ${t("tools.writer")}` : ""}{item.idempotent === false ? ` · ${t("tools.notIdempotent")}` : ""}</td>
                <td>{item.timeout_ms === null ? t("tools.notDeclared") : t("common.milliseconds", { value: item.timeout_ms })}</td>
                <td><span data-testid={`tool-schema-summary-${item.id}`}>{catalogSchemaSummary(item)}</span>{item.schema_sha256 && <span className="table-secondary"><code>{item.schema_sha256.slice(0, 12)}…</code></span>}</td>
                <td className="row-actions">
                  {item.source !== "mcp" ? t("tools.nativeAllowlist") : item.allowlist_status === "pending" ? (
                    <>
                      <Button data-testid={`tool-approve-${item.id}`} size="sm" variant="ghost" disabled={Boolean(busy)} onClick={() => void decide(item, "approved")}><ThumbsUp size={14} />{t("tools.approve")}</Button>
                      <Button data-testid={`tool-reject-${item.id}`} size="sm" variant="ghost" disabled={Boolean(busy)} onClick={() => void decide(item, "rejected")}><ThumbsDown size={14} />{t("tools.reject")}</Button>
                    </>
                  ) : item.allowlist_status === "approved" ? <span className="table-secondary">{t("tools.approvedByText", { by: item.approved_by ? t("tools.approvedBySuffix", { name: item.approved_by }) : "" })}</span> : <span className="table-secondary">{t("tools.rejectedReason", { reason: item.rejection_reason ?? t("tools.noReasonRecorded") })}</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {definitions !== null && rows.length === 0 && <Empty title={t("tools.noMatch")} detail={t("tools.noMatchDetail")} />}
      </div>
      <section className="panel">
        <h3>{t("tools.executeTitle")}</h3>
        <p>{t("tools.executeDescription")}</p>
        {approved.length === 0 ? <Empty title={t("tools.noExecutable")} detail={t("tools.noExecutableDetail")} /> : (
          <>
            <div className="form-grid">
              <Field label={t("tools.field.case")}><select data-testid="tools-execute-case" aria-label={t("tools.executionCaseAria")} value={caseId} onChange={e => { setCaseId(e.target.value); setExecKey(""); }}>{data.cases.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></Field>
              <Field label={t("tools.field.approvedTool")}><select data-testid="tools-execute-target" aria-label={t("tools.approvedToolAria")} value={target?.id ?? ""} onChange={e => { setTargetId(e.target.value); setExecKey(""); }}>{approved.map(item => <option key={item.id} value={item.id}>{item.name} · {item.server_id ?? "MCP"}</option>)}</select></Field>
            </div>
            {target && (
              <>
                <div className="panel-actions">
                  <Button data-testid="tools-args-mode-table" size="sm" variant={argMode === "table" ? "default" : "outline"} disabled={!schemaParsed.ok} onClick={switchToTable}>{t("tools.schema.title")}</Button>
                  <Button data-testid="tools-args-mode-raw" size="sm" variant={argMode === "raw" ? "default" : "outline"} onClick={switchToRaw}>{t("tools.schema.raw")}</Button>
                </div>
                {!schemaParsed.ok && <Notice testId="tool-schema-unavailable">{schemaMessage(schemaParsed)}</Notice>}
                {argMode === "table" && schemaParsed.ok && (
                  <div className="schema-table-wrap" data-testid="tool-args-table">
                    <p className="muted-copy">{t("tools.schema.description")}</p>
                    {schemaParsed.fields.length === 0 ? <p className="muted-copy">{t("tools.schema.notProvided")}</p> : (
                      <table className="data-table">
                        <thead><tr><th>{t("tools.schema.column.name")}</th><th>{t("tools.schema.column.type")}</th><th>{t("tools.schema.column.required")}</th><th>{t("tools.schema.column.default")}</th><th>{t("tools.schema.column.description")}</th><th>{t("tools.schema.column.value")}</th></tr></thead>
                        <tbody>
                          {schemaParsed.fields.map(field => {
                            const value = schemaValues[field.path];
                            const text = value === undefined || value === null ? "" : Array.isArray(value) ? JSON.stringify(value) : String(value);
                            const update = (next: string) => { setSchemaValues(current => ({ ...current, [field.path]: next })); setSchemaErrors([]); setExecKey(""); };
                            return (
                              <tr key={field.path}>
                                <td><code>{field.path}</code></td>
                                <td>{schemaTypeLabel(field.type)}</td>
                                <td>{field.required ? t("tools.schema.required") : t("tools.schema.optional")}</td>
                                <td>{field.hasDefault ? <code>{JSON.stringify(field.defaultValue)}</code> : t("tools.schema.notProvided")}</td>
                                <td>{field.description || t("tools.schema.notProvided")}</td>
                                <td>
                                  {field.type === "enum" ? (
                                    <select data-testid={`tool-args-field-${field.path}`} value={text} onChange={event => update(event.target.value)}>
                                      <option value="">{field.required ? t("tools.schema.required") : t("tools.schema.optional")}</option>
                                      {(field.enumValues ?? []).map(option => <option key={String(option)} value={String(option)}>{String(option)}</option>)}
                                    </select>
                                  ) : field.type === "boolean" ? (
                                    <select data-testid={`tool-args-field-${field.path}`} value={text} onChange={event => update(event.target.value)}>
                                      <option value="">{field.required ? t("tools.schema.required") : t("tools.schema.optional")}</option>
                                      <option value="true">{t("common.yes")}</option>
                                      <option value="false">{t("common.no")}</option>
                                    </select>
                                  ) : (
                                    <input data-testid={`tool-args-field-${field.path}`} value={text} onChange={event => update(event.target.value)} placeholder={field.type === "array" ? "[]" : ""} />
                                  )}
                                </td>
                              </tr>
                            );
                          })}
                        </tbody>
                      </table>
                    )}
                    {schemaErrors.length > 0 && <Notice tone="error" testId="tool-schema-errors">{schemaErrors.map(argumentErrorText).join(" ")}</Notice>}
                    <details>
                      <summary>{t("tools.schema.rawHint")}</summary>
                      <pre data-testid="tool-args-preview">{builtArguments?.ok ? JSON.stringify(builtArguments.value, null, 2) : t("tools.schema.notProvided")}</pre>
                    </details>
                    {target.input_schema && <details><summary>{t("tools.schema.preview")}</summary><pre data-testid="tool-schema-preview">{JSON.stringify(target.input_schema, null, 2)}</pre></details>}
                  </div>
                )}
                {argMode === "raw" && (
                  <div className="full-field">
                    <Field label={t("tools.field.arguments")} hint={t("tools.field.argumentsHint")}><textarea data-testid="tool-args-raw" aria-label={t("tools.argumentsAria")} rows={4} value={argsText} onChange={e => { setArgsText(e.target.value); setExecKey(""); }} /></Field>
                    {target.input_schema && <details><summary>{t("tools.schema.preview")}</summary><pre data-testid="tool-schema-preview">{JSON.stringify(target.input_schema, null, 2)}</pre></details>}
                  </div>
                )}
                <div className="panel-actions"><Button data-testid="tool-execute" disabled={execBusy || !target} onClick={() => target && void execute(target)}>{execBusy ? t("tools.executing") : t("tools.execute")}</Button></div>
              </>
            )}
          </>
        )}
        {execError !== null && <ErrorNotice error={execError} />}
        {execResult && (
          <div className="execution-result" data-testid="tool-result">
            <Notice tone={execResult.ok ? "success" : "error"}><strong>{t("tools.coreAnswered", { status: enumLabel(execResult.status), ok: String(execResult.ok), runId: execResult.run_id })}</strong> {execResult.summary}</Notice>
            <table className="data-table"><tbody>
              <tr><th>{t("tools.resultSize")}</th><td>{t("tools.bytes", { count: execResult.original_size })}</td></tr>
              <tr><th>{t("tools.truncated")}</th><td>{execResult.truncated ? t("tools.truncatedYes") : t("tools.truncatedNo")}</td></tr>
              <tr><th>{t("tools.preview")}</th><td>{execResult.preview.length ? <pre className="result-preview">{execResult.preview.join("\n")}</pre> : t("tools.noPreview")}</td></tr>
              <tr><th>{t("tools.usage")}</th><td><code>{jsonText(execResult.usage)}</code></td></tr>
              <tr><th>{t("tools.failure")}</th><td>{execResult.error ? failureText(execResult.error) : t("common.none")}</td></tr>
              <tr><th>{t("tools.arguments")}</th><td><code>{argsText.length > 400 ? `${argsText.slice(0, 400)}…` : argsText}</code></td></tr>
            </tbody></table>
          </div>
        )}
      </section>
      <section className="panel">
        <h3>{t("tools.globalAudit")} <Badge>{audit?.verification.event_count ?? 0}</Badge></h3>
        <p>{t("tools.globalAuditDescription")}</p>
        {auditError !== null ? <ErrorNotice error={auditError} retry={() => void loadAudit()} /> : audit && (
          <>
            <Notice tone={audit.verification.ok ? "success" : "error"}>{audit.verification.ok ? t("tools.chainVerified", { count: audit.verification.event_count, seq: audit.verification.last_seq }) : t("tools.chainFailed", { seq: audit.verification.first_bad_seq ?? t("common.unknown"), reason: audit.verification.reason ?? t("tools.noReasonReported") })}</Notice>
            {audit.events.length === 0 ? <p>{t("tools.noGlobalEvents")}</p> : (
              <div className="data-table-wrap"><table className="data-table"><thead><tr><th>{t("tools.col.seq")}</th><th>{t("tools.col.kind")}</th><th>{t("tools.col.actor")}</th><th>{t("tools.col.recorded")}</th><th>{t("tools.col.hash")}</th></tr></thead>
                <tbody>{audit.events.slice(-10).reverse().map(event => <tr key={event.id}><td>{event.seq}</td><td><strong>{event.kind}</strong></td><td>{event.actor}</td><td>{dateLabel(event.created_at)}</td><td><code>{event.event_hash.slice(0, 12)}…</code></td></tr>)}</tbody>
              </table></div>
            )}
          </>
        )}
      </section>
      <section className="panel">
        <h3>{t("tools.observedRunsTitle")} <Badge>{data.toolRuns.length}</Badge></h3>
        <p>{t("tools.observedDescription")}</p>
        {focusRunId && <div className="focused-run"><Notice>{focused ? t("tools.showingRun", { id: focusRunId, tool: focused.tool, status: enumLabel(focused.status) }) : t("tools.runMissing", { id: focusRunId })}</Notice><Button size="sm" variant="outline" onClick={onClearFocus}>{t("tools.showAllRuns")}</Button></div>}
        {data.toolRuns.length === 0 ? <Empty title={t("tools.noObservedRuns")} detail={t("tools.noObservedRunsDetail")} /> : (
          <div className="data-table-wrap"><table className="data-table"><thead><tr><th>{t("tools.col.run")}</th><th>{t("tools.col.tool2")}</th><th>{t("tools.col.action")}</th><th>{t("tools.col.status")}</th><th>{t("tools.col.elapsed")}</th><th>{t("tools.col.request")}</th><th>{t("tools.col.summary")}</th></tr></thead>
            <tbody>{data.toolRuns.filter(run => !focusRunId || run.id === focusRunId).map(run => <tr key={run.id} data-testid={`tool-run-row-${run.id}`} className={run.id === focusRunId ? "selected" : ""}><td><code>{run.id}</code></td><td>{run.tool}</td><td>{run.action}</td><td><Status value={run.status} /></td><td>{run.elapsedMs === null ? t("common.notProjected") : t("common.milliseconds", { value: run.elapsedMs })}</td><td><code>{run.requestSha.slice(0, 12)}…</code></td><td>{run.summary || run.error || t("tools.noSummary")}{run.truncated ? t("tools.truncatedSuffix") : ""}</td></tr>)}</tbody>
          </table></div>
        )}
      </section>
    </div>
  );
}

const OVERRIDE_TEXT_FIELDS = ["provider", "base_url", "model", "proxy"] as const;
const OVERRIDE_NUMBER_FIELDS = MODEL_OVERRIDE_NUMBER_FIELDS;
const OVERRIDE_SELECT_FIELDS: Array<{ key: string; options: string[] }> = [
  { key: "format", options: ["openai", "anthropic", "openai-responses"] },
  { key: "reasoning_effort", options: ["low", "medium", "high"] },
  { key: "thinking_type", options: ["enabled", "disabled"] },
];
const RESOLUTION_LAYERS = ["session_override", "task_override", "agent_override", "agent_profile", "project_default", "global_default"] as const;

/**
 * Layered model resolution (Phase 5 2D): shows each layer's partial override,
 * the final effective value and the layer each field came from, and edits the
 * task/session override plus the project default through the real routes.
 */
function ModelResolutionPanel({ data, lifecycle, resolveModel, saveProjectDefault, saveTaskOverride, clearTaskOverride, saveSessionOverride, clearSessionOverride, onCreateGlobal }: {
  data: WorkbenchData;
  lifecycle: ConfigLifecycle;
  resolveModel: (params: ModelResolutionQuery, signal?: AbortSignal) => Promise<ModelResolutionDto>;
  saveProjectDefault: (projectId: string, modelProfileId: string | null, revision: number, idempotencyKey?: string) => Promise<unknown>;
  saveTaskOverride: (taskId: string, overrides: ModelOverrideFields, idempotencyKey?: string) => Promise<unknown>;
  clearTaskOverride: (taskId: string, idempotencyKey?: string) => Promise<unknown>;
  saveSessionOverride: (sessionId: string, overrides: ModelOverrideFields, idempotencyKey?: string) => Promise<unknown>;
  clearSessionOverride: (sessionId: string, idempotencyKey?: string) => Promise<unknown>;
  onCreateGlobal: () => void;
}) {
  // Start on the global scope: the BFF project list can include legacy
  // placeholders that core's resolution endpoint does not know. The operator
  // selects a concrete core-backed project explicitly.
  const [projectId, setProjectId] = useState("");
  const [taskId, setTaskId] = useState("");
  const [sessionId, setSessionId] = useState("");
  const [agentId, setAgentId] = useState("");
  const [resolution, setResolution] = useState<ModelResolutionDto | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [ticket, setTicket] = useState(0);
  const [projectChoice, setProjectChoice] = useState("");
  const [projectKey, setProjectKey] = useState("");
  const [projectError, setProjectError] = useState<unknown>(null);
  const [projectDone, setProjectDone] = useState("");
  const [overrideValues, setOverrideValues] = useState<Record<string, string>>({});
  const [overrideKey, setOverrideKey] = useState("");
  const [overrideBusy, setOverrideBusy] = useState(false);
  const [overrideError, setOverrideError] = useState<unknown>(null);
  const [overrideDone, setOverrideDone] = useState("");
  const project = data.projects.find(item => item.id === projectId);
  const tasks = data.tasks.filter(task => !project || task.projectId === project.id);
  const sessions = data.sessions.filter(session => !project || session.projectId === project.id);
  const selectedTask = tasks.find(task => task.id === taskId);
  const selectedSession = sessions.find(session => session.id === sessionId);
  const params: ModelResolutionQuery = {};
  if (projectId) params.project_id = projectId;
  if (taskId) params.task_id = taskId;
  if (sessionId) params.session_id = sessionId;
  if (agentId) params.agent_profile_id = agentId;
  const paramsKey = `${params.project_id ?? ""}|${params.task_id ?? ""}|${params.session_id ?? ""}|${params.agent_profile_id ?? ""}|${ticket}`;
  const modelCount = data.models.length;
  const hasDefaultModel = data.models.some(model => model.isDefault);
  useEffect(() => {
    // Without any profile/default the resolution route correctly answers
    // model.default_missing; avoid a pointless failing request and show the
    // same "create global default" state locally.
    if (modelCount === 0 || !hasDefaultModel) {
      setLoading(false);
      setResolution(null);
      setError(new WorkbenchApiError("", 404, "model.default_missing", ""));
      return;
    }
    const controller = new AbortController();
    setLoading(true);
    setError(null);
    void resolveModel(params, controller.signal)
      .then(value => { if (!controller.signal.aborted) setResolution(value); })
      .catch(cause => { if (!controller.signal.aborted) { setResolution(null); setError(cause); } })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
    // paramsKey captures the selected scope and the refresh ticket.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [paramsKey, resolveModel, modelCount, hasDefaultModel]);
  useEffect(() => { setProjectChoice(project?.defaultModelId ?? ""); setProjectKey(""); }, [project?.id, project?.defaultModelId]);
  const overrideScope: "task" | "session" | null = selectedSession ? "session" : selectedTask ? "task" : null;
  const overrideScopeId = selectedSession?.id ?? selectedTask?.id ?? "";
  useEffect(() => {
    const layer = overrideScope === "session" ? resolution?.layers.session_override : overrideScope === "task" ? resolution?.layers.task_override : undefined;
    setOverrideValues(overrideValuesFromLayer(layer));
    setOverrideKey("");
    setOverrideError(null);
  }, [resolution, overrideScope, overrideScopeId]);
  const effectiveEntries = resolution ? Object.keys(resolution.effective).sort((left, right) => {
    const order = ["profile_id", "provider", "format", "base_url", "model", "context_window", "max_tokens", "reasoning_effort", "thinking_type", "request_timeout_seconds", "idle_timeout_seconds", "max_retries", "rate_limit_per_minute", "rate_per_second", "proxy"];
    const leftIndex = order.indexOf(left);
    const rightIndex = order.indexOf(right);
    return (leftIndex < 0 ? order.length : leftIndex) - (rightIndex < 0 ? order.length : rightIndex) || left.localeCompare(right);
  }) : [];
  const saveProjectDefaultChoice = async () => {
    if (!project) return;
    setProjectError(null); setProjectDone(""); setLoading(true);
    const key = projectKey || crypto.randomUUID();
    setProjectKey(key);
    try {
      await saveProjectDefault(project.id, projectChoice || null, project.revision, key);
      setProjectKey("");
      setProjectDone(t("models.resolution.projectDefaultSaved"));
      setTicket(value => value + 1);
      await lifecycle.reload();
    } catch (cause) { setProjectError(cause); }
    finally { setLoading(false); }
  };
  const buildOverride = (): ModelOverrideFields | null => {
    const built = buildModelOverridePayload(overrideValues);
    if (built.ok) return built.overrides;
    setOverrideError(new Error(built.error.code === "empty"
      ? t("models.resolution.overrideEmpty")
      : t("models.resolution.invalidNumber", { field: fieldLabel(built.error.field) })));
    return null;
  };
  const saveOverride = async () => {
    if (!overrideScope || !overrideScopeId) { setOverrideError(new Error(t("models.resolution.noScope"))); return; }
    setOverrideError(null); setOverrideDone("");
    const overrides = buildOverride();
    if (!overrides) return;
    setOverrideBusy(true);
    const key = overrideKey || crypto.randomUUID();
    setOverrideKey(key);
    try {
      if (overrideScope === "session") await saveSessionOverride(overrideScopeId, overrides, key);
      else await saveTaskOverride(overrideScopeId, overrides, key);
      setOverrideKey("");
      setOverrideDone(t("models.resolution.overrideSaved"));
      setTicket(value => value + 1);
    } catch (cause) { setOverrideError(cause); }
    finally { setOverrideBusy(false); }
  };
  const clearOverride = async () => {
    if (!overrideScope || !overrideScopeId) return;
    setOverrideError(null); setOverrideDone(""); setOverrideBusy(true);
    const key = overrideKey || crypto.randomUUID();
    setOverrideKey(key);
    try {
      if (overrideScope === "session") await clearSessionOverride(overrideScopeId, key);
      else await clearTaskOverride(overrideScopeId, key);
      setOverrideKey("");
      setOverrideDone(t("models.resolution.overrideCleared"));
      setTicket(value => value + 1);
    } catch (cause) { setOverrideError(cause); }
    finally { setOverrideBusy(false); }
  };
  const noDefault = errorDetails(error).code === "model.default_missing";
  return (
    <section className="panel" data-testid="model-resolution-panel">
      <div className="section-heading"><div><h3>{t("models.resolution.title")}</h3><p>{t("models.resolution.description")}</p></div><Button data-testid="model-resolution-refresh" variant="outline" size="sm" disabled={loading} onClick={() => setTicket(value => value + 1)}>{loading ? t("models.resolution.loading") : t("models.resolution.load")}</Button></div>
      <div className="form-grid">
        <Field label={t("models.resolution.project")}><select data-testid="resolution-project" value={projectId} onChange={event => { setProjectId(event.target.value); setTaskId(""); setSessionId(""); }}><option value="">{t("models.resolution.unbounded")}</option>{data.projects.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></Field>
        <Field label={t("models.resolution.task")}><select data-testid="resolution-task" value={taskId} onChange={event => { setTaskId(event.target.value); setSessionId(""); }}><option value="">{t("models.resolution.unbounded")}</option>{tasks.map(item => <option key={item.id} value={item.id}>{item.goal}</option>)}</select></Field>
        <Field label={t("models.resolution.session")}><select data-testid="resolution-session" value={sessionId} onChange={event => { setSessionId(event.target.value); }}><option value="">{t("models.resolution.unbounded")}</option>{sessions.map(item => <option key={item.id} value={item.id}>{item.title}</option>)}</select></Field>
        <Field label={t("models.resolution.agent")}><select data-testid="resolution-agent" value={agentId} onChange={event => { setAgentId(event.target.value); }}><option value="">{t("models.resolution.unbounded")}</option>{data.agents.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select></Field>
      </div>
      {!project && <p className="muted-copy">{t("models.resolution.noProject")}</p>}
      {error !== null && <ErrorNotice error={error} retry={() => setTicket(value => value + 1)} />}
      {noDefault && (
        <div className="state-panel" data-testid="model-resolution-no-default">
          <strong>{t("models.resolution.noDefault")}</strong>
          <p className="muted-copy">{t("models.resolution.setGlobalDefaultHint")}</p>
          <Button data-testid="model-resolution-create-global" size="sm" onClick={onCreateGlobal}>{t("models.resolution.createGlobal")}</Button>
        </div>
      )}
      {loading && !resolution && error === null && <p className="muted-copy">{t("models.resolution.loading")}</p>}
      {resolution && (
        <>
          <div data-testid="model-resolution-result">
            <h4>{t("models.resolution.effective")}</h4>
            <div className="data-table-wrap"><table className="data-table">
              <thead><tr><th>{t("models.resolution.field")}</th><th>{t("models.resolution.value")}</th><th>{t("models.resolution.source")}</th></tr></thead>
              <tbody>
                <tr data-testid="resolution-profile-id"><td>{t("models.resolution.profile")}</td><td><code>{resolution.profile_id}</code></td><td>{resolutionSourceLabel(resolution.profile_source)}</td></tr>
                {effectiveEntries.map(field => (
                  <tr key={field} data-testid={`resolution-field-${field}`}>
                    <td>{fieldLabel(field)}</td>
                    <td><code>{typeof resolution.effective[field] === "object" ? JSON.stringify(resolution.effective[field]) : String(resolution.effective[field] ?? t("common.notRecorded"))}</code></td>
                    <td>{resolutionSourceLabel(resolution.source[field] ?? "")}</td>
                  </tr>
                ))}
              </tbody>
            </table></div>
            <h4>{t("models.resolution.layers")}</h4>
            <div className="data-table-wrap"><table className="data-table">
              <thead><tr><th>{t("models.resolution.layer")}</th><th>{t("models.resolution.overrides")}</th></tr></thead>
              <tbody>
                {RESOLUTION_LAYERS.map(layer => {
                  const content = resolution.layers[layer];
                  return (
                    <tr key={layer} data-testid={`resolution-layer-${layer}`}>
                      <td>{resolutionSourceLabel(layer)}</td>
                      <td>{content && Object.keys(content).length > 0 ? <code>{JSON.stringify(content)}</code> : t("models.resolution.emptyLayer")}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table></div>
            <p className="muted-copy">{t("models.resolution.layerNote")}</p>
            <h4>{t("models.resolution.mapping")}</h4>
            <div className="data-table-wrap"><table className="data-table"><tbody>{Object.entries(resolution.mapping).map(([key, value]) => <tr key={key}><th>{key}</th><td><code>{value}</code></td></tr>)}</tbody></table></div>
          </div>
        </>
      )}
      <div data-testid="model-project-default">
        <h4>{t("models.resolution.projectDefaultTitle")}</h4>
        <p className="muted-copy">{t("models.resolution.projectDefaultHint")}</p>
        {project ? (
          <>
            {!project.defaultModelId && <p className="muted-copy" data-testid="project-default-missing">{t("models.resolution.projectDefaultNone")}</p>}
            <div className="form-grid">
              <Field label={t("models.resolution.profile")}><select data-testid="project-default-select" value={projectChoice} onChange={event => { setProjectChoice(event.target.value); setProjectKey(""); }}><option value="">{t("models.resolution.unbounded")}</option>{data.models.map(model => <option key={model.id} value={model.id}>{model.name} · {model.model}</option>)}</select></Field>
            </div>
            <div className="panel-actions"><Button data-testid="project-default-save" size="sm" disabled={loading} onClick={() => void saveProjectDefaultChoice()}>{t("models.resolution.projectDefaultSave")}</Button></div>
          </>
        ) : <p className="muted-copy">{t("models.resolution.noProject")}</p>}
        {projectError !== null && <ErrorNotice error={projectError} />}
        {projectDone && <Notice tone="success">{projectDone}</Notice>}
      </div>
      <div data-testid="model-override-editor">
        <h4>{t("models.resolution.overrideTitle")}</h4>
        <p className="muted-copy">{t("models.resolution.overrideHint")}</p>
        {overrideScope ? (
          <>
            <p className="muted-copy" data-testid="model-override-target">{t("models.resolution.layer")}：{resolutionSourceLabel(overrideScope === "session" ? "session_override" : "task_override")} · <code>{overrideScopeId}</code></p>
            <div className="form-grid">
              <Field label={fieldLabel("model_profile_id")}>
                <select data-testid="override-field-model_profile_id" value={overrideValues.model_profile_id ?? ""} onChange={event => { setOverrideValues(current => ({ ...current, model_profile_id: event.target.value })); setOverrideKey(""); setOverrideError(null); }}>
                  <option value="">{t("models.resolution.unbounded")}</option>
                  {data.models.map(model => <option key={model.id} value={model.id}>{model.name} · {model.model}</option>)}
                </select>
              </Field>
              {OVERRIDE_TEXT_FIELDS.map(key => (
                <Field key={key} label={fieldLabel(key)}><input data-testid={`override-field-${key}`} value={overrideValues[key] ?? ""} onChange={event => { setOverrideValues(current => ({ ...current, [key]: event.target.value })); setOverrideKey(""); setOverrideError(null); }} /></Field>
              ))}
              {OVERRIDE_NUMBER_FIELDS.map(key => (
                <Field key={key} label={fieldLabel(key)}><input data-testid={`override-field-${key}`} type="number" value={overrideValues[key] ?? ""} onChange={event => { setOverrideValues(current => ({ ...current, [key]: event.target.value })); setOverrideKey(""); setOverrideError(null); }} /></Field>
              ))}
              {OVERRIDE_SELECT_FIELDS.map(field => (
                <Field key={field.key} label={fieldLabel(field.key)}>
                  <select data-testid={`override-field-${field.key}`} value={overrideValues[field.key] ?? ""} onChange={event => { setOverrideValues(current => ({ ...current, [field.key]: event.target.value })); setOverrideKey(""); setOverrideError(null); }}>
                    <option value="">{t("models.resolution.unbounded")}</option>
                    {field.options.map(option => <option key={option} value={option}>{enumLabel(option)}</option>)}
                  </select>
                </Field>
              ))}
            </div>
            <div className="panel-actions">
              <Button data-testid="model-override-save" size="sm" disabled={overrideBusy} onClick={() => void saveOverride()}>{t("models.resolution.saveOverride")}</Button>
              <Button data-testid="model-override-clear" size="sm" variant="outline" disabled={overrideBusy} onClick={() => void clearOverride()}>{t("models.resolution.clearOverride")}</Button>
            </div>
          </>
        ) : <p className="muted-copy" data-testid="model-override-noscope">{t("models.resolution.noScope")}</p>}
        {overrideError !== null && <ErrorNotice error={overrideError} />}
        {overrideDone && <Notice tone="success">{overrideDone}</Notice>}
      </div>
    </section>
  );
}
export function ModelsView({ data, saveModel, testModel, discoverModels, lifecycle, resolveModel, saveProjectDefault, saveTaskOverride, clearTaskOverride, saveSessionOverride, clearSessionOverride }: {
  data: WorkbenchData;
  saveModel: (m: ModelProfile, k?: string, requestKey?: string) => Promise<{ id: string }>;
  testModel: (id: string) => Promise<ValidationResult>;
  discoverModels: (id: string) => Promise<string[]>;
  lifecycle: ConfigLifecycle;
  resolveModel: (params: ModelResolutionQuery, signal?: AbortSignal) => Promise<ModelResolutionDto>;
  saveProjectDefault: (projectId: string, modelProfileId: string | null, revision: number, idempotencyKey?: string) => Promise<unknown>;
  saveTaskOverride: (taskId: string, overrides: ModelOverrideFields, idempotencyKey?: string) => Promise<unknown>;
  clearTaskOverride: (taskId: string, idempotencyKey?: string) => Promise<unknown>;
  saveSessionOverride: (sessionId: string, overrides: ModelOverrideFields, idempotencyKey?: string) => Promise<unknown>;
  clearSessionOverride: (sessionId: string, idempotencyKey?: string) => Promise<unknown>;
}) {
  const [id, setId] = useState(data.models[0]?.id ?? "");
  const selected = data.models.find(m => m.id === id) ?? data.models[0];
  const [draft, setDraft] = useState(selected);
  const [key, setKey] = useState("");
  const [state, setState] = useState<SaveState>("idle");
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [saveKey, setSaveKey] = useState(newIdempotencyKey);
  const [discovered, setDiscovered] = useState<string[]>([]);
  const [discovering, setDiscovering] = useState(false);
  const [discoveryError, setDiscoveryError] = useState<unknown>(null);
  const create = () => {
    setDiscovered([]); setDiscoveryError(null);
    setDraft({ id: "new", name: t("models.newProfileName"), provider: "openai-compatible", format: "openai", baseUrl: "", model: "", credentialHint: t("models.noCredential"), contextWindow: 32768, maxTokens: 4096, reasoning: "medium", thinkingType: "enabled", requestTimeout: 600, timeout: 60, retries: 2, rateLimit: null, ratePerSecond: null, proxy: "", scope: "global", projectId: "", isDefault: false, enabled: true, revision: 0, status: "unknown" });
  };
  const lastModelId = useRef<string>("");
  useEffect(() => {
    const changed = lastModelId.current !== selected?.id;
    lastModelId.current = selected?.id ?? "";
    setDraft(selected);
    if (changed) {
      setKey(""); setState(current => current === "saved" ? current : "idle"); setTestResult(""); setDiscovered([]); setDiscoveryError(null); setError(null); setSaveKey(newIdempotencyKey());
    }
  }, [selected]);
  if (!draft) {
    return (
      <div className="page">
        <PageHeader testId="page-models" title={t("models.title")} description={t("models.description")} action={<Button data-testid="model-create" onClick={create}><CirclePlus size={15} />{t("models.new")}</Button>} />
        <Notice testId="models-two-stacks"><strong>{t("models.twoStacks.title")}</strong><br />{t("models.twoStacks.description")}</Notice>
        <Empty title={t("models.noProfiles")} detail={t("models.noProfilesDetail")} action={<Button data-testid="model-create-empty" onClick={create}><CirclePlus size={15} />{t("models.create")}</Button>} />
        <ModelResolutionPanel data={data} lifecycle={lifecycle} resolveModel={resolveModel} saveProjectDefault={saveProjectDefault} saveTaskOverride={saveTaskOverride} clearTaskOverride={clearTaskOverride} saveSessionOverride={saveSessionOverride} clearSessionOverride={clearSessionOverride} onCreateGlobal={create} />
      </div>
    );
  }
  const update = <K extends keyof ModelProfile>(k: K, v: ModelProfile[K]) => { setDraft({ ...draft, [k]: v }); setSaveKey(newIdempotencyKey()); };
  const save = async () => {
    setState("saving"); setError(null);
    try { const saved = await saveModel(draft, key || undefined, saveKey); setId(saved.id); setKey(""); setSaveKey(newIdempotencyKey()); setState("saved"); }
    catch (cause) { setError(cause); setState("error"); }
  };
  const discover = async () => {
    if (!draft.revision) return;
    setDiscovering(true); setDiscoveryError(null); setDiscovered([]);
    try { setDiscovered(await discoverModels(draft.id)); }
    catch (cause) { setDiscoveryError(cause); }
    finally { setDiscovering(false); }
  };
  const test = async () => {
    setTesting(true); setTestResult("");
    try {
      const result = await testModel(draft.id);
      if (!result.valid || !result.healthy) { setTestResult(t("models.probeFailed", { reason: probeFailure(result) })); }
      else {
        const details = result.details ?? {};
        const latency = typeof details.latency_ms === "number" ? details.latency_ms : null;
        const reply = typeof details.reply === "string" ? details.reply : "";
        const model = typeof details.model === "string" ? details.model : draft.model;
        const parts = [t("models.probeSucceeded")];
        if (latency !== null) parts.push(reply ? t("models.probeDetails", { latency, model, reply }) : t("models.probeDetailsNoReply", { latency, model }));
        if (details.effective && typeof details.effective === "object") parts.push(t("models.probeEffective", { params: JSON.stringify(details.effective) }));
        setTestResult(parts.join(" "));
      }
      await lifecycle.reload();
    } catch (cause) { setError(cause); }
    finally { setTesting(false); }
  };
  const credentialConfigured = Boolean(draft.credentialHint && !draft.credentialHint.includes(t("models.noCredential")));
  const numberOrNull = (value: string) => value.trim() === "" ? null : Number(value);
  return (
    <div className="page">
      <PageHeader testId="page-models" title={t("models.title")} description={t("models.description")} action={<Button data-testid="model-create" onClick={create}><CirclePlus size={15} />{t("models.new")}</Button>} />
      <Notice testId="models-two-stacks"><strong>{t("models.twoStacks.title")}</strong><br />{t("models.twoStacks.description")}</Notice>
      <Notice testId="models-agent-bridge-note">{t("agent.models.bridgeNote")}</Notice>
      <div className="configuration-layout">
        <aside className="config-list">
          <div className="list-heading">{t("models.profiles")}<Badge>{data.models.length}</Badge></div>
          {data.models.map(m => (
            <button key={m.id} data-testid={`model-row-${m.id}`} className={draft.id === m.id ? "selected" : ""} onClick={() => setId(m.id)}>
              <span className="config-icon">{m.provider.slice(0, 1)}</span>
              <span><strong>{m.name}</strong><small>{m.model}</small></span>
              <span className="config-status">{m.isDefault && <Badge tone="blue">{t("models.defaultBadge")}</Badge>}<Status value={m.status} /></span>
            </button>
          ))}
        </aside>
        <section className="config-editor">
          <div className="editor-heading"><div><h2>{draft.name}</h2><p>{t("models.credentialsWriteOnly")}</p></div><Badge tone="blue">{draft.revision ? t("common.revision", { revision: draft.revision }) : t("common.revisionNew")}</Badge></div>
          <div className="form-grid">
            <Field label={t("models.field.name")}><input data-testid="model-name" value={draft.name} onChange={e => update("name", e.target.value)} /></Field>
            <Field label={t("models.field.provider")}><input data-testid="model-provider" value={draft.provider} onChange={e => update("provider", e.target.value)} /></Field>
            <Field label={t("models.field.format")}><select data-testid="model-format" value={draft.format} onChange={e => update("format", e.target.value as ModelProfile["format"])}><option value="openai">{t("models.format.openai")}</option><option value="anthropic">{t("models.format.anthropic")}</option><option value="openai-responses">{t("models.format.openaiResponses")}</option></select></Field>
            <Field label={t("models.field.baseUrl")}><input data-testid="model-base-url" value={draft.baseUrl} onChange={e => update("baseUrl", e.target.value)} /></Field>
            <Field label={t("models.field.model")}><div className="field-with-action"><input data-testid="model-model" value={draft.model} onChange={e => update("model", e.target.value)} /><Button data-testid="model-discover" variant="outline" size="sm" disabled={!draft.revision || discovering} onClick={() => void discover()}>{discovering ? t("models.discovering") : t("models.discover")}</Button></div></Field>
            {discovered.length > 0 && <Field label={t("models.useDiscovered")}><select data-testid="model-discovered-select" value={draft.model} onChange={e => update("model", e.target.value)}>{discovered.map(item => <option key={item} value={item}>{item}</option>)}</select></Field>}
            <Field label={t("models.field.apiKey")} hint={draft.credentialHint}><input data-testid="model-api-key" type="password" autoComplete="new-password" value={key} onChange={e => { setKey(e.target.value); setSaveKey(newIdempotencyKey()); }} placeholder={credentialConfigured ? t("models.apiKeyPlaceholderConfigured", { hint: draft.credentialHint }) : t("models.apiKeyPlaceholderEmpty")} /></Field>
            <Field label={t("models.field.thinking")}><select data-testid="model-thinking" value={draft.thinkingType} onChange={e => update("thinkingType", e.target.value as ModelProfile["thinkingType"])}><option value="disabled">{t("models.thinking.disabled")}</option><option value="enabled">{t("models.thinking.enabled")}</option></select></Field>
            <Field label={t("models.field.reasoning")}><select data-testid="model-reasoning" value={draft.reasoning} disabled={draft.thinkingType === "disabled"} onChange={e => update("reasoning", e.target.value as ModelProfile["reasoning"])}>{["low", "medium", "high"].map(value => <option key={value} value={value}>{enumLabel(value)}</option>)}</select></Field>
            <Field label={t("models.field.contextWindow")}><input data-testid="model-context-window" type="number" value={draft.contextWindow} onChange={e => update("contextWindow", +e.target.value)} /></Field>
            <Field label={t("models.field.maxTokens")}><input data-testid="model-max-tokens" type="number" value={draft.maxTokens} onChange={e => update("maxTokens", +e.target.value)} /></Field>
            <Field label={t("models.field.requestTimeout")}><input data-testid="model-request-timeout" type="number" min={1} value={draft.requestTimeout} onChange={e => update("requestTimeout", +e.target.value)} /></Field>
            <Field label={t("models.field.idleTimeout")}><input data-testid="model-idle-timeout" type="number" value={draft.timeout} onChange={e => update("timeout", +e.target.value)} /></Field>
            <Field label={t("models.field.retries")}><input data-testid="model-retries" type="number" value={draft.retries} onChange={e => update("retries", +e.target.value)} /></Field>
            <Field label={t("models.field.rateLimit")} hint={t("models.optional")}><input data-testid="model-rate-limit" type="number" min={1} value={draft.rateLimit ?? ""} onChange={e => update("rateLimit", numberOrNull(e.target.value))} /></Field>
            <Field label={t("models.field.ratePerSecond")} hint={t("models.optional")}><input data-testid="model-rate-per-second" type="number" min={1} value={draft.ratePerSecond ?? ""} onChange={e => update("ratePerSecond", numberOrNull(e.target.value))} /></Field>
            <Field label={t("models.field.proxy")} hint={t("models.optional")}><input data-testid="model-proxy" value={draft.proxy} onChange={e => update("proxy", e.target.value)} placeholder="http://127.0.0.1:8080" /></Field>
            <Field label={t("models.field.scope")} hint={draft.revision ? t("models.scopeLocked") : undefined}><select data-testid="model-scope" disabled={Boolean(draft.revision)} value={draft.scope} onChange={e => update("scope", e.target.value as ModelProfile["scope"])}><option value="global">{t("models.scope.global")}</option><option value="project">{t("models.scope.project")}</option></select></Field>
            {draft.scope === "project" && <Field label={t("models.field.projectId")}><input data-testid="model-project-id" disabled={Boolean(draft.revision)} value={draft.projectId} onChange={e => update("projectId", e.target.value)} placeholder="prj_..." /></Field>}
            <div className="full-field"><label className="toggle-label"><input data-testid="model-is-default" type="checkbox" checked={draft.isDefault} onChange={e => update("isDefault", e.target.checked)} />{t("models.isDefault")}</label></div>
          </div>
          {state === "saved" && <Notice tone="success">{t("models.saved")}</Notice>}
          {state === "error" && error !== null && <ErrorNotice error={error} />}
          {testResult && <Notice>{testResult}</Notice>}
          {discoveryError !== null && <ErrorNotice error={discoveryError} />}
          {discovered.length > 0 && <Notice>{t("models.discovered", { count: discovered.length })}</Notice>}
          <section data-testid="model-health">
            <h4>{t("mcp.health")}</h4>
            <div className="connection-stats">
              <div><span>{t("mcp.health")}</span><Status value={draft.status} /></div>
              <div><span>{t("mcp.health.lastChecked")}</span><strong>{draft.checkedAt ?? t("models.resolution.healthNever")}</strong></div>
              <div><span>{t("mcp.health.lastLatency")}</span><strong>{draft.latencyMs === null || draft.latencyMs === undefined ? t("models.resolution.healthNotProvided") : t("models.resolution.healthLatency", { latency: draft.latencyMs })}</strong></div>
              <div><span>{t("mcp.health.cooldown")}</span><strong>{draft.cooldownUntil ?? t("models.resolution.healthNotProvided")}</strong></div>
              <div><span>{t("mcp.health.lastError")}</span><strong>{draft.lastError ? errorMessage(draft.lastError) : t("models.resolution.healthNotProvided")}</strong></div>
            </div>
            {draft.lastError && <ErrorNotice error={errorFromCode(draft.lastError)} />}
          </section>
          <div className="editor-footer">
            <span className="muted-copy">{t("models.validationNote")}</span>
            <div>
              <Button data-testid="model-probe" variant="outline" disabled={testing || !draft.revision} onClick={() => void test()}><PlugZap size={15} />{testing ? t("models.probing") : t("models.runProbe")}</Button>
              <Button data-testid="model-save" disabled={state === "saving"} onClick={() => void save()}><Save size={15} />{t("models.saveProfile")}</Button>
            </div>
          </div>
          <LifecyclePanel kind={t("config.kind.model")} id={draft.id} revision={draft.revision} lifecycle={lifecycle} />
        </section>
      </div>
      <ModelResolutionPanel data={data} lifecycle={lifecycle} resolveModel={resolveModel} saveProjectDefault={saveProjectDefault} saveTaskOverride={saveTaskOverride} clearTaskOverride={clearTaskOverride} saveSessionOverride={saveSessionOverride} clearSessionOverride={clearSessionOverride} onCreateGlobal={create} />
    </div>
  );
}

function DiscoveredToolSchema({ tool }: { tool: Record<string, unknown> }) {
  const parsed = parseJsonSchema(tool.input_schema);
  const description = typeof tool.description === "string" ? tool.description : "";
  return (
    <div className="discovered-tool" data-testid={`mcp-tool-${toolName(tool)}`}>
      <strong>{toolName(tool)}</strong>
      <p className="muted-copy">{description || t("mcp.noDescription")}</p>
      {!parsed.ok ? <Notice testId="mcp-tool-schema-missing">{parsed.error.code === "missing" ? t("mcp.schema.missing") : t("mcp.schema.invalid", { reason: schemaReasonText(parsed.error) })}</Notice> : (
        <>
          <small>{t("mcp.schema.fields", { count: parsed.fields.length })}</small>
          <div className="data-table-wrap"><table className="data-table">
            <thead><tr><th>{t("tools.schema.column.name")}</th><th>{t("tools.schema.column.type")}</th><th>{t("tools.schema.column.required")}</th><th>{t("tools.schema.column.default")}</th><th>{t("tools.schema.column.description")}</th></tr></thead>
            <tbody>{parsed.fields.map(field => <tr key={field.path}><td><code>{field.path}</code></td><td>{schemaTypeLabel(field.type)}</td><td>{field.required ? t("tools.schema.required") : t("tools.schema.optional")}</td><td>{field.hasDefault ? <code>{JSON.stringify(field.defaultValue)}</code> : t("tools.schema.notProvided")}</td><td>{field.description || t("tools.schema.notProvided")}</td></tr>)}</tbody>
          </table></div>
        </>
      )}
      {Boolean(tool.input_schema) && <details><summary>{t("tools.schema.preview")}</summary><pre>{JSON.stringify(tool.input_schema, null, 2)}</pre></details>}
    </div>
  );
}

export function McpView({ data, saveMcp, discoverMcp, lifecycle }: { data: WorkbenchData; saveMcp: (s: McpServer, requestKey?: string) => Promise<{ id: string }>; discoverMcp: (id: string) => Promise<ValidationResult>; lifecycle: ConfigLifecycle }) {
  const [id, setId] = useState(data.mcp[0]?.id ?? "");
  const selected = data.mcp.find(s => s.id === id) ?? data.mcp[0];
  const [draft, setDraft] = useState(selected);
  const [state, setState] = useState<SaveState>("idle");
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState("");
  const [discoveredTools, setDiscoveredTools] = useState<Record<string, unknown>[]>([]);
  const [error, setError] = useState<unknown>(null);
  const [saveKey, setSaveKey] = useState(newIdempotencyKey);
  const create = () => { setDraft({ id: "new", name: t("mcp.newServerName"), transport: "http", endpoint: "", enabled: true, status: "unknown", tools: [], calls: null, failureRate: null, revision: 0, commandConfigured: false }); setError(null); setSaveKey(newIdempotencyKey()); };
  const lastMcpId = useRef<string>("");
  useEffect(() => {
    const changed = lastMcpId.current !== selected?.id;
    lastMcpId.current = selected?.id ?? "";
    setDraft(selected);
    if (changed) {
      setState(current => current === "saved" ? current : "idle"); setTestResult(""); setDiscoveredTools([]); setError(null); setSaveKey(newIdempotencyKey());
    }
  }, [selected]);
  if (!draft) {
    return (
      <div className="page">
        <PageHeader testId="page-mcp" title={t("mcp.title")} description={t("mcp.description")} action={<Button data-testid="mcp-create" onClick={create}><CirclePlus size={15} />{t("mcp.new")}</Button>} />
        <Empty title={t("mcp.noServers")} detail={t("mcp.noServersDetail")} action={<Button data-testid="mcp-create-empty" onClick={create}><CirclePlus size={15} />{t("mcp.create")}</Button>} />
      </div>
    );
  }
  const save = async () => {
    setState("saving"); setError(null);
    try { const saved = await saveMcp(draft, saveKey); setId(saved.id); setSaveKey(newIdempotencyKey()); setState("saved"); }
    catch (cause) { setError(cause); setState("error"); }
  };
  const discover = async () => {
    setTesting(true); setTestResult("");
    try {
      const result = await discoverMcp(draft.id);
      setDiscoveredTools(result.tools);
      setTestResult(result.valid && result.healthy ? t("mcp.discoverySucceeded", { count: result.tools.length }) : t("mcp.discoveryFailed", { reason: probeFailure(result) }));
      await lifecycle.reload();
    } catch (cause) { setError(cause); }
    finally { setTesting(false); }
  };
  return (
    <div className="page">
      <PageHeader testId="page-mcp" title={t("mcp.title")} description={t("mcp.description")} action={<Button data-testid="mcp-create" onClick={create}><CirclePlus size={15} />{t("mcp.new")}</Button>} />
      <div className="configuration-layout">
        <aside className="config-list">
          <div className="list-heading">{t("mcp.servers")}<Badge>{data.mcp.length}</Badge></div>
          {data.mcp.map(s => (
            <button key={s.id} data-testid={`mcp-row-${s.id}`} className={draft.id === s.id ? "selected" : ""} onClick={() => setId(s.id)}>
              <span className="config-icon"><Server size={16} /></span>
              <span><strong>{s.name}</strong><small>{enumLabel(s.transport)}</small></span>
              <Status value={s.status} />
            </button>
          ))}
        </aside>
        <section className="config-editor">
          <div className="editor-heading"><div><h2>{draft.name}</h2><p>{t("mcp.discoveryDescription")}</p></div><label className="toggle-label"><input data-testid="mcp-enabled" type="checkbox" checked={draft.enabled} onChange={e => { setDraft({ ...draft, enabled: e.target.checked }); setSaveKey(newIdempotencyKey()); }} />{t("mcp.enabled")}</label></div>
          <div className="form-grid">
            <Field label={t("mcp.field.name")}><input data-testid="mcp-name" value={draft.name} onChange={e => { setDraft({ ...draft, name: e.target.value }); setSaveKey(newIdempotencyKey()); }} /></Field>
            <Field label={t("mcp.field.transport")}><select data-testid="mcp-transport" value={draft.transport} onChange={e => { setDraft({ ...draft, transport: e.target.value as McpServer["transport"] }); setSaveKey(newIdempotencyKey()); }}>{["stdio", "http", "sse"].map(value => <option key={value} value={value}>{enumLabel(value)}</option>)}</select></Field>
            <div className="full-field"><Field label={draft.transport === "stdio" ? t("mcp.field.commandStatus") : t("mcp.field.endpoint")}><input data-testid="mcp-endpoint" value={draft.endpoint} disabled={draft.transport === "stdio" && draft.commandConfigured} onChange={e => { setDraft({ ...draft, endpoint: e.target.value }); setSaveKey(newIdempotencyKey()); }} /></Field></div>
          </div>
          <div className="connection-stats" data-testid="mcp-health">
            <div><span>{t("mcp.handshake")}</span><Status value={draft.status} /></div>
            <div><span>{t("mcp.health.lastChecked")}</span><strong>{draft.checkedAt ?? t("mcp.health.neverChecked")}</strong></div>
            <div><span>{t("mcp.health.lastLatency")}</span><strong>{draft.latencyMs === null || draft.latencyMs === undefined ? t("mcp.notProjected") : t("mcp.health.latency", { latency: draft.latencyMs })}</strong></div>
            <div><span>{t("mcp.health.cooldown")}</span><strong>{t("mcp.notProjected")}</strong></div>
            <div><span>{t("mcp.health.lastError")}</span><strong>{draft.lastError ? errorMessage(draft.lastError) : t("mcp.notProjected")}</strong></div>
            <div><span>{t("mcp.governedCalls")}</span><strong>{unavailable(draft.calls)}</strong></div>
            <div><span>{t("mcp.failureRate")}</span><strong>{draft.failureRate === null ? t("mcp.notProjected") : `${draft.failureRate}%`}</strong></div>
          </div>
          {state === "saved" && <Notice tone="success">{t("mcp.saved")}</Notice>}
          {state === "error" && error !== null && <ErrorNotice error={error} />}
          {testResult && <Notice>{testResult}</Notice>}
          <div className="editor-footer">
            <Button data-testid="mcp-discover" variant="outline" disabled={testing || !draft.revision} onClick={() => void discover()}><RefreshCw size={15} />{testing ? t("mcp.discovering") : t("mcp.runDiscovery")}</Button>
            <Button data-testid="mcp-save" onClick={() => void save()}><Save size={15} />{t("mcp.saveServer")}</Button>
          </div>
          <LifecyclePanel kind={t("config.kind.mcp")} id={draft.id} revision={draft.revision} lifecycle={lifecycle} />
          {error !== null && state !== "error" && <ErrorNotice error={error} />}
          {draft.lastError && <ErrorNotice error={errorFromCode(draft.lastError)} />}
          <div className="discovered-tools" data-testid="mcp-discovered-tools">
            <div className="section-heading"><div><h3>{t("mcp.discoveredTools")}</h3><p>{t("mcp.discoveredSubtitle")}</p></div><Badge>{discoveredTools.length}</Badge></div>
            <p className="muted-copy">{t("mcp.schema.description")}</p>
            {discoveredTools.length ? discoveredTools.map((tool, index) => <DiscoveredToolSchema key={`${toolName(tool)}-${index}`} tool={tool} />) : <Empty title={t("mcp.noDiscoveryResult")} detail={t("mcp.noDiscoveryResultDetail")} />}
          </div>
        </section>
      </div>
    </div>
  );
}

export function AgentsView({ data, saveAgent, lifecycle, embedded = false }: { data: WorkbenchData; saveAgent: (a: AgentProfile, requestKey?: string) => Promise<{ id: string }>; lifecycle: ConfigLifecycle; embedded?: boolean }) {
  const [id, setId] = useState(data.agents[0]?.id ?? "");
  const selected = data.agents.find(a => a.id === id) ?? data.agents[0];
  const [draft, setDraft] = useState(selected);
  const [state, setState] = useState<SaveState>("idle");
  const [error, setError] = useState<unknown>(null);
  const [saveKey, setSaveKey] = useState(newIdempotencyKey);
  const create = () => { setDraft({ id: "new", name: t("agents.newName"), role: "reporter", description: t("agents.backendProfile"), modelId: data.models[0]?.id ?? "", prompt: t("agents.defaultPrompt"), tools: [], tokenBudget: 20000, timeout: 600, concurrency: 1, subagents: 0, readonly: true, version: 0, revision: 0, enabled: true }); setError(null); setSaveKey(newIdempotencyKey()); };
  useEffect(() => { setDraft(selected); setState(current => current === "saved" ? current : "idle"); setError(null); setSaveKey(newIdempotencyKey()); }, [selected]);
  if (!draft) {
    return (
      <div className={embedded ? "agent-admin-embedded" : "page"}>
        {!embedded && <PageHeader testId="page-agents" title={t("agents.title")} description={t("agents.description")} action={<Button data-testid="agent-create" disabled={!data.models[0]} onClick={create}><CirclePlus size={15} />{t("agents.new")}</Button>} />}
        <Empty title={t("agents.noAgents")} detail={t("agents.noAgentsDetail")} action={<Button data-testid="agent-create-empty" disabled={!data.models[0]} onClick={create}><CirclePlus size={15} />{t("agents.create")}</Button>} />
      </div>
    );
  }
  const save = async () => {
    setState("saving"); setError(null);
    try { const saved = await saveAgent(draft, saveKey); setId(saved.id); setSaveKey(newIdempotencyKey()); setState("saved"); }
    catch (cause) { setError(cause); setState("error"); }
  };
  const change = <K extends keyof AgentProfile>(key: K, value: AgentProfile[K]) => { setDraft({ ...draft, [key]: value }); setSaveKey(newIdempotencyKey()); };
  return (
    <div className={embedded ? "agent-admin-embedded" : "page"}>
      {!embedded && <PageHeader testId="page-agents" title={t("agents.title")} description={t("agents.description")} action={<Button data-testid="agent-create" disabled={!data.models[0]} onClick={create}><CirclePlus size={15} />{t("agents.new")}</Button>} />}
      <div className="configuration-layout">
        <aside className="config-list">
          <div className="list-heading">{t("agents.list")}<Badge>{data.agents.length}</Badge></div>
          {data.agents.map(a => (
            <button key={a.id} data-testid={`agent-row-${a.id}`} className={draft.id === a.id ? "selected" : ""} onClick={() => setId(a.id)}>
              <span className="config-icon"><Bot size={16} /></span>
              <span><strong>{a.name}</strong><small>{enumLabel(a.role)}</small></span>
              <Badge>{a.readonly ? t("agents.readOnly") : t("agents.executable")}</Badge>
            </button>
          ))}
        </aside>
        <section className="config-editor">
          <div className="editor-heading"><div><h2>{draft.name}</h2><p>{t("agents.backendProfile")}</p></div><Badge tone="blue">{draft.revision ? t("common.revision", { revision: draft.revision }) : t("common.revisionNew")}</Badge></div>
          <div className="form-grid">
            <Field label={t("agents.field.name")}><input data-testid="agent-name" value={draft.name} onChange={e => change("name", e.target.value)} /></Field>
            <Field label={t("agents.field.role")}><input data-testid="agent-role" value={draft.role} onChange={e => change("role", e.target.value)} /></Field>
            <Field label={t("agents.field.model")}><select data-testid="agent-model" value={draft.modelId} onChange={e => change("modelId", e.target.value)}>{data.models.map(m => <option value={m.id} key={m.id}>{m.name}</option>)}</select></Field>
            <Field label={t("agents.field.permission")}><select data-testid="agent-permission" value={draft.readonly ? "read_only" : "executable"} onChange={e => change("readonly", e.target.value === "read_only")}><option value="read_only">{t("agents.permission.readOnly")}</option><option value="executable">{t("agents.permission.executable")}</option></select></Field>
            <div className="full-field"><Field label={t("agents.field.systemPrompt")}><textarea data-testid="agent-prompt" rows={5} value={draft.prompt} onChange={e => change("prompt", e.target.value)} /></Field></div>
            <Field label={t("agents.field.tokenBudget")}><input data-testid="agent-token-budget" type="number" value={draft.tokenBudget} onChange={e => change("tokenBudget", +e.target.value)} /></Field>
            <Field label={t("agents.field.timeout")}><input data-testid="agent-timeout" type="number" value={draft.timeout} onChange={e => change("timeout", +e.target.value)} /></Field>
            <Field label={t("agents.field.concurrency")}><input data-testid="agent-concurrency" type="number" value={draft.concurrency} onChange={e => change("concurrency", +e.target.value)} /></Field>
            <Field label={t("agents.field.maxSubagents")}><input data-testid="agent-max-subagents" type="number" value={draft.subagents} onChange={e => change("subagents", +e.target.value)} /></Field>
          </div>
          <div className="permission-list"><span>{t("agents.toolAllowlist")}</span>{draft.tools.length ? draft.tools.map(tool => <code key={tool}>{tool}</code>) : <small>{t("agents.noTools")}</small>}</div>
          {state === "saved" && <Notice tone="success">{t("agents.saved")}</Notice>}
          {state === "error" && error !== null && <ErrorNotice error={error} />}
          <div className="editor-footer">
            <span className="budget-preview">{t("agents.budgetPreview", { tokens: formatNumber(draft.tokenBudget) })}</span>
            <Button data-testid="agent-save" onClick={() => void save()}><Save size={15} />{t("agents.saveRevision")}</Button>
          </div>
          <LifecyclePanel kind={t("config.kind.agent")} id={draft.id} revision={draft.revision} lifecycle={lifecycle} />
        </section>
      </div>
    </div>
  );
}
