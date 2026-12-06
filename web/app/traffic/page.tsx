"use client";

import React, { useMemo } from "react";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi, useQueryParam } from "@/lib/hooks";
import type { Evidence, ListResponse, Task } from "@/lib/types";
import EvidenceViewer from "@/components/EvidenceViewer";
import { Button, Card, EmptyState, ErrorBox, Loading, PageHeader, Pill, fmtTime, truncate } from "@/components/ui";

export default function TrafficPage() {
  const { selected } = useEngagement();
  const { role } = useAuth();
  const [sanitized, setSanitized] = React.useState(role === "blue");
  React.useEffect(() => { if (role === "blue") setSanitized(true); }, [role]);
  const evidenceParam = useQueryParam("evidence");
  const [q, setQ] = React.useState("");
  const [method, setMethod] = React.useState("");
  const [tick, setTick] = React.useState(0);
  const [open, setOpen] = React.useState<string | null>(evidenceParam || null);

  React.useEffect(() => { if (evidenceParam) setOpen(evidenceParam); }, [evidenceParam]);

  const path = selected ? `/api/evidence?engagement_id=${selected.id}&limit=200${method ? `&method=${method}` : ""}${q ? `&q=${encodeURIComponent(q)}` : ""}${sanitized ? "&sanitized=1" : ""}&_=${tick}` : null;
  const items = useApi<ListResponse<Evidence>>(path);
  const tasks = useApi<ListResponse<Task>>(selected ? `/api/tasks?engagement_id=${selected.id}&limit=200` : null);
  const taskMap = useMemo(() => new Map((tasks.data?.items || []).map(t => [t.id, t])), [tasks.data]);

  if (!selected) return <EmptyState title="Select an engagement" hint="Traffic is scoped to the engagement in the top bar." />;

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Traffic" description={<>Captured HTTP evidence for <strong>{selected.name}</strong>. Replays go back through the same gate. <strong>Coverage boundary:</strong> shell and CLI-tool traffic is not captured here; see tool-call logs for those commands.</>}
        actions={<Button variant="ghost" onClick={() => setTick(t => t + 1)}>Refresh</Button>} />
      <Card>
        <div className="row">
          <select value={method} onChange={e => setMethod(e.target.value)}><option value="">all methods</option>{["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"].map(m => <option key={m} value={m}>{m}</option>)}</select>
          <input placeholder="search URL…" value={q} onChange={e => setQ(e.target.value)} style={{ minWidth: 300 }} />
          <label className="checkline"><input type="checkbox" checked={sanitized} onChange={e => { if (role !== "blue") setSanitized(e.target.checked); }} disabled={role === "blue"} /> sanitized view</label>
          <div className="spacer" />
          <span className="muted small">{items.data?.total ?? 0} captures</span>
        </div>
      </Card>
      <Card>
        {items.loading ? <Loading /> : null}
        {items.error ? <ErrorBox message={items.error} /> : null}
        {!items.loading && !items.error && (items.data?.items || []).length === 0 ? <EmptyState title="No traffic yet" hint="An approved hackbot_http_request writes evidence here." /> : null}
        {(items.data?.items || []).length ? (
          <div className="table-wrap">
            <table>
              <thead><tr><th>Method</th><th>URL</th><th>Status</th><th>Task</th><th>Captured</th><th>Size</th></tr></thead>
              <tbody>
                {(items.data?.items || []).map(ev => (
                  <tr key={ev.id} style={{ cursor: "pointer" }} onClick={() => setOpen(ev.id)}>
                    <td><span className="pill pill-info">{ev.method || "?"}</span></td>
                    <td className="mono" style={{ overflowWrap: "anywhere", maxWidth: 600 }}>{truncate(ev.url, 160)}</td>
                    <td>{ev.status_code ? <Pill tone={ev.status_code < 400 ? "ok" : "bad"}>{ev.status_code}</Pill> : "—"}</td>
                    <td className="small">{ev.task_id ? <a href={`/tasks/detail?id=${ev.task_id}`} onClick={e => e.stopPropagation()}>{truncate(taskMap.get(ev.task_id)?.goal || ev.task_id, 70)}</a> : "—"}</td>
                    <td className="muted small">{fmtTime(ev.captured_at)}</td>
                    <td className="muted small">{ev.size_bytes} B</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : null}
      </Card>
      {open ? (
        <div className="drawer-backdrop" onClick={() => setOpen(null)}>
          <aside className="drawer" onClick={e => e.stopPropagation()}>
            <EvidenceViewer evidenceId={open} onClose={() => setOpen(null)} sanitized={role === "blue" || sanitized} canReplay={role === "admin" || role === "offense"} />
          </aside>
        </div>
      ) : null}
    </div>
  );
}
