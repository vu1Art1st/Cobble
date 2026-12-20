import { useEffect, useRef, type RefObject } from "react";

/**
 * Modal focus management shared by every hand-rolled dialog in the workbench:
 * - moves focus into the dialog on open and restores it on close;
 * - traps Tab/Shift+Tab inside the dialog;
 * - closes on Escape (only for the top-most dialog in a stack);
 * - keeps nested dialogs (e.g. legal reader inside the terms dialog) working.
 *
 * The container should carry tabIndex={-1} so focus can fall back to it when it
 * has no focusable children.
 */
const FOCUSABLE = [
  "a[href]",
  "button:not([disabled])",
  "input:not([disabled]):not([type=\"hidden\"])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  "[tabindex]:not([tabindex=\"-1\"])",
  "summary",
].join(",");

interface StackEntry {
  close: () => void;
  container: () => HTMLElement | null;
}

const stack: StackEntry[] = [];

function visibleFocusable(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE)).filter(element => {
    if (element.hasAttribute("disabled") || element.getAttribute("aria-hidden") === "true") return false;
    return element.getClientRects().length > 0;
  });
}

export function useModalFocus(open: boolean, onClose: () => void, containerRef: RefObject<HTMLElement | null>): void {
  const closeRef = useRef(onClose);
  closeRef.current = onClose;
  useEffect(() => {
    if (!open) return undefined;
    const entry: StackEntry = { close: () => closeRef.current(), container: () => containerRef.current };
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    stack.push(entry);
    const focusInitial = () => {
      const container = containerRef.current;
      if (!container || !container.isConnected) return;
      const items = visibleFocusable(container);
      const target = items[0] ?? container;
      target.focus({ preventScroll: true });
    };
    const frame = window.requestAnimationFrame(focusInitial);
    const onKeyDown = (event: KeyboardEvent) => {
      if (stack[stack.length - 1] !== entry) return;
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        closeRef.current();
        return;
      }
      if (event.key !== "Tab") return;
      const container = containerRef.current;
      if (!container) return;
      const items = visibleFocusable(container);
      if (items.length === 0) {
        event.preventDefault();
        container.focus({ preventScroll: true });
        return;
      }
      const first = items[0];
      const last = items[items.length - 1];
      const active = document.activeElement;
      if (event.shiftKey) {
        if (active === first || active === container || !(active instanceof Node) || !container.contains(active)) {
          event.preventDefault();
          last.focus();
        }
      } else if (active === last || !(active instanceof Node) || !container.contains(active)) {
        event.preventDefault();
        first.focus();
      }
    };
    document.addEventListener("keydown", onKeyDown, true);
    return () => {
      window.cancelAnimationFrame(frame);
      document.removeEventListener("keydown", onKeyDown, true);
      const index = stack.indexOf(entry);
      if (index >= 0) stack.splice(index, 1);
      if (previous && previous.isConnected) previous.focus({ preventScroll: true });
    };
  }, [open, containerRef]);
}
