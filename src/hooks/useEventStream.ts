import { useEffect, useRef, useState } from 'react';

export interface StreamEvent {
  seq: number;
  type: string;
  data: unknown;
}

export interface EventStreamState {
  connected: boolean;
  lastSeq: number;
  lastEvent: StreamEvent | null;
}

/**
 * Authenticated fetch-based SSE client for GET /api/events.
 * EventSource cannot attach custom Authorization Bearer headers, so we stream via fetch + ReadableStream
 * with Last-Event-ID replay, AbortController cancellation, visibility pause, and exponential backoff.
 */
export function useEventStream(token: string | null, enabled: boolean): EventStreamState {
  const [state, setState] = useState<EventStreamState>({
    connected: false,
    lastSeq: 0,
    lastEvent: null,
  });
  const lastSeqRef = useRef(0);

  useEffect(() => {
    lastSeqRef.current = 0;
    if (!token || !enabled) {
      setState((prev) =>
        prev.connected || prev.lastSeq !== 0 || prev.lastEvent !== null
          ? { connected: false, lastSeq: 0, lastEvent: null }
          : prev,
      );
      return;
    }
    setState({ connected: false, lastSeq: 0, lastEvent: null });
    let cancelled = false;
    let activeController: AbortController | null = null;
    let retryTimer: number | null = null;
    let backoffMs = 1000;

    const clearRetry = () => {
      if (retryTimer !== null) {
        window.clearTimeout(retryTimer);
        retryTimer = null;
      }
    };

    const scheduleReconnect = () => {
      if (cancelled || document.visibilityState === 'hidden') return;
      clearRetry();
      const delay = backoffMs;
      backoffMs = Math.min(backoffMs * 2, 30000);
      retryTimer = window.setTimeout(() => {
        void connect();
      }, delay);
    };

    const connect = async () => {
      if (cancelled || document.visibilityState === 'hidden') return;
      activeController?.abort();
      const controller = new AbortController();
      activeController = controller;
      const headers: Record<string, string> = {
        Authorization: `Bearer ${token}`,
        Accept: 'text/event-stream',
      };
      if (lastSeqRef.current > 0) {
        headers['Last-Event-ID'] = String(lastSeqRef.current);
      }

      try {
        const res = await fetch('/api/events', {
          method: 'GET',
          headers,
          signal: controller.signal,
          cache: 'no-store',
        });
        if (res.status === 404 || res.status === 401 || res.status === 403) {
          if (!cancelled) setState((prev) => ({ ...prev, connected: false }));
          return;
        }
        if (!res.ok || !res.body) {
          throw new Error(`SSE HTTP ${res.status}`);
        }
        backoffMs = 1000;
        if (!cancelled) setState((prev) => ({ ...prev, connected: true }));

        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';

        while (!cancelled) {
          const { value, done } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });
          // Normalize CRLF and lone CR (deferring a trailing CR in case LF arrives in the next chunk).
          buffer = buffer.replaceAll(/\r\n|\r(?!$)/g, '\n');
          const frames = buffer.split('\n\n');
          buffer = frames.pop() ?? '';

          for (const frame of frames) {
            if (!frame || frame.startsWith(':')) continue;
            let evId = 0;
            let evType = 'message';
            const dataLines: string[] = [];
            for (const line of frame.split('\n')) {
              if (line.startsWith('id:')) {
                const parsed = Number.parseInt(line.slice(3).trim(), 10);
                if (Number.isFinite(parsed) && parsed > 0) evId = parsed;
              } else if (line.startsWith('event:')) {
                evType = line.slice(6).trim();
              } else if (line.startsWith('data:')) {
                dataLines.push(line.slice(5).trim());
              }
            }
            if (dataLines.length === 0) continue;
            let payload: unknown = dataLines.join('\n');
            try {
              payload = JSON.parse(payload as string);
            } catch {
              // Keep raw string when server emits non-JSON data
            }
            if (evId > lastSeqRef.current) lastSeqRef.current = evId;
            if (!cancelled) {
              setState({
                connected: true,
                lastSeq: lastSeqRef.current,
                lastEvent: { seq: evId, type: evType, data: payload },
              });
            }
          }
        }
      } catch (err) {
        if (err instanceof DOMException && err.name === 'AbortError') return;
      }
      if (!cancelled) {
        setState((prev) => ({ ...prev, connected: false }));
        scheduleReconnect();
      }
    };

    const onVisibility = () => {
      if (document.visibilityState === 'hidden') {
        clearRetry();
        activeController?.abort();
        setState((prev) => ({ ...prev, connected: false }));
      } else {
        backoffMs = 1000;
        void connect();
      }
    };

    document.addEventListener('visibilitychange', onVisibility);
    void connect();

    return () => {
      cancelled = true;
      clearRetry();
      activeController?.abort();
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [token, enabled]);

  return state;
}
