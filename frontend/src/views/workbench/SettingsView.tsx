import { useCallback, useEffect, useState } from "react";
import { KeyRound, LogOut, Monitor, Moon, Sun } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { LegalDialog } from "@/components/workbench/LegalDialog";
import { Notice, PageHeader } from "@/components/workbench/Primitives";
import { UNAVAILABLE_FRONTEND } from "@/lib/workbench/capabilities";
import { enumLabel, t } from "@/i18n";
import type { Settings, WorkbenchData } from "@/lib/workbench-types";
import type { Route } from "@/lib/workbench-types";
import {
  AuthApiError,
  authApi,
  type BasicAuthState,
  type AuthSessionInfo,
  type AuthStatus,
} from "@/lib/auth";
import { getSendKeyMode, setSendKeyMode, type SendKeyMode } from "@/lib/prefs";
import { nextTheme, type ThemeMode } from "@/lib/theme";
import { AgentSettingsView } from "@/views/workbench/AgentAdminViews";

type Section = "general" | "appearance" | "shortcuts" | "auth" | "basic" | "agent" | "workspace" | "about" | "capabilities";

const SECTIONS: Array<{ key: Section; label: string }> = [
  { key: "general", label: t("settings.section.general") },
  { key: "appearance", label: t("settings.section.appearance") },
  { key: "shortcuts", label: t("settings.section.shortcuts") },
  { key: "auth", label: t("settings.section.auth") },
  { key: "basic", label: t("settings.section.basic") },
  { key: "agent", label: t("settings.section.agent") },
  { key: "workspace", label: t("settings.section.workspace") },
  { key: "about", label: t("settings.section.about") },
  { key: "capabilities", label: t("settings.section.capabilities") },
];

function passwordError(cause: unknown): string {
  if (cause instanceof AuthApiError) {
    switch (cause.code) {
      case "auth.invalid_credentials":
        return t("auth.invalidCredentials");
      case "auth.weak_password":
        return t("auth.passwordHint");
      case "auth.password_unchanged":
        return t("auth.passwordHint");
      case "auth.network_unavailable":
        return t("auth.networkError");
      default:
        return cause.message || t("common.failed");
    }
  }
  return cause instanceof Error ? cause.message : t("common.failed");
}

export function SettingsView({
  data,
  settingsError,
  save,
  reload,
  status,
  themeMode,
  onThemeChange,
  onLogout,
  onRefreshAuth,
  alias = "settings",
  navigate,
}: {
  data: WorkbenchData;
  settingsError: unknown;
  save: (values: Record<string, number>, expectedRevision: number, idempotencyKey: string) => Promise<void>;
  reload: () => Promise<void>;
  status: AuthStatus;
  themeMode: ThemeMode;
  onThemeChange: (mode: ThemeMode) => void;
  onLogout: () => void;
  onRefreshAuth?: () => void;
  alias?: "settings" | "agent-settings";
  navigate?: (route: Route) => void;
}) {
  const [section, setSection] = useState<Section>(alias === "agent-settings" ? "agent" : "general");
  const [legalOpen, setLegalOpen] = useState(false);
  const [sessions, setSessions] = useState<AuthSessionInfo[] | null>(null);
  const [sessionsError, setSessionsError] = useState<unknown>(null);
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [passwordBusy, setPasswordBusy] = useState(false);
  const [passwordErrorState, setPasswordErrorState] = useState<string>("");
  const [passwordMessage, setPasswordMessage] = useState("");
  const [basic, setBasic] = useState<BasicAuthState | null>(null);
  const [basicError, setBasicError] = useState<unknown>(null);
  const [basicBusy, setBasicBusy] = useState(false);
  const [basicEnabled, setBasicEnabled] = useState(false);
  const [basicUsername, setBasicUsername] = useState("");
  const [basicPassword, setBasicPassword] = useState("");
  const [basicMessage, setBasicMessage] = useState("");
  const [sendKey, setSendKeyState] = useState<SendKeyMode>(() => getSendKeyMode());
  const [retentionText, setRetentionText] = useState<string | null>(null);
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [done, setDone] = useState("");

  const loadSessions = useCallback(async () => {
    setSessionsError(null);
    try {
      setSessions(await authApi.sessions());
    } catch (cause) {
      setSessionsError(cause);
    }
  }, []);

  const loadBasic = useCallback(async () => {
    setBasicError(null);
    try {
      const value = await authApi.basic();
      setBasic(value);
      setBasicEnabled(value.enabled);
      setBasicUsername(value.username);
    } catch (cause) {
      setBasicError(cause);
    }
  }, []);

  useEffect(() => {
    if (section === "auth") void loadSessions();
    if (section === "basic" && basic === null) void loadBasic();
  }, [section, basic, loadSessions, loadBasic]);

  useEffect(() => {
    const onChange = () => setSendKeyState(getSendKeyMode());
    window.addEventListener("cobble:sendkey", onChange);
    return () => window.removeEventListener("cobble:sendkey", onChange);
  }, []);

  const changePassword = async () => {
    setPasswordErrorState("");
    setPasswordMessage("");
    if (newPassword !== confirmPassword) {
      setPasswordErrorState(t("auth.passwordMismatch"));
      return;
    }
    setPasswordBusy(true);
    try {
      await authApi.changePassword({ current_password: currentPassword, new_password: newPassword });
      setCurrentPassword("");
      setNewPassword("");
      setConfirmPassword("");
      setPasswordOpen(false);
      setPasswordMessage(t("auth.changePasswordDone"));
      setSessions(null);
      void loadSessions();
      onRefreshAuth?.();
    } catch (cause) {
      setPasswordErrorState(passwordError(cause));
    } finally {
      setPasswordBusy(false);
    }
  };

  const saveBasic = async () => {
    setBasicError(null);
    setBasicMessage("");
    setBasicBusy(true);
    try {
      const value = await authApi.putBasic({
        enabled: basicEnabled,
        username: basicUsername.trim(),
        password: basicPassword ? basicPassword : undefined,
      });
      setBasic(value);
      setBasicPassword("");
      setBasicMessage(t("auth.basicSaved"));
    } catch (cause) {
      setBasicError(cause);
    } finally {
      setBasicBusy(false);
    }
  };

  const revokeSession = async (id: string) => {
    setSessionsError(null);
    try {
      await authApi.revokeSession(id);
      await loadSessions();
    } catch (cause) {
      setSessionsError(cause);
    }
  };

  const revokeOtherSessions = async () => {
    if (!window.confirm(t("auth.revokeOthersConfirm"))) return;
    setSessionsError(null);
    try {
      await authApi.revokeOtherSessions();
      await loadSessions();
      setPasswordMessage(t("auth.revokeOthersDone"));
    } catch (cause) {
      setSessionsError(cause);
    }
  };

  const revokeAllSessions = async () => {
    if (!window.confirm(t("auth.revokeAllConfirm"))) return;
    setSessionsError(null);
    try {
      await authApi.revokeAllSessions();
      onLogout();
    } catch (cause) {
      setSessionsError(cause);
    }
  };

  const settings: Settings | null = data.settings;
  const retention = settings?.fields.find(field => field.field === "retentionDays");
  const writable = settings?.fields.filter(field => field.writable) ?? [];
  const others = settings?.fields.filter(field => !field.writable) ?? [];
  const current = retentionText ?? String(settings?.values.retentionDays ?? "");
  const submitWorkspace = async () => {
    if (!settings) return;
    setError(null);
    setDone("");
    const parsed = Number(current);
    if (!Number.isInteger(parsed)) {
      setError(t("settings.retentionInvalid"));
      return;
    }
    const idempotencyKey = key || crypto.randomUUID();
    setKey(idempotencyKey);
    setBusy(true);
    try {
      await save({ retentionDays: parsed }, settings.revision, idempotencyKey);
      setRetentionText(null);
      setKey("");
      setDone(t("settings.savedRevision", { revision: settings.revision + 1 }));
      await reload();
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };

  const themeIcon = themeMode === "light" ? <Sun size={14} /> : themeMode === "dark" ? <Moon size={14} /> : <Monitor size={14} />;
  const themeLabel = themeMode === "light" ? t("theme.light") : themeMode === "dark" ? t("theme.dark") : t("theme.system");

  return (
    <div className="page settings-page" data-testid={alias === "agent-settings" ? "page-agent-settings" : "page-settings"}>
      <PageHeader
        title={t("settings.unifiedTitle")}
        description={t("settings.unifiedDescription")}
        action={<Button variant="ghost" size="sm" onClick={() => onThemeChange(nextTheme(themeMode))} aria-label={t("theme.label")} title={t("theme.label")}>{themeIcon}{themeLabel}</Button>}
      />
      <div className="settings-nav" role="tablist" aria-label={t("settings.unifiedTitle")}>
        {SECTIONS.map(item => (
          <button
            key={item.key}
            type="button"
            role="tab"
            aria-selected={section === item.key}
            data-testid={`settings-tab-${item.key}`}
            className={section === item.key ? "active" : undefined}
            onClick={() => setSection(item.key)}
          >
            {item.label}
          </button>
        ))}
      </div>

      {section === "general" && (
        <section className="panel" data-testid="settings-section-general">
          <h3>{t("settings.section.general")}</h3>
          <p className="muted-copy">{t("settings.aboutVersion", { version: status.version, build: status.build_id })}</p>
          <div className="setting-row">
            <label><strong>{t("settings.language")}</strong><small>{t("settings.sendKeyHint")}</small></label>
            <span>{t("settings.languageZh")}</span>
          </div>
          <div className="setting-row">
            <label><strong>{t("theme.label")}</strong><small>{t("settings.themeHint")}</small></label>
            <Button variant="outline" size="sm" onClick={() => setSection("appearance")}>{themeIcon}{themeLabel}</Button>
          </div>
        </section>
      )}

      {section === "appearance" && (
        <section className="panel" data-testid="settings-section-appearance">
          <h3>{t("settings.section.appearance")}</h3>
          <p className="muted-copy">{t("settings.themeHint")}</p>
          <div className="theme-options" role="group" aria-label={t("theme.label")}>
            {(["light", "dark", "system"] as ThemeMode[]).map(mode => (
              <button
                key={mode}
                type="button"
                data-testid={`theme-option-${mode}`}
                aria-pressed={themeMode === mode}
                className={themeMode === mode ? "active" : undefined}
                onClick={() => onThemeChange(mode)}
              >
                {mode === "light" ? <Sun size={16} /> : mode === "dark" ? <Moon size={16} /> : <Monitor size={16} />}
                {mode === "light" ? t("theme.light") : mode === "dark" ? t("theme.dark") : t("theme.system")}
              </button>
            ))}
          </div>
        </section>
      )}

      {section === "shortcuts" && (
        <section className="panel" data-testid="settings-section-shortcuts">
          <h3>{t("settings.section.shortcuts")}</h3>
          <div className="setting-row">
            <label><strong>{t("settings.sendKey")}</strong><small>{t("settings.sendKeyHint")}</small></label>
            <select
              data-testid="settings-send-key"
              value={sendKey}
              onChange={event => {
                const value: SendKeyMode = event.target.value === "ctrl" ? "ctrl" : "enter";
                setSendKeyMode(value);
                setSendKeyState(value);
              }}
            >
              <option value="enter">{t("settings.sendKeyEnter")}</option>
              <option value="ctrl">{t("settings.sendKeyCtrl")}</option>
            </select>
          </div>
          <table className="data-table">
            <thead><tr><th>{t("settings.shortcutsTitle")}</th><th>Key</th></tr></thead>
            <tbody>
              <tr><td>{t("settings.shortcutFocus")}</td><td><code>Ctrl/⌘ + K</code></td></tr>
              <tr><td>{t("settings.shortcutJump")}</td><td><code>⌘ K</code></td></tr>
              <tr><td>{t("settings.shortcutSidebar")}</td><td><code>Ctrl/⌘ + B</code></td></tr>
              <tr><td>{t("settings.sendKey")}</td><td><code>Enter</code> / <code>Ctrl/⌘+Enter</code></td></tr>
            </tbody>
          </table>
        </section>
      )}

      {section === "auth" && (
        <section className="panel" data-testid="settings-section-auth">
          <h3>{t("settings.section.auth")}</h3>
          {status.auth_disabled && <Notice>{t("auth.authDisabled")}</Notice>}
          <div className="setting-row">
            <label><strong>{t("auth.account")}</strong><small>{status.username ?? ""}</small></label>
            <div className="panel-actions">
              {!status.auth_disabled && <Button variant="outline" size="sm" data-testid="settings-change-password" onClick={() => { setPasswordOpen(true); setPasswordErrorState(""); setPasswordMessage(""); }}><KeyRound size={14} />{t("auth.changePassword")}</Button>}
              <Button variant="outline" size="sm" data-testid="settings-logout" onClick={onLogout}><LogOut size={14} />{t("auth.logout")}</Button>
            </div>
          </div>
          {passwordMessage && <Notice tone="success" testId="change-password-message">{passwordMessage}</Notice>}
          <div className="section-heading">
            <h4>{t("auth.sessions")}</h4>
            <div className="panel-actions">
              <Button variant="outline" size="sm" data-testid="settings-revoke-others" onClick={() => void revokeOtherSessions()}>{t("auth.revokeOthers")}</Button>
              <Button variant="destructive" size="sm" data-testid="settings-revoke-all" onClick={() => void revokeAllSessions()}>{t("auth.revokeAll")}</Button>
            </div>
          </div>
          {sessionsError !== null && <ErrorNotice error={sessionsError} retry={() => void loadSessions()} />}
          {sessions === null && <p className="muted-copy">{t("common.loading")}</p>}
          {sessions && sessions.length === 0 && <p className="muted-copy">{t("common.none")}</p>}
          {sessions && sessions.map(item => (
            <div className="setting-row" key={item.id} data-testid={`auth-session-${item.id}`}>
              <label>
                <strong>{item.id} {item.current ? `· ${t("auth.sessionCurrent")}` : ""} {item.revoked ? `· ${t("auth.sessionRevoked")}` : ""}</strong>
                <small>{item.ip || "—"} · {item.user_agent || "—"}</small>
                <small>{t("auth.sessionExpires", { time: new Date(item.idle_expires_at * 1000).toLocaleString() })}</small>
              </label>
              {!item.current && !item.revoked && (
                <Button variant="outline" size="sm" onClick={() => void revokeSession(item.id)}>{t("auth.sessionRevoke")}</Button>
              )}
            </div>
          ))}
        </section>
      )}

      {section === "basic" && (
        <section className="panel" data-testid="settings-section-basic">
          <h3>{t("auth.basicTitle")}</h3>
          <p className="muted-copy">{t("auth.basicDescription")}</p>
          {status.auth_disabled && <Notice>{t("auth.authDisabled")}</Notice>}
          {basicError !== null && <ErrorNotice error={basicError} retry={() => void loadBasic()} />}
          {basic === null && basicError === null && <p className="muted-copy">{t("common.loading")}</p>}
          {basic !== null && (
            <>
              <label className="toggle-label"><input data-testid="basic-enabled" type="checkbox" checked={basicEnabled} onChange={event => setBasicEnabled(event.target.checked)} />{t("auth.basicEnabled")}</label>
              <div className="form-grid">
                <label className="field"><span>{t("auth.basicUsername")}</span><input data-testid="basic-username" value={basicUsername} onChange={event => setBasicUsername(event.target.value)} /></label>
                <label className="field"><span>{t("auth.basicPassword")}</span><input data-testid="basic-password" type="password" autoComplete="new-password" placeholder={basic.password_set ? t("auth.basicPasswordKeep") : ""} value={basicPassword} onChange={event => setBasicPassword(event.target.value)} /></label>
              </div>
              <p className="muted-copy">{t("auth.basicEnableNote")}</p>
              <div className="panel-actions">
                <Button data-testid="basic-save" disabled={basicBusy} onClick={() => void saveBasic()}>{t("auth.basicSave")}</Button>
              </div>
              {basicMessage && <Notice tone="success" testId="basic-message">{basicMessage}</Notice>}
              <p className="muted-copy">{basic.enabled ? t("auth.basicNote") : t("settings.authDisabled")}</p>
            </>
          )}
        </section>
      )}

      {section === "agent" && (
        <section data-testid="settings-section-agent">
          <AgentSettingsView embedded />
        </section>
      )}

      {section === "workspace" && (
        <>
          <section className="panel" data-testid="settings-section-workspace">
            <h3>{t("settings.section.workspace")}</h3>
            {settingsError !== undefined && settingsError !== null && settingsError !== "" ? <ErrorNotice error={settingsError} /> : null}
            {!settings && settingsError === undefined ? <Notice>{t("settings.missing")}</Notice> : null}
            {settings && (
              <>
                <p className="muted-copy">{t("settings.descriptionEnvironment", { environment: enumLabel(settings.environment), revision: settings.revision, updatedAt: settings.updatedAt })}</p>
                {error !== null && <ErrorNotice error={error} dismiss={() => setError(null)} />}
                {done && <Notice tone="success">{done}</Notice>}
                <h4>{t("settings.enforcedByBackend")}</h4>
                {writable.length === 0 && <p>{t("settings.noWritable")}</p>}
                {writable.map(field => (
                  <div className="setting-row" key={field.field}>
                    <label htmlFor={`setting-${field.field}`}><strong>{field.field === "retentionDays" ? t("settings.field.retentionDays") : field.field}</strong><small>{t("settings.retentionHint")}</small></label>
                    <div className="setting-control">
                      <input id={`setting-${field.field}`} data-testid="setting-input" type="number" min={1} max={365} value={current} onChange={event => setRetentionText(event.target.value)} />
                      <Button data-testid="setting-save" disabled={busy} onClick={() => void submitWorkspace()}>{busy ? t("settings.saving") : t("settings.save")}</Button>
                    </div>
                  </div>
                ))}
                <p className="muted-copy">{t("settings.timeZone", { zone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC" })}</p>
                {!retention && <p className="muted-copy">{t("settings.missing")}</p>}
                <h4>{t("settings.notWritableHere")}</h4>
                <p>{t("settings.notWritableExplanation")}</p>
                <table className="data-table" data-testid="settings-refused-table">
                  <thead><tr><th>{t("settings.col.field")}</th><th>{t("settings.col.status")}</th><th>{t("settings.col.owner")}</th></tr></thead>
                  <tbody>
                    {others.map(field => <tr key={field.field}><td><strong>{field.field === "retentionDays" ? t("settings.field.retentionDays") : field.field}</strong></td><td>{field.writable ? t("settings.writable") : t("settings.refusedByBackend")}</td><td>{field.owner || field.reason}</td></tr>)}
                  </tbody>
                </table>
              </>
            )}
          </section>
        </>
      )}

      {section === "about" && (
        <section className="panel" data-testid="settings-section-about">
          <h3>{t("settings.section.about")}</h3>
          <p>{t("settings.aboutVersion", { version: status.version, build: status.build_id })}</p>
          <p className="muted-copy">{t("settings.aboutDescription")}</p>
          <div className="panel-actions">
            <Button variant="outline" size="sm" data-testid="settings-open-legal" onClick={() => setLegalOpen(true)}>{t("settings.openLegal")}</Button>
            {navigate && <Button variant="ghost" size="sm" data-testid="settings-open-legacy-agents" onClick={() => navigate("legacy-agents")}>{t("roles.legacyLink")}</Button>}
          </div>
          <p className="muted-copy">{t("settings.legacyAgentsHint")}</p>
          <h4>{t("nav.group.workspace")}</h4>
          <p className="muted-copy">{t("library.relation")}</p>
        </section>
      )}

      {section === "capabilities" && (
        <>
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
        </>
      )}

      {passwordOpen && (
        <div className="modal-layer" role="dialog" aria-modal="true" aria-label={t("auth.changePasswordTitle")} data-testid="change-password-dialog">
          <button type="button" className="drawer-scrim" aria-label={t("common.close")} onClick={() => setPasswordOpen(false)} />
          <div className="dialog">
            <div className="dialog-heading">
              <div>
                <h2>{t("auth.changePasswordTitle")}</h2>
                <p>{t("auth.changePasswordDescription")}</p>
              </div>
            </div>
            {passwordErrorState && <Notice tone="error" testId="change-password-error">{passwordErrorState}</Notice>}
            <div className="form-grid">
              <label className="field full-field"><span>{t("auth.currentPassword")}</span><input data-testid="change-password-current" type="password" autoComplete="current-password" value={currentPassword} onChange={event => setCurrentPassword(event.target.value)} /></label>
              <label className="field"><span>{t("auth.newPassword")}</span><input data-testid="change-password-new" type="password" autoComplete="new-password" value={newPassword} onChange={event => setNewPassword(event.target.value)} /></label>
              <label className="field"><span>{t("auth.confirmPassword")}</span><input data-testid="change-password-confirm" type="password" autoComplete="new-password" value={confirmPassword} onChange={event => setConfirmPassword(event.target.value)} /></label>
            </div>
            <p className="muted-copy">{t("auth.passwordHint")}</p>
            <div className="dialog-actions">
              <Button size="sm" variant="outline" onClick={() => setPasswordOpen(false)}>{t("common.cancel")}</Button>
              <Button size="sm" data-testid="change-password-submit" disabled={passwordBusy || !currentPassword || !newPassword || !confirmPassword} onClick={() => void changePassword()}>{t("auth.changePasswordSubmit")}</Button>
            </div>
          </div>
        </div>
      )}
      <LegalDialog open={legalOpen} onClose={() => setLegalOpen(false)} />
    </div>
  );
}
