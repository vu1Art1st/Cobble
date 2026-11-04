import type { TaskDto } from "./contracts";
import { allPages, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listTasks = (signal?: AbortSignal): Promise<TaskDto[]> => allPages(`${WORKBENCH_PATH}/tasks`, { environment: WORKBENCH_ENVIRONMENT }, signal);
export function controlTask(): never { throw new Error("Task control endpoints are not implemented. The task was not changed."); }
