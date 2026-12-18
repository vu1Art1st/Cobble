import { useEffect, useState } from "react";

import { CobbleApiError, streamTaskEvents } from "@/lib/api";
import type { TaskEvent } from "@/types/domain";
import { t } from "@/i18n";

export type StreamState = "idle" | "connecting" | "open" | "offline" | "error";

interface TaskEventsState {
  events: TaskEvent[];
  state: StreamState;
  error: string | null;
}

export function useTaskEvents(taskId: string | null, initialSeq: number): TaskEventsState {
  const [events, setEvents] = useState<TaskEvent[]>([]);
  const [state, setState] = useState<StreamState>("idle");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setEvents([]);
    setError(null);
    if (taskId === null) {
      setState("idle");
      return undefined;
    }

    const controller = new AbortController();
    let retryTimer: ReturnType<typeof setTimeout> | null = null;
    setState("connecting");

    const connect = async (): Promise<void> => {
      try {
        for await (const event of streamTaskEvents(taskId, initialSeq, controller.signal)) {
          setState("open");
          setEvents((current) => {
            const exists = current.some((item) => item.event_id === event.event_id);
            return exists ? current : [...current, event].sort((left, right) => left.seq - right.seq);
          });
        }
        if (!controller.signal.aborted) {
          setState("offline");
          retryTimer = setTimeout(() => void connect(), 1_500);
        }
      } catch (streamError) {
        if (controller.signal.aborted) {
          return;
        }
        if (streamError instanceof CobbleApiError) {
          setError(`${streamError.code}: ${streamError.message}`);
        } else if (streamError instanceof Error) {
          setError(streamError.message);
        } else {
          setError(t("legacy.taskEventsFailed"));
        }
        setState("error");
        retryTimer = setTimeout(() => void connect(), 2_500);
      }
    };

    void connect();
    return () => {
      controller.abort();
      if (retryTimer !== null) {
        clearTimeout(retryTimer);
      }
    };
  }, [initialSeq, taskId]);

  return { events, state, error };
}
