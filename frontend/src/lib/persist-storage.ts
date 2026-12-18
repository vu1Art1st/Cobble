import type { StateStorage } from "zustand/middleware";

/**
 * ADR-0032: persist under the Cobble key, but read the Cairn-era key once so a
 * returning operator keeps the selected view, theme and case. The old value is
 * copied to the new key rather than deleted; the alias is removed after the
 * deprecation window.
 */
export function migratingStorage(name: string, legacyName: string): StateStorage {
  const warn = () => console.warn(`${legacyName} is deprecated; migrated to ${name}.`);
  return {
    getItem: (key) => {
      try {
        const current = localStorage.getItem(key);
        if (current !== null) return current;
        const legacy = localStorage.getItem(legacyName);
        if (legacy === null) return null;
        localStorage.setItem(key, legacy);
        warn();
        return legacy;
      } catch {
        return null;
      }
    },
    setItem: (key, value) => {
      try {
        localStorage.setItem(key, value);
      } catch {
        /* Storage can be unavailable (private mode); state still lives in memory. */
      }
    },
    removeItem: (key) => {
      try {
        localStorage.removeItem(key);
      } catch {
        /* Nothing to remove when storage is unavailable. */
      }
    },
  };
}
