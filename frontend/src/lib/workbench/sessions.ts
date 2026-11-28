import type { SessionDetailDto, SessionDto, TurnDto, TurnMessageDto } from "./contracts";
import { allPages, COMPATIBILITY_PATH, getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH, type RequestOptions } from "./http";

export const listSessions = (signal?: AbortSignal): Promise<SessionDto[]> => allPages(`${WORKBENCH_PATH}/sessions`, { environment: WORKBENCH_ENVIRONMENT }, signal);
/** Session detail carries the title, the turn count and the real usage. */
export const getSession = (sessionId: string, signal?: AbortSignal): Promise<SessionDetailDto> => getJson(`${COMPATIBILITY_PATH}/sessions/${sessionId}`, { signal });
export const renameSession = (sessionId: string, title: string, options?: RequestOptions): Promise<SessionDetailDto> =>
  mutateJson("PATCH", `${COMPATIBILITY_PATH}/sessions/${sessionId}`, { title }, options);
export const listSessionTurns = (sessionId: string, signal?: AbortSignal): Promise<TurnDto[]> =>
  getJson<{ turns: TurnDto[] }>(`${COMPATIBILITY_PATH}/sessions/${sessionId}/turns${query({ limit: 200 })}`, { signal }).then(value => value.turns);
export const listTaskTurns = (taskId: string, signal?: AbortSignal): Promise<TurnDto[]> =>
  getJson<{ turns: TurnDto[] }>(`${COMPATIBILITY_PATH}/tasks/${taskId}/turns${query({ limit: 200 })}`, { signal }).then(value => value.turns);
export const getTurn = (turnId: string, signal?: AbortSignal): Promise<TurnDto> => getJson(`${COMPATIBILITY_PATH}/turns/${turnId}`, { signal });
export const listTurnMessages = (turnId: string, signal?: AbortSignal): Promise<TurnMessageDto[]> =>
  getJson<{ messages: TurnMessageDto[] }>(`${COMPATIBILITY_PATH}/turns/${turnId}/messages`, { signal }).then(value => value.messages);
/**
 * Submit one operator message. The runtime binds a Session to a Task, so a
 * message is a turn on the session's task; this is the real conversation path.
 */
export const sendMessage = (taskId: string, userRequest: string, options?: RequestOptions): Promise<TurnDto> =>
  mutateJson("POST", `${COMPATIBILITY_PATH}/tasks/${taskId}/turns`, { role: "planner", user_request: userRequest }, options);
/** Ask the runtime to stop the running turn. Settlement is the runtime's call. */
export const cancelTurn = (turnId: string, options?: RequestOptions): Promise<TurnDto> =>
  mutateJson("POST", `${COMPATIBILITY_PATH}/turns/${turnId}/cancel`, undefined, options);
/**
 * Session creation has no backend route: the runtime binds a Session only when it
 * has a Context Plan and a Turn, so an operator-created empty Session would be a
 * fact with no execution behind it. Reported as a capability, never faked.
 */
export const createSessionUnsupported = "POST /api/v1/workbench/sessions";
