"use client";

import React, { useEffect, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import type { Evidence, ListResponse, Principal, Replay } from "@/lib/types";
import { Button, ErrorBox, Loading, Pill, fmtTime } from "./ui";
import { JsonBlock } from "./JsonBlock";
import HarViewer from "./HarViewer";
import ScreenshotAnnotator from "./ScreenshotAnnotator";

export default function EvidenceViewer({ evidenceId, onClose, sanitized = false, canReplay = true }: { evidenceId: string; onClose?: () => void; sanitized?: boolean; canReplay?: boolean }) {
  const [ev, setEv] = useState<Evidence | null>(null);
  const [error, setError] = useState("");
  const [replay, setReplay] = useState<Replay | null>(null);
  const [replayError, setReplayError] = useState("");
  const [busy, setBusy] = useState(false);
  const [principals, setPrincipals] = useState<Principal[]>([]);
  const [targetPrincipal, setTargetPrincipal] = useState("");

  useEffect(() => {
    let alive = true;
    setEv(null); setError("");
    api<Evidence>(`/api/evidence/${evidenceId}`)
      .then(e => { if (alive) setEv(e); })
      .catch(e => { if (alive) setError(errMessage(e)); });
    return () => { alive = false; };
  }, [evidenceId]);

  useEffect(() => {
    if (!replay || ["completed", "failed", "denied"].includes(replay.status)) return;
    const t = setInterval(() => {
      api<Replay>(`/api/replays/${replay.id}`).then(r => setReplay(r)).catch(() => {});
    }, 1200);
    return () => clearInterval(t);
  }, [replay]);

  useEffect(() => {
    if (!canReplay || sanitized) return;
    api<ListResponse<Principal>>(`/api/evidence/${evidenceId}/principals`).then(r => setPrincipals(r.items || [])).catch(() => {});
  }, [evidenceId, canReplay, sanitized]);
  const screenshotSrc = React.useMemo(() => {
    if (!ev || ev.method !== "SCREENSHOT") return "";
    const r = (ev.response || {}) as { body?: unknown; mime?: unknown };
    if (typeof r.body !== "string" || !r.body) return "";
    const mime = typeof r.mime === "string" && r.mime ? r.mime : "image/png";
    return `data:${mime};base64,${r.body}`;
  }, [ev]);
  const harPayload = React.useMemo(() => {
    if (!ev || sanitized || ev.method !== "HAR") return null;
    try {
      const body = (ev.response as { body?: unknown } | null)?.body;
      const parsed = typeof body === "string" ? JSON.parse(body) : body;
      return parsed && typeof parsed === "object" ? parsed : null;
    } catch { return null; }
  }, [ev, sanitized]);

  const startReplay = async () => {
    setBusy(true); setReplayError("");
    try {
      const body = targetPrincipal ? { principal_id: targetPrincipal } : {};
      const out = await api<{ replay_id: string; status: string }>(`/api/evidence/${evidenceId}/replay`, jsonInit("POST", body));
      setReplay({ id: out.replay_id, status: out.status } as Replay);
    } catch (e) { setReplayError(errMessage(e)); }
    finally { setBusy(false); }
  };

  if (error) return <ErrorBox message={error} />;
  if (!ev) return <Loading label="Loading evidence…" />;
  return (
    <div className="stack">
      <div className="row">
        <span className="pill pill-info">{ev.method || "?"}</span>
        <span className="mono" style={{ overflowWrap: "anywhere" }}>{ev.url || "(no url)"}</span>
        {ev.status_code ? <Pill tone={ev.status_code < 400 ? "ok" : "bad"}>{ev.status_code}</Pill> : null}
        <div className="spacer" />
        {onClose ? <Button variant="ghost" className="btn-sm" onClick={onClose}>close</Button> : null}
      </div>
      <div className="kv">
        <div><span>captured</span>{fmtTime(ev.captured_at)}</div>
        <div><span>source</span>{ev.source}</div>
        <div><span>size</span>{ev.size_bytes} bytes</div>
        <div><span>task</span><span className="mono small">{ev.task_id || "—"}</span></div>
        <div style={{ gridColumn: "1 / -1" }}><span>sha256</span><span className="mono small" style={{ overflowWrap: "anywhere" }}>{ev.sha256}</span></div>
      </div>
      {!sanitized && canReplay ? <div className="row">
        <select value={targetPrincipal} onChange={e => setTargetPrincipal(e.target.value)}><option value="">same identity</option>{principals.map(p => <option key={p.id} value={p.id}>as {p.name}</option>)}</select>
        <Button onClick={startReplay} disabled={busy}>{busy ? "Starting replay…" : "Replay through gate"}</Button>
        <span className="help">Replay as another principal to diff identity-dependent responses. The replay uses the same scope/approval gate.</span>
      </div> : sanitized ? <div className="notice">Sanitized evidence: raw request/response payloads and replay are hidden for this role.</div> : <div className="notice">Read-only evidence for this role.</div>}
      {replayError ? <ErrorBox message={replayError} /> : null}
      {replay ? (
        <div className="notice">
          Replay <span className="mono">{replay.id}</span>: <Pill tone={replay.status === "completed" ? "ok" : replay.status === "failed" || replay.status === "denied" ? "bad" : "warn"}>{replay.status}</Pill>
          {replay.status === "pending_approval" ? <> — waiting for a human in Approvals.</> : null}
          {replay.error ? <div className="error-box">{replay.error}</div> : null}
          {replay.diff ? <div className="kv" style={{marginTop:8}}>
            <div><span>status</span>{replay.diff.original_status} → {replay.diff.replay_status} {replay.diff.status_match ? <Pill tone="ok">match</Pill> : <Pill tone="warn">diff</Pill>}</div>
            <div><span>bytes</span>{replay.diff.original_bytes} → {replay.diff.replay_bytes} ({replay.diff.length_delta ?? 0})</div>
            <div><span>body hash</span>{replay.diff.body_hash_match ? <Pill tone="ok">match</Pill> : <Pill tone="warn">diff</Pill>}</div>
            <div><span>similarity</span>{Math.round((replay.diff.body_similarity || 0) * 100)}%</div>
          </div> : null}
          {replay.result_evidence_id ? <div style={{ marginTop: 8 }}><Button variant="ghost" className="btn-sm" onClick={() => { window.location.href = `/traffic?evidence=${replay.result_evidence_id}`; }}>Open replay evidence</Button></div> : null}
        </div>
      ) : null}
      {screenshotSrc ? <ScreenshotAnnotator
        evidenceId={ev.id}
        src={screenshotSrc}
        initial={ev.annotations || []}
        canEdit={canReplay && !sanitized}
        onSaved={(next) => setEv(next)}
      /> : null}
      {harPayload ? <HarViewer payload={harPayload} /> : null}
      {!sanitized && !harPayload ? (
        screenshotSrc ? (
          <details>
            <summary className="muted small">Raw request / response JSON</summary>
            <div><h3>Request</h3><JsonBlock value={ev.request} maxHeight={320} /></div>
            <div><h3>Response</h3><JsonBlock value={ev.response} maxHeight={420} /></div>
          </details>
        ) : (
          <><div><h3>Request</h3><JsonBlock value={ev.request} maxHeight={320} /></div><div><h3>Response</h3><JsonBlock value={ev.response} maxHeight={420} /></div></>
        )
      ) : null}
    </div>
  );
}
