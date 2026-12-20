/** Small local UI preferences (browser-local, immediate effect). */

export type SendKeyMode = "enter" | "ctrl";

const SEND_KEY_STORAGE = "cobble.sendKey";
export const SEND_KEY_EVENT = "cobble:sendkey";

export function getSendKeyMode(): SendKeyMode {
  try {
    return window.localStorage.getItem(SEND_KEY_STORAGE) === "ctrl" ? "ctrl" : "enter";
  } catch {
    return "enter";
  }
}

export function setSendKeyMode(mode: SendKeyMode): void {
  try {
    window.localStorage.setItem(SEND_KEY_STORAGE, mode);
  } catch {
    // ignore
  }
  window.dispatchEvent(new CustomEvent(SEND_KEY_EVENT, { detail: mode }));
}
