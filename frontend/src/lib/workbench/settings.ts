export function settingsUnavailable(): null { return null; }
export function saveSettings(): never { throw new Error("Workspace settings endpoints are not implemented. No settings were changed."); }
