import { useEffect, useRef, useState, type FormEvent } from "react";
import { Eye, EyeOff, Lock, ShieldCheck } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Notice } from "@/components/workbench/Primitives";
import { LegalDialog } from "@/components/workbench/LegalDialog";
import { useModalFocus } from "@/components/workbench/useModalFocus";
import {
  AuthApiError,
  acceptTerms,
  authApi,
  hasAcceptedTerms,
  type AuthResult,
  type AuthStatus,
  type TermsDocument,
} from "@/lib/auth";
import { t } from "@/i18n";

function authErrorText(cause: unknown): string {
  if (cause instanceof AuthApiError) {
    switch (cause.code) {
      case "auth.invalid_credentials":
        return t("auth.invalidCredentials");
      case "auth.rate_limited":
        return t("auth.rateLimited");
      case "auth.terms_required":
        return t("auth.termsRequired");
      case "auth.weak_password":
        return t("auth.passwordHint");
      case "auth.already_initialized":
        return t("auth.alreadyInitialized");
      case "auth.network_unavailable":
        return t("auth.networkError");
      case "auth.origin_mismatch":
      case "auth.csrf_invalid":
        return t("auth.badRequest");
      case "request.validation_failed":
      case "http.422":
        return t("auth.passwordHint");
      default:
        return cause.message || t("auth.badRequest");
    }
  }
  if (cause instanceof Error) return cause.message || t("auth.badRequest");
  return t("auth.badRequest");
}

const LAST_USER_KEY = "cobble.auth.username";

function lastUsername(): string {
  try {
    return window.localStorage.getItem(LAST_USER_KEY) ?? "";
  } catch {
    return "";
  }
}

function rememberUsername(username: string): void {
  try {
    window.localStorage.setItem(LAST_USER_KEY, username);
  } catch {
    // ignore
  }
}

export function AuthView({
  status,
  notice,
  onAuthenticated,
}: {
  status: AuthStatus;
  notice?: string | null;
  onAuthenticated: (result: AuthResult) => void;
}): JSX.Element {
  const setup = !status.initialized;
  const [username, setUsername] = useState(setup ? (status.username ?? "admin") : (lastUsername() || "admin"));
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [termsAccepted, setTermsAccepted] = useState(false);
  const [termsOpen, setTermsOpen] = useState(false);
  const [termsDoc, setTermsDoc] = useState<TermsDocument | null>(null);
  const [termsError, setTermsError] = useState<unknown>(null);
  const [termsLoading, setTermsLoading] = useState(false);
  const [legalOpen, setLegalOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const termsDialogRef = useRef<HTMLDivElement | null>(null);
  useModalFocus(termsOpen, () => setTermsOpen(false), termsDialogRef);

  useEffect(() => {
    const controller = new AbortController();
    setTermsLoading(true);
    authApi
      .terms(controller.signal)
      .then(document => {
        setTermsDoc(document);
        setTermsAccepted(hasAcceptedTerms(document.version));
        if (!hasAcceptedTerms(document.version)) setTermsOpen(true);
      })
      .catch((cause: unknown) => {
        if (!controller.signal.aborted) setTermsError(cause);
      })
      .finally(() => {
        if (!controller.signal.aborted) setTermsLoading(false);
      });
    return () => controller.abort();
  }, []);

  const acceptTermsNow = () => {
    const version = termsDoc?.version;
    if (version) acceptTerms(version);
    setTermsAccepted(true);
    setTermsOpen(false);
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    if (setup) {
      if (!termsAccepted) {
        setError(t("auth.termsRequired"));
        return;
      }
      if (password !== confirm) {
        setError(t("auth.passwordMismatch"));
        return;
      }
    }
    setBusy(true);
    try {
      const result = setup
        ? await authApi.init({ username: username.trim() || undefined, password, terms_accepted: true })
        : await authApi.login({ username: username.trim(), password, terms_accepted: termsAccepted });
      rememberUsername(result.username);
      onAuthenticated(result);
    } catch (cause) {
      setError(cause);
    } finally {
      setBusy(false);
    }
  };

  const passwordType = showPassword ? "text" : "password";

  return (
    <div className="auth-screen" data-testid="page-auth">
      <div className="auth-grid">
        <section className="auth-identity" aria-label="Cobble">
          <div className="auth-brand-row">
            <div className="brand-mark auth-brand-mark" aria-hidden="true"><span /><span /><span /></div>
            <span className="auth-brand-name">Cobble</span>
          </div>
          <div className="auth-identity-copy">
            <span className="auth-eyebrow">COBBLE // CTF WORKBENCH</span>
            <h1>{t("auth.brandTagline")}</h1>
            <ul>
              <li><ShieldCheck size={15} />{t("auth.brandPoint1")}</li>
              <li><Lock size={15} />{t("auth.brandPoint2")}</li>
              <li><ShieldCheck size={15} />{t("auth.brandPoint3")}</li>
            </ul>
          </div>
          <div className="auth-identity-footer">
            <span>{t("auth.version", { version: status.version, build: status.build_id })}</span>
            <div className="auth-links">
              <button type="button" onClick={() => setTermsOpen(true)}>{t("auth.terms")}</button>
              <button type="button" onClick={() => setLegalOpen(true)}>{t("auth.source")}</button>
            </div>
          </div>
        </section>
        <section className="auth-form-panel">
          <span className="auth-eyebrow">{setup ? "COBBLE // SETUP" : "COBBLE // ACCESS"}</span>
          <h2>{setup ? t("auth.setupTitle") : t("auth.loginTitle")}</h2>
          <p className="auth-form-description">{setup ? t("auth.setupDescription") : t("auth.loginDescription")}</p>
          {notice && <Notice>{notice}</Notice>}
          {status.auth_disabled && <Notice>{t("auth.authDisabled")}</Notice>}
          {error !== null && <Notice tone="error" testId="auth-error">{authErrorText(error)}</Notice>}
          <form className="auth-form" onSubmit={event => void submit(event)} noValidate aria-busy={busy}>
            <label className="auth-field">
              <span>{t("auth.username")}</span>
              <input
                data-testid="auth-username"
                autoComplete="username"
                value={username}
                autoFocus
                onChange={event => setUsername(event.target.value)}
                placeholder="admin"
                required
              />
            </label>
            <label className="auth-field">
              <span>{t("auth.password")}</span>
              <div className="auth-password-row">
                <input
                  id="auth-password-input"
                  data-testid="auth-password"
                  type={passwordType}
                  autoComplete={setup ? "new-password" : "current-password"}
                  value={password}
                  onChange={event => setPassword(event.target.value)}
                  required
                />
                <button
                  type="button"
                  className="auth-reveal"
                  aria-label={showPassword ? t("auth.hidePassword") : t("auth.showPassword")}
                  title={showPassword ? t("auth.hidePassword") : t("auth.showPassword")}
                  aria-pressed={showPassword}
                  aria-controls="auth-password-input"
                  onClick={() => setShowPassword(current => !current)}
                >
                  {showPassword ? <EyeOff size={16} /> : <Eye size={16} />}
                </button>
              </div>
              {setup && <small>{t("auth.passwordHint")}</small>}
            </label>
            {setup && (
              <>
                <label className="auth-field">
                  <span>{t("auth.confirmPassword")}</span>
                  <input
                    data-testid="auth-confirm"
                    type={passwordType}
                    autoComplete="new-password"
                    value={confirm}
                    onChange={event => setConfirm(event.target.value)}
                    required
                  />
                </label>
                <label className="auth-terms-check">
                  <input
                    data-testid="auth-terms-checkbox"
                    type="checkbox"
                    checked={termsAccepted}
                    onChange={event => setTermsAccepted(event.target.checked)}
                  />
                  <span>{t("auth.termsCheckbox")}</span>
                </label>
              </>
            )}
            <Button
              data-testid="auth-submit"
              type="submit"
              className="auth-submit"
              disabled={busy || (setup && !termsAccepted)}
            >
              {busy ? (setup ? t("auth.settingUp") : t("auth.loggingIn")) : setup ? t("auth.setup") : t("auth.login")}
            </Button>
          </form>
          {setup && termsError !== null && <Notice tone="error">{t("auth.termsReadFailed")}</Notice>}
          <p className="auth-note">{t("auth.secureNote")}</p>
          {status.basic_auth_enabled && <p className="auth-note">{t("auth.basicNote")}</p>}
        </section>
      </div>

      {termsOpen && (
        <div className="modal-layer" role="dialog" aria-modal="true" aria-label={t("auth.termsTitle")} data-testid="auth-terms-dialog">
          <button type="button" className="drawer-scrim" aria-label={t("common.close")} onClick={() => setTermsOpen(false)} />
          <div className="dialog auth-terms-dialog" ref={termsDialogRef} tabIndex={-1}>
            <div className="dialog-heading">
              <div>
                <h2>{t("auth.termsTitle")}</h2>
                <p>{termsDoc ? `Cobble ${termsDoc.version}` : ""}</p>
              </div>
            </div>
            {termsLoading && <Notice>{t("common.loading")}</Notice>}
            {termsError !== null && <ErrorNotice error={termsError} />}
            <pre className="legal-text" tabIndex={0} aria-label={t("auth.termsDialogAria")}>{termsDoc?.markdown || ""}</pre>
            <div className="dialog-actions">
              <Button variant="outline" size="sm" onClick={() => setLegalOpen(true)}>{t("auth.source")}</Button>
              <Button data-testid="auth-terms-accept" size="sm" disabled={termsDoc === null} onClick={acceptTermsNow}>{t("auth.termsAccept")}</Button>
            </div>
          </div>
        </div>
      )}
      <LegalDialog open={legalOpen} onClose={() => setLegalOpen(false)} />
    </div>
  );
}
