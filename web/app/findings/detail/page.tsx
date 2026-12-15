"use client";

import React, { useEffect, useMemo, useState } from "react";
import { api, downloadFile, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useApi, useInterval, useQueryParam } from "@/lib/hooks";
import type { AttackCatalog, FindingDetail, FindingRetest, Graph, H1SearchResponse, HumanPOC, ListResponse, ProcessingNode, Task } from "@/lib/types";
import EvidenceViewer from "@/components/EvidenceViewer";
import { JsonBlock } from "@/components/JsonBlock";
import { Button, Card, EmptyState, ErrorBox, Loading, PageHeader, Pill, StatusPill, fmtTime, truncate } from "@/components/ui";

interface Step { kind: string; text: string }
const ALL_STATUSES = ["open", "assigned", "patched", "retest_requested", "verified_fixed", "reopened", "unverified", "verified", "fixed", "wont_fix"];

function nodeText(n: ProcessingNode): string {
  const c = (n.content || {}) as Record<string, unknown>;
  switch (n.type) {
    case "goal": return String(c.goal || "goal");
    case "intent": return String(c.goal || "intent") + (c.rationale ? " — " + String(c.rationale) : "");
    case "fact": return String(c.claim || "fact");
    case "hint": return String(c.text || "hint");
    case "finding": return String(c.title || "finding");
    default: return JSON.stringify(n.content);
  }
}

function buildChain(graph: Graph | null, finding: FindingDetail): Step[] {
  if (!graph) return [{ kind: "finding", text: `[${finding.severity.toUpperCase()}] ${finding.title}` }];
  const nodes = new Map(graph.nodes.map(n => [n.id, n]));
  const incoming = new Map<string, string[]>();
  for (const e of graph.edges) { const arr = incoming.get(e.to_node_id) || []; arr.push(e.from_node_id); incoming.set(e.to_node_id, arr); }
  const goal = graph.nodes.find(n => n.type === "goal");
  const steps: Step[] = [];
  if (goal) steps.push({ kind: "goal", text: nodeText(goal) });
  let intentId: string | null = null;
  if (finding.node_id) {
    let cur: string | null = finding.node_id;
    const rev: ProcessingNode[] = [];
    const seen = new Set<string>();
    while (cur && !seen.has(cur)) {
      seen.add(cur);
      const n = nodes.get(cur);
      if (n) { if (n.type === "intent") intentId = n.id; rev.push(n); }
      const parents: string[] = incoming.get(cur) || [];
      cur = parents[0] || null;
    }
    for (const n of rev.reverse()) if (n.type !== "goal") steps.push({ kind: n.type, text: nodeText(n) });
  }
  if (intentId) for (const e of graph.edges) {
    if (e.from_node_id !== intentId) continue;
    const n = nodes.get(e.to_node_id);
    if (n && (n.type === "fact" || n.type === "hint")) steps.push({ kind: n.type, text: nodeText(n) });
  }
  steps.push({ kind: "finding", text: `[${finding.severity.toUpperCase()}] ${finding.title}` });
  return steps;
}

export default function FindingDetailPage() {
  const id = useQueryParam("id");
  const { role, user } = useAuth();
  const [sanitized, setSanitized] = useState(role === "blue");
  const finding = useApi<FindingDetail>(id ? `/api/findings/${id}${sanitized ? "?sanitized=1" : ""}` : null);
  const canReadTask = role === "admin" || role === "offense" || role === "dfir";
  const task = useApi<Task>(finding.data && canReadTask ? `/api/tasks/${finding.data.task_id}` : null);
  const graph = useApi<Graph>(finding.data && canReadTask ? `/api/tasks/${finding.data.task_id}/graph` : null);
  const retests = useApi<ListResponse<FindingRetest>>(id ? `/api/findings/${id}/retests` : null);
  const catalog = useApi<AttackCatalog>("/api/attack/techniques");
  const poc = useApi<HumanPOC>(id ? `/api/findings/${id}/poc` : null);
  const [tick, setTick] = useState(0);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState("");
  const [severity, setSeverity] = useState("");
  const [detected, setDetected] = useState("unknown");
  const [assigned, setAssigned] = useState("");
  const [techniques, setTechniques] = useState("");
  const [notes, setNotes] = useState("");
  const [cvssVector, setCvssVector] = useState("");
  const [cvssScore, setCvssScore] = useState("");
  const [vrt, setVrt] = useState("");
  const [cwe, setCwe] = useState("");
  const [remediation, setRemediation] = useState("");
  const [verify, setVerify] = useState<any>(null);
  const [verifyError, setVerifyError] = useState("");
  const [verifyBusy, setVerifyBusy] = useState(false);
  const [h1, setH1] = useState<H1SearchResponse | null>(null);
  const [h1Busy, setH1Busy] = useState(false);

  useEffect(() => { if (role === "blue") setSanitized(true); }, [role]);
  useEffect(() => {
    if (!finding.data) return;
    setStatus(finding.data.status); setSeverity(finding.data.severity);
    setDetected(finding.data.detected || "unknown"); setAssigned(finding.data.assigned_to || "");
    setTechniques((finding.data.technique_ids || []).join(", ")); setNotes(finding.data.incident_notes || "");
    setCvssVector(finding.data.cvss_vector || "");
    setCvssScore(finding.data.cvss_score === null || finding.data.cvss_score === undefined ? "" : String(finding.data.cvss_score));
    setVrt(finding.data.vrt || ""); setCwe(finding.data.cwe || ""); setRemediation(finding.data.remediation || "");
  }, [finding.data]);
  const anyRunning = (retests.data?.items || []).some(r => r.status === "running");
  useInterval(() => { retests.refresh(); finding.refresh(); }, 2500, anyRunning);
  const chain = useMemo(() => finding.data ? buildChain(graph.data, finding.data) : [], [graph.data, finding.data]);
  const latest = retests.data?.items?.[0];
  const techMap = useMemo(() => new Map((catalog.data?.items || []).map(t => [t.id, t])), [catalog.data]);
  const isSanitized = role === "blue" || sanitized;
  const canRetest = role === "admin" || role === "offense" || (role === "patch" && finding.data?.status === "patched");
  const canEditOffense = role === "admin" || role === "offense";
  const canPatch = role === "patch";
  const canDfir = role === "dfir";
  const canBlue = role === "blue";

  const save = async () => {
    if (!id) return;
    setBusy(true); setError("");
    try {
      const body: Record<string, unknown> = {};
      if (canEditOffense) {
        body.status = status; body.severity = severity; body.detected = detected;
        body.assigned_to = assigned; body.incident_notes = notes;
        body.technique_ids = techniques.split(/[\s,]+/).map(s => s.trim()).filter(Boolean);
        body.cvss_vector = cvssVector; body.cvss_score = cvssScore === "" ? null : Number(cvssScore);
        body.vrt = vrt; body.cwe = cwe; body.remediation = remediation;
      } else if (canDfir) body.incident_notes = notes;
      else if (canBlue) body.detected = detected;
      else if (canPatch) { if (status !== finding.data?.status) body.status = status; body.assigned_to = assigned; }
      await api(`/api/findings/${id}`, jsonInit("PATCH", body));
      finding.refresh();
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  const searchH1 = async () => {
    if (!finding.data) return;
    setH1Busy(true);
    try { setH1(await api<H1SearchResponse>(`/api/h1/search?q=${encodeURIComponent(finding.data.title)}&limit=5`)); }
    catch { setH1({ enabled: false, query: finding.data.title, items: [] }); }
    finally { setH1Busy(false); }
  };

  const verifyFinding = async () => {
    if (!id) return;
    setVerifyBusy(true); setVerifyError(""); setVerify(null);
    try { setVerify(await api(`/api/findings/${id}/verify`, jsonInit("POST", {}))); }
    catch (e) { setVerifyError(errMessage(e)); }
    finally { setVerifyBusy(false); }
  };
  const retest = async () => {
    if (!id) return;
    setBusy(true); setError("");
    try { await api(`/api/findings/${id}/retest`, { method: "POST" }); retests.refresh(); finding.refresh(); }
    catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  const patchStatus = async (next: string) => {
    if (!id) return;
    setBusy(true); setError("");
    try { await api(`/api/findings/${id}`, jsonInit("PATCH", { status: next, ...(next === "assigned" ? { assigned_to: user } : {}) })); finding.refresh(); setStatus(next); }
    catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  if (!id) return <EmptyState title="No finding selected" hint="Open a finding from the table." action={<a className="btn btn-primary" href="/findings">Findings</a>} />;
  if (finding.loading) return <Loading label="Loading finding…" />;
  if (finding.error) return <ErrorBox message={finding.error} />;
  if (!finding.data) return <EmptyState title="Finding not found" />;
  const f = finding.data;

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title={f.title} description={<span className="mono">{f.id}</span>}
        actions={<>
          <label className="checkline"><input type="checkbox" checked={sanitized} onChange={e => { if (role !== "blue") setSanitized(e.target.checked); }} disabled={role === "blue"} /> sanitized view</label>
          {canRetest ? <Button onClick={retest} disabled={busy || (role === "patch" && f.status !== "patched")}>Verify Fix (retest + bypass)</Button> : null}
          <Button variant="ghost" onClick={() => window.open(`/api/findings/${f.id}/report.html?print=1`, "_blank", "noopener,noreferrer")}>Finding PDF</Button>
          {(role === "admin" || role === "offense") && f.evidence_id ? <Button variant="ghost" onClick={verifyFinding} disabled={verifyBusy}>{verifyBusy ? "Verifying…" : "Verify 2-of-2"}</Button> : null}
          {role === "admin" || role === "offense" || role === "dfir" ? <Button variant="ghost" onClick={() => downloadFile(`/api/tasks/${f.task_id}/incident-timeline.md?download=1`, `incident-task-${f.task_id}.md`)}>Task incident timeline</Button> : null}
        </>} />
      {error ? <ErrorBox message={error} /> : null}
      <div className="grid grid-4">
        <div><span className="muted small">STATUS</span><div><StatusPill status={f.status} /></div></div>
        <div><span className="muted small">SEVERITY</span><div><Pill tone={f.severity}>{f.severity}</Pill></div></div>
        <div><span className="muted small">DETECTED</span><div><Pill tone={f.detected === "yes" ? "ok" : f.detected === "no" ? "bad" : "muted"}>{f.detected || "unknown"}</Pill></div></div>
        <div><span className="muted small">CVSS</span><div>{f.cvss_score !== null && f.cvss_score !== undefined ? <Pill tone={f.cvss_score >= 9 ? "bad" : f.cvss_score >= 7 ? "warn" : "muted"}>{f.cvss_score.toFixed(1)}</Pill> : <span className="muted">—</span>}</div></div>
        <div><span className="muted small">PROOF</span><div>{f.evidence_id ? <Pill tone="ok">evidence attached</Pill> : <Pill tone="bad">no evidence</Pill>}</div></div>
      </div>
      <div className="grid grid-2">
        <Card>
          <h2>Finding</h2>
          {canEditOffense ? (
            <div className="form-grid">
              <label className="field"><span>Status</span><select value={status} onChange={e => setStatus(e.target.value)}>{ALL_STATUSES.map(s => <option key={s} value={s}>{s}</option>)}</select></label>
              <label className="field"><span>Severity</span><select value={severity} onChange={e => setSeverity(e.target.value)}>{["info", "low", "medium", "high", "critical"].map(s => <option key={s} value={s}>{s}</option>)}</select></label>
              <label className="field"><span>Detected</span><select value={detected} onChange={e => setDetected(e.target.value)}>{["unknown", "yes", "no"].map(s => <option key={s} value={s}>{s}</option>)}</select></label>
              <label className="field"><span>Assigned to</span><input value={assigned} onChange={e => setAssigned(e.target.value)} /></label>
              <label className="field"><span>ATT&CK technique IDs</span><input value={techniques} onChange={e => setTechniques(e.target.value)} placeholder="T1190, T1078" /></label>
              <label className="field"><span>CVSS 4.0 score</span><input type="number" min={0} max={10} step="0.1" value={cvssScore} onChange={e => setCvssScore(e.target.value)} /></label>
              <label className="field"><span>CVSS vector</span><input value={cvssVector} onChange={e => setCvssVector(e.target.value)} placeholder="CVSS:4.0/AV:N/..." /></label>
              <label className="field"><span>VRT</span><input value={vrt} onChange={e => setVrt(e.target.value)} placeholder="Cross-Site Scripting (XSS)" /></label>
              <label className="field"><span>CWE</span><input value={cwe} onChange={e => setCwe(e.target.value)} placeholder="CWE-79" /></label>
              <label className="field" style={{ gridColumn: "1 / -1" }}><span>Remediation</span><textarea rows={3} value={remediation} onChange={e => setRemediation(e.target.value)} /></label>
            </div>
          ) : null}
          {canDfir ? <label className="field"><span>Incident notes (DFIR)</span><textarea rows={5} value={notes} onChange={e => setNotes(e.target.value)} /></label> : null}
          {canBlue ? <label className="field"><span>Detected (blue)</span><select value={detected} onChange={e => setDetected(e.target.value)}>{["unknown", "yes", "no"].map(s => <option key={s} value={s}>{s}</option>)}</select></label> : null}
          {canPatch ? (
            <div className="stack">
              <div className="row"><Pill tone="warn">patch workflow</Pill><span className="muted small">open → assigned → patched → verify fix (bypass + retest) → verified_fixed / reopened</span></div>
              <label className="field"><span>Assigned to</span><input value={assigned} onChange={e => setAssigned(e.target.value)} /></label>
              <div className="row">
                {["unverified", "verified", "open"].includes(f.status) ? <Button onClick={() => patchStatus("assigned")} disabled={busy}>Assign to me</Button> : null}
                {f.status === "assigned" ? <Button onClick={() => patchStatus("patched")} disabled={busy}>Mark patched</Button> : null}
                {f.status === "patched" ? <Button onClick={retest} disabled={busy}>Verify Fix</Button> : null}
                <Button variant="ghost" onClick={save} disabled={busy}>Save assigned_to</Button>
              </div>
            </div>
          ) : null}
          {(canEditOffense || canDfir || canBlue) ? <div className="row" style={{ marginTop: 10 }}><Button onClick={save} disabled={busy}>Save finding</Button></div> : null}
          {canEditOffense ? <label className="field" style={{ marginTop: 12 }}><span>Incident notes</span><textarea rows={4} value={notes} onChange={e => setNotes(e.target.value)} /></label> : null}
          <div className="muted small" style={{ marginTop: 14 }}>TASK</div>
          <a href={`/tasks/detail?id=${f.task_id}`}>{task.data ? truncate(task.data.goal, 140) : f.task_id}</a>
          {task.data?.campaign_id ? <div className="small"><a href={`/campaigns`}>Campaign: {task.data.campaign_id}</a></div> : null}
          <div className="muted small" style={{ marginTop: 14 }}>ATT&CK</div>
          <div className="row">{(f.technique_ids || []).length ? f.technique_ids.map(id => <Pill key={id} tone="info">{id} {techMap.get(id)?.name || ""}</Pill>) : <span className="muted">untagged</span>}</div>
          {!isSanitized ? <div style={{ marginTop: 14 }}>
            <div className="muted small">POC / HUMAN STEPS TO REPRODUCE</div>
            {poc.data ? <div className="stack" style={{ gap: 8, marginTop: 6 }}>
              {poc.data.description ? <p className="small" style={{ margin: 0 }}>{poc.data.description}</p> : null}
              {poc.data.steps?.length ? <div><strong className="small">Steps</strong><ol className="small" style={{ marginTop: 4 }}>{poc.data.steps.map((st, i) => <li key={i}>{st}</li>)}</ol></div> : null}
              {poc.data.curl ? <div>
                <div className="row"><strong className="small">curl</strong><div className="spacer" /><Button variant="ghost" className="btn-sm" onClick={() => navigator.clipboard?.writeText(poc.data!.curl)}>Copy</Button></div>
                <pre className="json-block" style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{poc.data.curl}</pre>
              </div> : null}
              {poc.data.remediation ? <div><strong className="small">Remediation</strong><p className="small" style={{ marginTop: 4 }}>{poc.data.remediation}</p></div> : null}
            </div> : <p className="muted small">Loading human-readable PoC…</p>}
            <details style={{ marginTop: 8 }}><summary className="muted small">Raw PoC JSON</summary><JsonBlock value={f.poc} maxHeight={300} /></details>
          </div> : <div className="notice" style={{ marginTop: 12 }}>Sanitized view: raw exploit payload/commands hidden. Target/technique/outcome remain.</div>}
        </Card>
        <Card>
          <h2>Duplicate pre-check</h2>
          <p className="muted small">Search the local HackerOne disclosed-report database for similar reports before/after reporting.</p>
          <div className="row"><Button variant="ghost" onClick={searchH1} disabled={h1Busy}>{h1Busy ? "Searching…" : "Search h1.db"}</Button>{h1 && !h1.enabled ? <span className="muted small">h1.db not mounted (set HACKBOT_H1_DB + the h1 Compose overlay).</span> : null}</div>
          {h1 && h1.enabled ? (h1.items.length === 0 ? <p className="muted small">No similar disclosed reports.</p> : (
            <div className="stack" style={{ gap: 8, marginTop: 8 }}>
              {h1.items.map(r => (
                <div key={r.id}>
                  <div className="row"><Pill tone={r.severity || "muted"}>{r.severity || "?"}</Pill><a href={r.url} target="_blank" rel="noreferrer">{r.title}</a></div>
                  <div className="muted small">{r.program || "?"} · {r.weakness || "?"}</div>
                  <div className="muted small" style={{ overflowWrap: "anywhere" }}>{truncate(r.snippet, 260)}</div>
                </div>
              ))}
            </div>
          )) : null}
        </Card>
        <Card>
          <h2>Exploration chain</h2>
          <p className="muted small">How we got here: goal → intent → facts/hints → finding.</p>
          <div className="stack" style={{ gap: 6 }}>
            {chain.map((s, i) => <div key={`${s.kind}-${i}-${s.text.slice(0, 24)}`} className="row" style={{ alignItems: "flex-start", borderBottom: "1px dashed var(--line-soft)", paddingBottom: 6 }}><span className="pill pill-muted" style={{ minWidth: 70 }}>{s.kind}</span><span style={{ flex: 1, overflowWrap: "anywhere" }}>{s.text}</span></div>)}
          </div>
        </Card>
      </div>
      {verifyError ? <ErrorBox message={verifyError} /> : null}
      {verify ? <Card><h2>Verification</h2><div className="row"><Pill tone={verify.verification_status === "eligible" ? "ok" : "warn"}>{verify.verification_status === "eligible" ? "2-of-2 verified" : verify.verification_status}</Pill><span className="muted small">{verify.verification_reason}</span></div>{verify.verification_status === "unverified" ? <div className="notice">Approval required; this attempt does not count toward 2-of-2.</div> : null}{Array.isArray(verify.attempts) ? <div className="table-wrap" style={{marginTop:10}}><table><thead><tr><th>#</th><th>session</th><th>principal</th><th>decision</th><th>status</th><th>raw</th><th>normalized</th><th>similarity</th><th>latency</th><th>evidence</th></tr></thead><tbody>{verify.attempts.map((a:any)=><tr key={a.attempt}><td>{a.attempt}</td><td className="mono small">{a.session_id||"—"}</td><td>{a.target_principal||a.target_principal_id||"—"}</td><td>{a.decision||"—"}</td><td>{a.status??"—"}</td><td className="mono small">{truncate(a.raw_sha256||"—",16)}</td><td className="mono small">{truncate(a.normalized_sha256||"—",16)}</td><td>{a.similarity??"—"}</td><td>{a.latency_ms??"—"}ms</td><td className="mono small">{a.evidence_id||"—"}</td></tr>)}</tbody></table></div>:null}</Card> : null}
      <Card>
        <h2>Evidence</h2>
        {f.evidence_id ? <EvidenceViewer evidenceId={f.evidence_id} sanitized={isSanitized} canReplay={role === "admin" || role === "offense"} /> : <EmptyState title="No evidence attached" hint="High/critical agent findings require evidence; manual findings may omit it." />}
      </Card>
      <Card>
        <h2>Fix verification history</h2>
        <p className="muted small">One click runs both the normal retest and fix-bypass variants; only the verifier result can set verified_fixed or reopened. DFIR/offense can also run it.</p>
        {latest?.status === "running" ? <div className="notice">Fix verification running (normal retest + bypass checks). It may pause in Approvals if a replay is a write request.</div> : null}
        {!retests.data?.items?.length ? <p className="muted">No retests yet.</p> : <div className="table-wrap"><table><thead><tr><th>Verdict</th><th>Status</th><th>Evidence</th><th>Notes</th><th>Created</th></tr></thead><tbody>{retests.data.items.map(r => <tr key={r.id}><td>{r.verdict ? <Pill tone={r.verdict === "fixed" ? "ok" : (r.verdict === "still_reproducible" || r.verdict === "bypass_found") ? "bad" : "warn"}>{r.verdict === "bypass_found" ? "bypass found" : r.verdict}</Pill> : "—"}</td><td><StatusPill status={r.status} /></td><td className="mono small">{r.evidence_id || "—"}</td><td className="muted small">{truncate(r.notes || "", 120)}</td><td className="muted small">{fmtTime(r.created_at)}</td></tr>)}</tbody></table></div>}
      </Card>
    </div>
  );
}
