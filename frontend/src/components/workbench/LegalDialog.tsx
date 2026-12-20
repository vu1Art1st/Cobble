import { useEffect, useState } from "react";
import { X } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Notice } from "@/components/workbench/Primitives";
import { authApi, type LegalManifest, type TermsDocument } from "@/lib/auth";
import { t } from "@/i18n";

/**
 * In-app reader for the notice / AGPL license / third-party notices /
 * provenance / brand rules documents surfaced by the BFF legal API.
 */
export function LegalDialog({ open, onClose }: { open: boolean; onClose: () => void }): JSX.Element | null {
  const [manifest, setManifest] = useState<LegalManifest | null>(null);
  const [terms, setTerms] = useState<TermsDocument | null>(null);
  const [tab, setTab] = useState("terms");
  const [error, setError] = useState<unknown>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!open) return;
    const controller = new AbortController();
    setLoading(true);
    setError(null);
    Promise.all([authApi.legalManifest(controller.signal), authApi.terms(controller.signal)])
      .then(([manifestValue, termsValue]) => {
        setManifest(manifestValue);
        setTerms(termsValue);
        setTab("terms");
      })
      .catch((cause: unknown) => {
        if (!controller.signal.aborted) setError(cause);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  if (!open) return null;
  const documents = manifest?.documents ?? [];
  const active = documents.find(document => document.key === tab);
  const fallbackTerms = tab === "terms" && !active && terms
    ? { key: "terms", title: t("auth.terms"), path: terms.document, markdown: terms.markdown, available: true }
    : null;
  const shown = active ?? fallbackTerms;

  return (
    <div className="modal-layer" role="dialog" aria-modal="true" aria-label={t("settings.openLegal")} data-testid="legal-dialog">
      <button type="button" className="drawer-scrim" aria-label={t("common.close")} onClick={onClose} />
      <div className="dialog legal-dialog">
        <div className="dialog-heading">
          <div>
            <h2>{t("settings.openLegal")}</h2>
            <p>{manifest ? `Cobble ${manifest.version} · ${manifest.build_id}` : ""}</p>
          </div>
          <Button variant="ghost" size="icon-sm" data-testid="legal-close" aria-label={t("common.close")} onClick={onClose}><X size={16} /></Button>
        </div>
        {error !== null && <ErrorNotice error={error} />}
        {loading && <Notice>{t("common.loading")}</Notice>}
        {manifest && (
          <div className="legal-tabs" role="tablist">
            {documents.map(document => (
              <button
                key={document.key}
                type="button"
                role="tab"
                aria-selected={tab === document.key}
                className={tab === document.key ? "active" : undefined}
                onClick={() => setTab(document.key)}
              >
                {document.title}
              </button>
            ))}
          </div>
        )}
        {manifest && (
          <p className="muted-copy">
            <a href={manifest.source_url || undefined} target="_blank" rel="noreferrer">
              {manifest.source_url ? t("settings.sourceRepo") : t("settings.sourceUnset")}
            </a>
          </p>
        )}
        {shown && (
          <>
            <p className="muted-copy"><code>{shown.path}</code></p>
            <pre className="legal-text" tabIndex={0}>{shown.markdown || t("auth.termsReadFailed")}</pre>
          </>
        )}
      </div>
    </div>
  );
}
