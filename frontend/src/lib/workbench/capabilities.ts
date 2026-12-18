import type { Capability } from "../workbench-types";
import { t } from "@/i18n";

/**
 * Capability detection.
 *
 * The screen must not fake an unavailable backend surface, and it must not guess
 * either. Both are avoided by deriving each capability from a read the page has
 * already performed: a projection that loaded proves the route is served, a
 * projection that failed carries the backend's own code and `request_id`, and a
 * surface with nothing to read yet is reported as not exercised rather than as
 * blocked or working.
 *
 * Synthetic probes were tried and rejected. A probe that requests a fabricated id
 * to learn whether a route exists puts a `404` in the browser console and cannot
 * distinguish "no such resource" from "no such route", so it was neither quiet
 * nor correct.
 */
export interface Observation {
  key: string;
  label: string;
  /** The endpoint this capability lives on. */
  endpoint: string;
  /** What a caller loses when it is unavailable. */
  reason: string;
  /** `true` served, `false` refused, `null` nothing to read yet. */
  served: boolean | null;
  /** The backend's code and request id when it refused. */
  failure?: { code: string; requestId?: string };
}

export function deriveCapabilities(observations: readonly Observation[]): Capability[] {
  return observations.map(observation => {
    if (observation.served === null) {
      return {
        key: observation.key,
        label: observation.label,
        available: null,
        endpoint: observation.endpoint,
        reason: t("api.capability.notExercised", { reason: observation.reason }),
      };
    }
    if (observation.served) {
      return { key: observation.key, label: observation.label, available: true, endpoint: observation.endpoint, reason: "" };
    }
    const failure = observation.failure;
    return {
      key: observation.key,
      label: observation.label,
      available: false,
      endpoint: observation.endpoint,
      reason: failure ? `${failure.code}: ${observation.reason}` : observation.reason,
      ...(failure?.requestId ? { requestId: failure.requestId } : {}),
    };
  });
}

/**
 * Surfaces this backend does not serve at all. They are declared rather than
 * derived, because there is no route to call.
 *
 * Phase 4 emptied this list, and that is the point of keeping it: the three
 * declarations it held were discharged, not hidden.
 *
 * - `session.create` was **deleted as a decision**, not implemented. A Session is
 *   bound by the runtime on the first turn (contract §15.5), so "new conversation"
 *   creates a Task and no `POST /api/v1/workbench/sessions` will ever exist.
 * - `flag.candidate_write` and `flag.submission` were **deleted because the routes
 *   now exist** (contract §15.1) and the page calls them.
 *
 * The invariant stands: a surface is declared here only while no route serves it,
 * and an entry is deleted the moment one appears.
 */
export const DECLARED_BLOCKED: readonly { key: string; label: string; endpoint: string; reason: string }[] = [];

/**
 * Frontend-facing capabilities with no backend contract yet. They are listed in
 * Settings and in the docs, never faked with local state. Unlike
 * `DECLARED_BLOCKED` (which is about routes the backend deliberately does not
 * serve), these are product features waiting on a contract.
 */
export const UNAVAILABLE_FRONTEND: readonly {
  key: string;
  labelKey: "settings.unavailable.attachments";
  reasonKey: "settings.unavailable.attachmentsReason";
}[] = [
  {
    key: "session.attachments",
    labelKey: "settings.unavailable.attachments",
    reasonKey: "settings.unavailable.attachmentsReason",
  },
];
