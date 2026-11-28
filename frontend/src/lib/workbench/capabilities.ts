import type { Capability } from "../workbench-types";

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
        reason: `not exercised yet: ${observation.reason}`,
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
 * derived, because there is no route to call: an operator-created Session and a
 * CandidateFlag/Submission write both need a core-side verb that does not exist
 * yet. Keeping them in one list means the moment a route appears, the declaration
 * is deleted instead of quietly going stale.
 */
export const DECLARED_BLOCKED: readonly { key: string; label: string; endpoint: string; reason: string }[] = [
  {
    key: "session.create",
    label: "Create a Session",
    endpoint: "POST /api/v1/workbench/sessions",
    reason:
      "the runtime binds a Session only when it has a Context Plan and a Turn, so an operator-created empty Session would be a fact with no execution behind it",
  },
  {
    key: "flag.candidate_write",
    label: "Confirm, ground or reject a CandidateFlag",
    endpoint: "POST /api/v1/challenges/{challenge_id}/candidates",
    reason: "grounding requires core's replay provider and the orchestrator verification path",
  },
  {
    key: "flag.submission",
    label: "Submit a flag",
    endpoint: "POST /api/v1/challenges/{challenge_id}/submissions",
    reason: "verification stays with the runtime until a core-side verb reports the real outcome",
  },
];
