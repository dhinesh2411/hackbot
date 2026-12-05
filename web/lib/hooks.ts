"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { api, errMessage, getToken, sseUrl } from "./api";

export function useQueryParam(name: string): string {
  const [value, setValue] = useState("");
  useEffect(() => {
    const read = () => setValue(new URLSearchParams(window.location.search).get(name) || "");
    read();
    window.addEventListener("popstate", read);
    return () => window.removeEventListener("popstate", read);
  }, [name]);
  return value;
}

export function useDebounced<T>(value: T, ms = 300): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms);
    return () => clearTimeout(t);
  }, [value, ms]);
  return v;
}

interface ApiState<T> { data: T | null; loading: boolean; error: string; refresh: () => void }

export function useApi<T>(path: string | null, deps: unknown[] = []): ApiState<T> {
  const [data, setData] = useState<T | null>(null);
  const [loading, setLoading] = useState(Boolean(path));
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);
  const dataRef = useRef<T | null>(null);
  useEffect(() => { dataRef.current = data; }, [data]);
  const refresh = useCallback(() => setTick(t => t + 1), []);
  useEffect(() => {
    if (!path) { setData(null); dataRef.current = null; setLoading(false); setError(""); return; }
    let alive = true;
    // Stale-while-revalidate: only show a Loading placeholder on the first
    // load. Background ticks/SSE refreshes keep the current content mounted so
    // cards/lists do not collapse and re-expand on every event.
    if (dataRef.current === null) setLoading(true);
    api<T>(path)
      .then(d => { if (alive) { setData(d); dataRef.current = d; setError(""); } })
      .catch(e => { if (alive) setError(errMessage(e)); })
      .finally(() => { if (alive) setLoading(false); });
    return () => { alive = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [path, tick, ...deps]);
  return { data, loading, error, refresh };
}

export function useInterval(fn: () => void, ms: number, enabled = true) {
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => {
    if (!enabled) return;
    const t = setInterval(() => ref.current(), ms);
    return () => clearInterval(t);
  }, [ms, enabled]);
}

/**
 * EventSource with automatic reconnect. The callback is kept in a ref so a
 * re-render does not tear down the stream. Callers keep their own buffers, so a
 * reconnect never loses scroll position or requires a manual refresh.
 */
export function useSSE(
  path: string | null,
  eventNames: string[],
  onEvent: (type: string, data: unknown) => void,
  enabled = true,
  initialLastId = 0,
) {
  const [connected, setConnected] = useState(false);
  const cbRef = useRef(onEvent);
  cbRef.current = onEvent;
  const namesRef = useRef(eventNames);
  namesRef.current = eventNames;
  const lastIdRef = useRef(0);
  useEffect(() => {
    if (!path || !enabled || !getToken()) return;
    lastIdRef.current = initialLastId;
    let closed = false;
    let es: EventSource | null = null;
    let timer: ReturnType<typeof setTimeout> | null = null;
    const connect = () => {
      if (closed) return;
      es = new EventSource(sseUrl(path, lastIdRef.current));
      es.onopen = () => setConnected(true);
      es.onerror = () => {
        setConnected(false);
        es?.close();
        es = null;
        if (!closed) timer = setTimeout(connect, 2500);
      };
      for (const name of namesRef.current) {
        es.addEventListener(name, (ev) => {
          const e = ev as MessageEvent;
          if (e.lastEventId) {
            const n = Number(e.lastEventId);
            if (Number.isFinite(n) && n > lastIdRef.current) lastIdRef.current = n;
          }
          let data: unknown = e.data;
          try { data = JSON.parse(e.data); } catch {}
          cbRef.current(name, data);
        });
      }
      es.onmessage = (e) => {
        if (e.lastEventId) {
          const n = Number(e.lastEventId);
          if (Number.isFinite(n) && n > lastIdRef.current) lastIdRef.current = n;
        }
        let data: unknown = e.data;
        try { data = JSON.parse(e.data); } catch {}
        cbRef.current("message", data);
      };
    };
    connect();
    return () => {
      closed = true;
      setConnected(false);
      if (timer) clearTimeout(timer);
      es?.close();
    };
  }, [path, enabled, initialLastId]);
  return connected;
}

export function useClipboard() {
  const [copied, setCopied] = useState<string | null>(null);
  const copy = async (text: string, key = "default") => {
    try { await navigator.clipboard.writeText(text); setCopied(key); setTimeout(() => setCopied(null), 1500); } catch {}
  };
  return { copied, copy };
}
