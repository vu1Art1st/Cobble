import { useEffect } from "react";
import { prefersReducedMotion } from "@/lib/theme";
import { t } from "@/i18n";

/**
 * Cobble-branded boot splash. Shown on hard page load, login success and
 * logout — never on SPA route changes. Skippable with Esc/click and shortened
 * to 600ms under prefers-reduced-motion.
 */
export function BootSplash({ onDone }: { onDone: () => void }): JSX.Element {
  useEffect(() => {
    const duration = prefersReducedMotion() ? 600 : 2000;
    const timer = window.setTimeout(onDone, duration);
    const skip = (event: KeyboardEvent) => {
      if (event.key === "Escape") onDone();
    };
    window.addEventListener("keydown", skip);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("keydown", skip);
    };
  }, [onDone]);
  return (
    <div
      className="boot-splash"
      data-testid="boot-splash"
      role="status"
      aria-label={t("splash.label")}
      onClick={onDone}
    >
      <div className="boot-splash-inner">
        <div className="boot-mark" aria-hidden="true">
          <span />
          <span />
          <span />
        </div>
        <strong className="boot-wordmark">Cobble</strong>
        <span className="boot-label">{t("splash.label")}</span>
        <div className="boot-progress" aria-hidden="true"><span /></div>
        <button type="button" className="boot-skip" onClick={onDone}>{t("shell.skipSplash")}</button>
      </div>
    </div>
  );
}
