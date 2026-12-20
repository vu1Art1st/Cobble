import { useEffect, useState, type MouseEvent } from "react";
import { t } from "@/i18n";

const COLLAPSE_KEY = "cobble.sidebarCollapsed";

function setCollapsed(collapsed: boolean): void {
  document.body.classList.toggle("sidebar-collapsed", collapsed);
  try {
    window.localStorage.setItem(COLLAPSE_KEY, collapsed ? "1" : "0");
  } catch {
    // Storage may be unavailable; the in-memory class still applies.
  }
}

/**
 * App-level accessibility helpers that do not belong to a single page:
 * - skip link to the main workbench content;
 * - Ctrl/Cmd+B to collapse/expand the application sidebar (the shell owns the
 *   user-menu path, so we skip when the user menu is open to avoid double toggle);
 * - a polite live region announcing the sidebar state.
 */
export function AppA11y(): JSX.Element {
  const [announcement, setAnnouncement] = useState("");
  useEffect(() => {
    try {
      if (window.localStorage.getItem(COLLAPSE_KEY) === "1") document.body.classList.add("sidebar-collapsed");
    } catch {
      // ignore
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.repeat || event.altKey || event.shiftKey) return;
      if (!(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== "b") return;
      const target = event.target as HTMLElement | null;
      if (target && (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName))) return;
      if (document.querySelector('[role="dialog"][aria-modal="true"]')) return;
      // WorkbenchShell toggles the sidebar itself while the user menu is open.
      if (document.querySelector('[data-testid="shell-user-panel"]')) return;
      event.preventDefault();
      const next = !document.body.classList.contains("sidebar-collapsed");
      setCollapsed(next);
      setAnnouncement(next ? t("shell.sidebarCollapsed") : t("shell.sidebarExpanded"));
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, []);
  const skip = (event: MouseEvent<HTMLAnchorElement>) => {
    event.preventDefault();
    const main = document.querySelector<HTMLElement>('[data-testid="main-content"]');
    if (!main) return;
    if (!main.hasAttribute("tabindex")) main.setAttribute("tabindex", "-1");
    main.focus({ preventScroll: true });
    main.scrollIntoView({ block: "start" });
  };
  return (
    <>
      <a className="skip-link" href="#main-content" data-testid="skip-link" onClick={skip}>{t("shell.skipToContent")}</a>
      <div className="sr-only" role="status" aria-live="polite" data-testid="a11y-announcer">{announcement}</div>
    </>
  );
}
