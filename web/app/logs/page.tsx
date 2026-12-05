"use client";

import React, { useEffect, useRef, useState } from "react";
import { useEngagement } from "@/lib/engagement";
import { useApi, useDebounced, useSSE } from "@/lib/hooks";
import type { ListResponse, LogEntry, Task } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Loading, PageHeader, Pill, fmtTime, truncate } from "@/components/ui";

export default function LogsPage() {
  const { selected } = useEngagement();
  const [level, setLevel] = useState("info");
  const [q, setQ] = useState("");
  const search = useDebounced(q, 300);
  const [taskId, setTaskId] = useState("");
  const [tail, setTail] = useState(true);
  const [entries, setEntries] = useState<LogEntry[]>([]);
  const box = useRef<HTMLDivElement>(null);
  const stick = useRef(true);

  const tasks = useApi<ListResponse<Task>>(selected ? `/api/tasks?engagement_id=${selected.id}&limit=200` : null);
  const query = new URLSearchParams();
  if (selected) query.set("engagement_id", selected.id);
  if (level) query.set("level", level);
  if (search) query.set("q", search);
  if (taskId) query.set("task_id", taskId);
  const path = `/api/logs?${query.toString()}&limit=800`;
  const logs = useApi<{ items: LogEntry[]; total: number }>(path);
  const initialSeq = (logs.data?.items || []).reduce((m, e) => Math.max(m, e.seq || 0), 0);

  useEffect(() => {
    setEntries(logs.data?.items || []);
    stick.current = true;
    requestAnimationFrame(() => { if (box.current) box.current.scrollTop = box.current.scrollHeight; });
  }, [logs.data]);

  const connected = useSSE(tail ? `/api/logs/stream?${query.toString()}` : null, ["log"], (_type, data) => {
    const e = data as LogEntry;
    setEntries(prev => {
      const merged = [...prev.filter(x => x.seq !== e.seq), e];
      merged.sort((a, b) => (a.seq || 0) - (b.seq || 0));
      return merged.slice(-1000);
    });
  }, tail && Boolean(selected), initialSeq);

  useEffect(() => {
    if (stick.current && box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [entries]);

  const onScroll = () => {
    const el = box.current;
    if (el) stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
  };

  if (!selected) return <EmptyState title="Select an engagement" hint="The log view is scoped to the engagement in the top bar." />;

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Logs" description={<>Backend log ring for <strong>{selected.name}</strong>. Tail mode reconnects automatically; scroll position is preserved when you are reading history.</>}
        actions={<Button variant="ghost" onClick={() => { setTail(t => !t); }}>{tail ? "Pause tail" : "Resume tail"}</Button>} />
      <Card>
        <div className="row">
          <select value={level} onChange={e => setLevel(e.target.value)}>
            <option value="debug">debug+</option><option value="info">info+</option><option value="warn">warn+</option><option value="error">error</option>
          </select>
          <input placeholder="search message/attrs…" value={q} onChange={e => setQ(e.target.value)} style={{ minWidth: 280 }} />
          <select value={taskId} onChange={e => setTaskId(e.target.value)}><option value="">all tasks</option>{(tasks.data?.items || []).map(t => <option key={t.id} value={t.id}>{truncate(t.goal, 80)}</option>)}</select>
          <label className="checkline"><input type="checkbox" checked={tail} onChange={e => setTail(e.target.checked)} /> tail</label>
          <div className="spacer" />
          <span className="muted small"><span className={"live-dot" + (connected ? "" : " off")} /> {tail ? (connected ? "streaming" : "reconnecting") : "paused"} · {entries.length} lines</span>
        </div>
      </Card>
      <Card>
        {logs.loading ? <Loading /> : null}
        {logs.error ? <ErrorBox message={logs.error} /> : null}
        {!logs.loading && entries.length === 0 ? <EmptyState title="No log lines" hint="Change the level filter or start a task." /> : null}
        <div className="logs" ref={box} onScroll={onScroll}>
          {entries.map((e, i) => (
            <div key={(e as { seq?: number }).seq ?? `${e.time}-${e.level}-${i}`} className="log-row">
              <span className="log-time">{new Date(e.time).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" })}</span>
              <span className={"log-level " + e.level}>{e.level}</span>
              <span className="log-msg">{e.message}</span>
              {e.attrs && Object.keys(e.attrs).length ? <span className="log-attrs">{Object.entries(e.attrs).map(([k, v]) => `${k}=${typeof v === "string" ? v : JSON.stringify(v)}`).join("  ")}</span> : null}
            </div>
          ))}
        </div>
        <p className="help">Ring buffer: 2,000 lines. Full JSON remains in the container stdout log.</p>
      </Card>
    </div>
  );
}
