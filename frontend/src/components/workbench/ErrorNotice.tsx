import { AlertCircle, RotateCcw, X } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { errorDetails, errorText } from "@/lib/workbench/error";
import { t } from "@/i18n";

/**
 * One error presentation for every page: the product message comes from the
 * backend `code`, while the raw `message`, `hint`, `request_id` and `code`
 * live in the technical-details fold. `message` text is never parsed to decide
 * the product copy.
 */
export function ErrorNotice({
  error,
  retry,
  dismiss,
  testId = "error-notice",
}: {
  error: unknown;
  retry?: () => void;
  dismiss?: () => void;
  testId?: string;
}) {
  const details = errorDetails(error);
  const valueOrMissing = (value: string | null) => value ?? t("error.notReturned");
  return (
    <div className="notice notice-error error-notice" role="alert" data-testid={testId}>
      <AlertCircle size={16} />
      <div className="error-notice-body">
        <strong data-testid="error-message">{errorText(error)}</strong>
        <details className="error-details" data-testid="error-details">
          <summary>{t("common.details")}</summary>
          <dl className="error-detail-grid">
            <dt>{t("error.code")}</dt>
            <dd>
              <code data-testid="error-code">{valueOrMissing(details.code)}</code>
            </dd>
            <dt>{t("error.message")}</dt>
            <dd>
              <code data-testid="error-raw-message">{valueOrMissing(details.message)}</code>
            </dd>
            <dt>{t("error.hint")}</dt>
            <dd>
              <code data-testid="error-hint">{valueOrMissing(details.hint)}</code>
            </dd>
            <dt>{t("error.requestId")}</dt>
            <dd>
              <code data-testid="error-request-id">{valueOrMissing(details.requestId)}</code>
            </dd>
          </dl>
        </details>
        {(retry || dismiss) && (
          <div className="error-notice-actions">
            {retry && (
              <Button size="sm" variant="outline" data-testid="error-retry" onClick={retry}>
                <RotateCcw size={14} />
                {t("common.retry")}
              </Button>
            )}
            {dismiss && (
              <Button size="sm" variant="ghost" data-testid="error-dismiss" onClick={dismiss} aria-label={t("error.dismiss")}>
                <X size={14} />
                {t("common.dismiss")}
              </Button>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
