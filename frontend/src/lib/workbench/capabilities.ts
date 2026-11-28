import type { Capability } from "../workbench-types";
import type { WorkbenchApiError } from "./http";

/**
 * Capability detection for the Workbench backend.
 *
 * The Phase 3 brief forbids faking an unavailable backend surface, so the screen
 * needs to know which operations this backend actually serves. A probe is a real
 * request: an endpoint that answers means the capability exists, and one that
 * fails records the error code and the `request_id` the backend returned, so a
 * blocked control can quote both instead of guessing.
 */
export interface Probe {
  key: string;
  label: string;
  /** A real request that only succeeds when the capability is served. */
  probe: (signal?: AbortSignal) => Promise<unknown>;
  /** Where the capability is blocked when the probe fails. */
  endpoint: string;
  /** What a caller loses while it is blocked. */
  reason: string;
}

export async function detectCapabilities(probes: readonly Probe[], signal?: AbortSignal): Promise<Capability[]> {
  return Promise.all(
    probes.map(async ({ key, label, probe, endpoint, reason }): Promise<Capability> => {
      try {
        await probe(signal);
        return { key, label, available: true, endpoint, reason: "" };
      } catch (cause) {
        const error = cause as WorkbenchApiError;
        const identifier = typeof error?.code === "string" ? error.code : "client.unavailable";
        const requestId = typeof error?.requestId === "string" && error.requestId ? error.requestId : undefined;
        return {
          key,
          label,
          available: false,
          endpoint,
          reason: `${identifier}: ${reason}`,
          ...(requestId ? { requestId } : {}),
        };
      }
    }),
  );
}

/**
 * Surfaces this backend does not serve at all. They are declared rather than
 * probed, because there is no route to call: an operator-created Session and a
 * CandidateFlag/Submission write both need a core-side verb that does not exist
 * yet. Keeping them in one list means the moment the backend adds the route, the
 * declaration is deleted instead of quietly going stale.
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
