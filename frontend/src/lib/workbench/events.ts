import { request, WORKBENCH_PATH } from "./http";
export type StreamState = "polling" | "connecting" | "live" | "reconnecting";
export interface StreamEvent { event_id: string; stream_epoch: string; seq: number; type: string }
export function subscribeWorkbench(onChange: () => void, onState: (state: StreamState) => void, signal: AbortSignal): () => void {
  let stopped = false;
  let reader: ReadableStreamDefaultReader<Uint8Array> | undefined;
  let poll: ReturnType<typeof setInterval> | undefined;
  let retry: ReturnType<typeof setTimeout> | undefined;
  let controller: AbortController | undefined;
  let lastEventId = "";
  const seen = new Set<string>();
  const fallback = () => { onState("polling"); poll ??= setInterval(onChange, 15_000); };
  const connect = async () => {
    if (stopped) return;
    onState(lastEventId ? "reconnecting" : "connecting");
    controller = new AbortController();
    const abort = () => controller?.abort();
    signal.addEventListener("abort", abort, { once: true });
    try {
      const response = await request(`${WORKBENCH_PATH}/events`, { headers: { Accept: "text/event-stream", ...(lastEventId ? { "Last-Event-ID": lastEventId } : {}) }, cache: "no-store" }, { signal: controller.signal, timeoutMs: 60_000 });
      if (!response.body) throw new Error("SSE response body is unavailable");
      if (poll) { clearInterval(poll); poll = undefined; }
      onState("live");
      reader = response.body.getReader();
      let buffer = "";
      while (!stopped) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += new TextDecoder().decode(value, { stream: true });
        const frames = buffer.split(/\r?\n\r?\n/); buffer = frames.pop() ?? "";
        for (const frame of frames) {
          const data = frame.split(/\r?\n/).filter(line => line.startsWith("data:")).map(line => line.slice(5).trim()).join("\n");
          if (!data) continue;
          const event = JSON.parse(data) as StreamEvent;
          lastEventId = `${event.stream_epoch}:${event.seq}`;
          if (!seen.has(event.event_id)) { seen.add(event.event_id); onChange(); }
        }
      }
    } catch { /* Missing or disconnected streams use honest polling. */ }
    finally { signal.removeEventListener("abort", abort); }
    if (!stopped) {
      fallback();
      retry = setTimeout(() => { void connect(); }, 30_000);
    }
  };
  void connect();
  return () => { stopped = true; controller?.abort(); void reader?.cancel(); if (poll) clearInterval(poll); if (retry) clearTimeout(retry); };
}
