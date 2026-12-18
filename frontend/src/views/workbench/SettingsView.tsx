import { useState } from "react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Notice, PageHeader } from "@/components/workbench/Primitives";
import { UNAVAILABLE_FRONTEND } from "@/lib/workbench/capabilities";
import { enumLabel, t, timeZoneLabel } from "@/i18n";
import type { Settings, WorkbenchData } from "@/lib/workbench-types";

/**
 * The Settings screen reports what the backend enforces and nothing else.
 *
 * The backend accepts exactly one writable field and answers every other field
 * with a reason and the interface that owns it. Rendering an input for those
 * would be a save that changes nothing, so they are shown as statements, and the
 * only control on the page is the one the backend will actually apply.
 */
export function SettingsView({ data, settingsError, save, reload }: { data: WorkbenchData; settingsError: unknown; save: (values: Record<string, number>, expectedRevision: number, idempotencyKey: string) => Promise<void>; reload: () => Promise<void> }) {
  const settings: Settings | null = data.settings;
  const [retentionText, setRetentionText] = useState<string | null>(null);
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [done, setDone] = useState("");
  if (settingsError !== undefined && settingsError !== null && settingsError !== "") {
    return <div className="page"><PageHeader testId="page-settings" title={t("settings.title")} description={t("settings.description")} /><ErrorNotice error={settingsError} /></div>;
  }
  if (!settings) return <div className="page"><PageHeader testId="page-settings" title={t("settings.title")} description={t("settings.description")} /><Notice>{t("settings.missing")}</Notice></div>;
  const retention = settings.fields.find(field => field.field === "retentionDays");
  const writable = settings.fields.filter(field => field.writable);
  const others = settings.fields.filter(field => !field.writable);
  const current = retentionText ?? String(settings.values.retentionDays ?? "");
  const fieldLabel = (field: string) => field === "retentionDays" ? t("settings.field.retentionDays") : field;
  const submit = async () => {
    setError(null); setDone("");
    const parsed = Number(current);
    if (!Number.isInteger(parsed)) { setError(t("settings.retentionInvalid")); return; }
    // The key is minted from this operator action, not from a render, so pressing
    // the button twice after a timeout reuses the same intent.
    const idempotencyKey = key || crypto.randomUUID();
    setKey(idempotencyKey);
    setBusy(true);
    try { await save({ retentionDays: parsed }, settings.revision, idempotencyKey); setRetentionText(null); setKey(""); setDone(t("settings.savedRevision", { revision: settings.revision + 1 })); await reload(); }
    catch (cause) { setError(cause); }
    finally { setBusy(false); }
  };
  return (
    <div className="page">
      <PageHeader testId="page-settings" title={t("settings.title")} description={t("settings.descriptionEnvironment", { environment: enumLabel(settings.environment), revision: settings.revision, updatedAt: settings.updatedAt })} />
      {error !== null && <ErrorNotice error={error} dismiss={() => setError(null)} />}
      {done && <Notice tone="success">{done}</Notice>}
      <section className="panel">
        <h3>{t("settings.enforcedByBackend")}</h3>
        {writable.length === 0 && <p>{t("settings.noWritable")}</p>}
        {writable.map(field => (
          <div className="setting-row" key={field.field}>
            <label htmlFor={`setting-${field.field}`}><strong>{fieldLabel(field.field)}</strong><small>{t("settings.retentionHint")}</small></label>
            <div className="setting-control">
              <input id={`setting-${field.field}`} data-testid="setting-input" type="number" min={1} max={365} value={current} onChange={event => setRetentionText(event.target.value)} />
              <Button data-testid="setting-save" disabled={busy} onClick={() => void submit()}>{busy ? t("settings.saving") : t("settings.save")}</Button>
            </div>
          </div>
        ))}
        <p className="muted-copy">{t("settings.timeZone", { zone: timeZoneLabel() })}</p>
        {!retention && <p className="muted-copy">{t("settings.missing")}</p>}
      </section>
      <section className="panel">
        <h3>{t("settings.notWritableHere")}</h3>
        <p>{t("settings.notWritableExplanation")}</p>
        <table className="data-table" data-testid="settings-refused-table"><thead><tr><th>{t("settings.col.field")}</th><th>{t("settings.col.status")}</th><th>{t("settings.col.owner")}</th></tr></thead><tbody>
          {others.map(field => <tr key={field.field}><td><strong>{fieldLabel(field.field)}</strong></td><td>{field.writable ? t("settings.writable") : t("settings.refusedByBackend")}</td><td>{field.owner || field.reason}</td></tr>)}
        </tbody></table>
      </section>
      <section className="panel" data-testid="settings-capabilities">
        <h3>{t("settings.capabilities")}</h3>
        <table className="data-table"><thead><tr><th>{t("settings.col.capability")}</th><th>{t("settings.col.state")}</th><th>{t("settings.col.endpoint")}</th><th>{t("settings.col.detail")}</th></tr></thead><tbody>
          {data.capabilities.map(item => <tr key={item.key}><td><strong>{item.label}</strong></td><td>{item.available === null ? t("settings.notExercised") : item.available ? t("settings.available") : t("settings.blocked")}</td><td><code>{item.endpoint}</code></td><td>{item.available === true ? "" : `${item.reason}${item.requestId ? t("settings.capability.requestId", { requestId: item.requestId }) : ""}`}</td></tr>)}
        </tbody></table>
      </section>
      <section className="panel" data-testid="settings-unavailable">
        <h3>{t("settings.unavailableTitle")}</h3>
        <p>{t("settings.unavailableDescription")}</p>
        <table className="data-table"><thead><tr><th>{t("settings.unavailable.col.capability")}</th><th>{t("settings.unavailable.col.reason")}</th></tr></thead><tbody>
          {UNAVAILABLE_FRONTEND.map(item => <tr key={item.key}><td><strong>{t(item.labelKey)}</strong></td><td>{t(item.reasonKey)}</td></tr>)}
        </tbody></table>
      </section>
    </div>
  );
}
