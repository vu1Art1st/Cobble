import type { TaskDetailDto, TaskDto } from "./contracts";
import { allPages, COMPATIBILITY_PATH, getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH, type RequestOptions } from "./http";
export const listTasks = (signal?: AbortSignal): Promise<TaskDto[]> => allPages(`${WORKBENCH_PATH}/tasks`, { environment: WORKBENCH_ENVIRONMENT }, signal);
/** The list projection is thin; the detail record is what carries can_* and the timestamps. */
export const getTask = (taskId: string, signal?: AbortSignal): Promise<TaskDetailDto> => getJson(`${COMPATIBILITY_PATH}/tasks/${taskId}`, { signal });
export type TaskControl = "pause" | "resume" | "cancel" | "retry";
/** A control transition. The backend answers with the task's new state and flags. */
export const controlTask = (taskId: string, action: TaskControl, options?: RequestOptions): Promise<TaskDetailDto> =>
  mutateJson("POST", `${COMPATIBILITY_PATH}/tasks/${taskId}/${action}`, undefined, options);
/** Execution-log intents; ADR-0031 says these are not the dual-graph fact source. */
export interface TaskIntentDto {
  id: string; task_id: string; sequence: number; lane: string; worker_role: string;
  tool: string; action: string; reason: string; arguments_sha256: string; status: string;
  tool_run_id: string | null; worker_session_id: string | null; worker_summary: string | null;
  error_code: string | null; created_at: string; started_at: string | null; finished_at: string | null;
}
export const listTaskIntents = (taskId: string, signal?: AbortSignal): Promise<TaskIntentDto[]> =>
  getJson<{ intents: TaskIntentDto[] }>(`${COMPATIBILITY_PATH}/tasks/${taskId}/intents${query({ limit: 200 })}`, { signal }).then(value => value.intents);
/**
 * "New conversation" is a new Task: the runtime binds a Session only when it has a
 * Context Plan and a first Turn, so there is no empty-Session route to call. The
 * Session appears with that first turn.
 */
export const createTask = (caseId: string, goal: string, options?: RequestOptions): Promise<TaskDetailDto> =>
  mutateJson("POST", `${COMPATIBILITY_PATH}/cases/${caseId}/tasks`, { goal }, options);
