import { zh, type MessageKey } from "./zh";

export type { MessageKey };
export { zh };
export { errorMessage, hasErrorTranslation } from "./errors";

/** The workbench is zh-CN only in Phase 5; the dictionary structure allows an en.ts later. */
export const LOCALE = "zh-CN";

/** Browser time zone is the default; a workspace setting may override it later. */
export const UI_TIME_ZONE = (() => {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
})();

export function timeZoneLabel(): string {
  return UI_TIME_ZONE;
}

/**
 * Simple `{name}` interpolation. Unknown variables are left intact so a missing
 * value is visible instead of silently becoming "undefined".
 */
export function t(key: MessageKey, vars?: Record<string, string | number>): string {
  const template: string = zh[key];
  if (!vars) return template;
  return template.replace(/\{(\w+)\}/g, (match, name: string) =>
    Object.prototype.hasOwnProperty.call(vars, name) ? String(vars[name]) : match,
  );
}

/** Known backend enum value -> catalog message; unknown values stay verbatim. */
export function enumLabel(value: string | null | undefined): string {
  if (value === null || value === undefined || value === "") return t("common.notRecorded");
  const key = `enum.${value}` as MessageKey;
  return key in zh ? zh[key] : value;
}

export function formatDateTime(value: string | number | Date | null | undefined): string {
  if (value === null || value === undefined || value === "") return t("common.notRecorded");
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) return String(value);
  return new Intl.DateTimeFormat(LOCALE, {
    dateStyle: "medium",
    timeStyle: "short",
    timeZone: UI_TIME_ZONE,
  }).format(date);
}

export function formatNumber(value: number): string {
  return new Intl.NumberFormat(LOCALE).format(value);
}

export function formatTokens(value: number): string {
  return new Intl.NumberFormat(LOCALE, {
    notation: value > 9999 ? "compact" : "standard",
    maximumFractionDigits: 1,
  }).format(value);
}

/** Seconds / minutes / hours in the same unit spelling for both Tasks and Reports. */
export function formatElapsed(milliseconds: number): string {
  const seconds = Math.max(0, Math.round(milliseconds / 1000));
  if (seconds < 60) return t("tasks.duration.seconds", { seconds });
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return t("tasks.duration.minutes", { minutes, seconds: seconds % 60 });
  return t("tasks.duration.hours", { hours: Math.floor(minutes / 60), minutes: minutes % 60 });
}
