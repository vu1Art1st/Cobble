import type { SessionDto } from "./contracts";
import { allPages, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listSessions = (signal?: AbortSignal): Promise<SessionDto[]> => allPages(`${WORKBENCH_PATH}/sessions`, { environment: WORKBENCH_ENVIRONMENT }, signal);
export function createSession(): never { throw new Error("POST /sessions is not implemented by the backend. No session was created."); }
export function sendMessage(): never { throw new Error("POST /sessions/{id}/turns and message history are not implemented. Your message was not sent."); }
