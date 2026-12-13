"use client";

import React, { useEffect, useMemo, useState } from "react";
import { api, downloadFile, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi, useQueryParam } from "@/lib/hooks";
import type {
  AttackCatalog, ListResponse, RedTeamActivity, RedTeamActivityDetail, RedTeamPhase, RedTeamTemplate,
} from "@/lib/types";
import {
  Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, StatusPill, fmtTime, truncate,
} from "@/components/ui";

const STATUSES = ["draft", "approved", "active", "paused", "complete", "archived"];
const PHASE_STATUSES = ["planned", "running", "done", "skipped"];

export default function RedTeamPage() {
  const { selected } = useEngagement();
  const { role } = useAuth();
  const canWrite = role === "admin" || role === "offense";
  const queryId = useQueryParam("id");
  const queryTemplate = useQueryParam("template");
  const activities = useApi<ListResponse<RedTeamActivity>>(
    selected ? `/api/engagements/${selected.id}/red-team-activities?limit=100` : null,
  );
  const catalog = useApi<AttackCatalog>("/api/attack/techniques");
  const templates = useApi<ListResponse<RedTeamTemplate>>("/api/red-team/templates");
  const [selectedId, setSelectedId] = useState(queryId);
  const detail = useApi<RedTeamActivityDetail>(selectedId ? `/api/red-team-activities/${selectedId}` : null);

  const [name, setName] = useState("");
  const [objective, setObjective] = useState("");
  const [adversary, setAdversary] = useState("");
  const [roe, setRoe] = useState("");
  const [authRef, setAuthRef] = useState("");
  const [status, setStatus] = useState("draft");
  const [phaseText, setPhaseText] = useState("[]");
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [launching, setLaunching] = useState(false);
  const [template, setTemplate] = useState(queryTemplate || "");

  useEffect(() => {
    if (!selectedId && activities.data?.items?.length) setSelectedId(activities.data.items[0].id);
  }, [activities.data, selectedId]);
  useEffect(() => {
    const d = detail.data;
    if (!d) return;
    setName(d.name); setObjective(d.objective); setAdversary(d.adversary_profile);
    setRoe(d.rules_of_engagement); setAuthRef(d.authorization_ref); setStatus(d.status);
    setPhaseText(JSON.stringify(d.phases || [], null, 2));
  }, [detail.data]);

  const techMap = useMemo(() => new Map((catalog.data?.items || []).map(t => [t.id, t])), [catalog.data]);
  const phases = useMemo<RedTeamPhase[]>(() => {
    try { const p = JSON.parse(phaseText); return Array.isArray(p) ? p : []; } catch { return []; }
  }, [phaseText]);
  const requiresAuth = status === "approved" || status === "active";
  const hasAuth = authRef.trim().length > 0;
  const canActivate = hasAuth && phases.length > 0;

  const create = async (e: React.FormEvent) => {
    e.preventDefault(); if (!selected) return;
    setBusy(true); setError(""); setNotice("");
    try {
      const a = await api<RedTeamActivity>(`/api/engagements/${selected.id}/red-team-activities`, jsonInit("POST", {
        name, objective, adversary_profile: adversary, rules_of_engagement: roe,
        authorization_ref: authRef, phases: [], status: "draft",
      }));
      setName(""); setObjective(""); setAdversary(""); setRoe(""); setAuthRef("");
      activities.refresh(); setSelectedId(a.id);
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  const save = async (nextStatus = status) => {
    if (!selectedId) return;
    if ((nextStatus === "approved" || nextStatus === "active") && (!authRef.trim() || phases.length === 0)) {
      setError("Approved/active requires an authorization reference and at least one phase. Click “Autofill requirements” or add them below.");
      return;
    }
    setBusy(true); setError(""); setNotice("");
    let parsed: unknown;
    try { parsed = JSON.parse(phaseText); } catch { setError("Phases must be valid JSON."); setBusy(false); return; }
    try {
      await api(`/api/red-team-activities/${selectedId}`, jsonInit("PATCH", {
        name, objective, adversary_profile: adversary, rules_of_engagement: roe,
        authorization_ref: authRef, phases: parsed, status: nextStatus,
      }));
      detail.refresh(); activities.refresh(); setStatus(nextStatus);
      setNotice(nextStatus === "active" ? "Activity saved and activated. Linked tasks can now start and remain scope/approval gated." : "Activity saved.");
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  const plan = async () => {
    if (!selected) return;
    setBusy(true); setError(""); setNotice("");
    try {
      const out = await api<{ phases: RedTeamPhase[]; rationale: string; engine: string; template?: string }>("/api/red-team-activities/plan", jsonInit("POST", {
        engagement_id: selected.id, objective: objective || `Authorized red-team objective for ${selected.name}`,
        adversary_profile: adversary, template: template || undefined,
      }));
      setPhaseText(JSON.stringify(out.phases || [], null, 2));
      if (out.template) setTemplate(out.template);
      setNotice(`${out.rationale || "Draft plan generated."} (${out.engine}). Review phases, ROE and authorization before saving.`);
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  const autofill = async () => {
    if (!selected || !selectedId) return;
    setBusy(true); setError(""); setNotice("");
    try {
      let nextAuth = authRef.trim();
      const generatedAuth = !nextAuth;
      if (generatedAuth) {
        nextAuth = `COMP-${new Date().toISOString().slice(0, 10)}-${selectedId.slice(0, 8).toUpperCase()}`;
        setAuthRef(nextAuth);
      }
      let nextPhaseText = phaseText;
      let generatedPlan = false;
      if (phases.length === 0) {
        const out = await api<{ phases: RedTeamPhase[]; rationale: string; engine: string }>("/api/red-team-activities/plan", jsonInit("POST", {
          engagement_id: selected.id, objective: objective || `Authorized red-team objective for ${selected.name}`,
          adversary_profile: adversary, template: template || undefined,
        }));
        nextPhaseText = JSON.stringify(out.phases || [], null, 2);
        setPhaseText(nextPhaseText);
        generatedPlan = true;
      }
      const bits = [generatedAuth ? "authorization reference" : "", generatedPlan ? "phase plan" : ""].filter(Boolean);
      setNotice(bits.length
        ? `Generated ${bits.join(" and ")}. Review it, then click “Save & activate”.`
        : "Authorization reference and phase plan are already present. Review them, then click “Save & activate”.");
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  const remove = async () => {
    if (!selectedId || !confirm("Delete this red-team activity? Linked tasks are kept but detached.")) return;
    setBusy(true); setError("");
    try {
      await api(`/api/red-team-activities/${selectedId}`, { method: "DELETE" });
      setSelectedId(""); activities.refresh();
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  if (!selected) return <EmptyState title="Select an engagement" hint="Red-team activities are engagement-scoped." />;

  const enterOps = () => {
    setLaunching(true);
    window.setTimeout(() => {
      const q = new URLSearchParams({ engagement: selected.id });
      if (selectedId) q.set("activity", selectedId);
      window.location.href = `/red-team/ops?${q.toString()}`;
    }, 1100);
  };

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Red Team" description="Authorized adversary-emulation activity: ROE, phases, ATT&CK techniques, linked tasks and a human activation gate."
        actions={<div className="row" style={{ gap: 8 }}><a className="btn btn-ghost" href="/red-team/arsenal">Arsenal</a><Button onClick={enterOps} disabled={launching}>{launching ? "Entering operator mode…" : "Enter Red Team Mode"}</Button></div>} />
      <div className="rt-modes">
        <div className="rt-mode">
          <div className="rt-mode-num">01</div>
          <div><strong>Human</strong><span>Every action waits for a person. Internal evidence tools are the only default exception.</span></div>
        </div>
        <div className="rt-mode">
          <div className="rt-mode-num">02</div>
          <div><strong>Semi-human</strong><span>Safe recon and collection approve automatically; exploitation, destructive actions and opaque shell wait for a person.</span></div>
        </div>
        <div className="rt-mode active">
          <div className="rt-mode-num">03</div>
          <div><strong>Full auto</strong><span>Nothing asks. Every action auto-approves and a linked activity auto-activates; the scope gate still denies out-of-scope targets.</span></div>
        </div>
      </div>

      {launching ? (
        <div className="rt-launch" role="status" aria-live="polite">
          <div className="rt-launch-box">
            <div className="rt-launch-glyph">RT</div>
            <div className="rt-launch-title">RED TEAM MODE</div>
            <div className="rt-launch-sub">Assembling current scan context for {selected.name}…</div>
            <div className="rt-launch-scan"><span /></div>
            <div className="rt-launch-meta">scope · ROE · assets · endpoints · findings · coverage</div>
          </div>
        </div>
      ) : null}

      {canWrite ? (
        <Card>
          <h2>New red-team activity</h2>
          <form className="stack" onSubmit={create}>
            <div className="form-grid">
              <Field label="Name"><input value={name} onChange={e => setName(e.target.value)} required placeholder="Q1 external emulation — web DMZ" /></Field>
              <Field label="Authorization reference"><input value={authRef} onChange={e => setAuthRef(e.target.value)} placeholder="ROE ticket / signed authorization id" /></Field>
              <Field label="Objective"><input value={objective} onChange={e => setObjective(e.target.value)} placeholder="Initial access → objective data" /></Field>
              <Field label="Adversary profile"><input value={adversary} onChange={e => setAdversary(e.target.value)} placeholder="FIN7-like, ransomware affiliate, insider" /></Field>
            </div>
            <Field label="Rules of engagement"><textarea rows={3} value={roe} onChange={e => setRoe(e.target.value)} placeholder="Allowed hours, no DoS, no data retention, escalation contact…" /></Field>
            <div className="row"><Button type="submit" disabled={busy || !name.trim()}>Create draft activity</Button><span className="muted small">Draft only. Activation requires authorization + phases.</span></div>
          </form>
          {error ? <ErrorBox message={error} /> : null}
        </Card>
      ) : null}

      <div className="grid grid-2">
        <Card>
          <h2>Activities</h2>
          {activities.loading ? <Loading /> : null}
          {activities.error ? <ErrorBox message={activities.error} /> : null}
          {!activities.loading && (activities.data?.items || []).length === 0 ? <EmptyState title="No activities" hint="Create a draft, then generate or write the phase/TTP plan." /> : (
            <div className="table-wrap"><table><thead><tr><th>Name</th><th>Status</th><th>Phases</th><th>Created</th></tr></thead><tbody>
              {(activities.data?.items || []).map(a => (
                <tr key={a.id} style={{ cursor: "pointer", background: a.id === selectedId ? "var(--selected)" : undefined }} onClick={() => setSelectedId(a.id)}>
                  <td><strong>{a.name}</strong><div className="muted mono small">{a.id.slice(0, 8)}</div></td>
                  <td><StatusPill status={a.status} /></td>
                  <td>{(a.phases || []).length}</td>
                  <td className="muted small">{fmtTime(a.created_at)}</td>
                </tr>
              ))}
            </tbody></table></div>
          )}
        </Card>

        <Card>
          <h2>Activity detail</h2>
          {!selectedId ? <p className="muted">Select an activity.</p> : detail.loading ? <Loading /> : detail.error ? <ErrorBox message={detail.error} /> : detail.data ? (
            <div className="stack">
              <div className="row"><h3 style={{ margin: 0 }}>{detail.data.name}</h3><StatusPill status={detail.data.status} /><div className="spacer" /><span className="muted small">{detail.data.tasks.length} task(s)</span></div>
              {canWrite ? (
                <>
                  <div className="form-grid">
                    <Field label="Name"><input value={name} onChange={e => setName(e.target.value)} /></Field>
                    <Field label="Status"><select value={status} onChange={e => setStatus(e.target.value)}>{STATUSES.map(s => <option key={s} value={s}>{s}</option>)}</select></Field>
                    <Field label="Authorization reference" hint={requiresAuth && !hasAuth ? "Required for approved/active. Autofill can generate a competition reference." : undefined}><input value={authRef} onChange={e => setAuthRef(e.target.value)} /></Field>
                    <Field label="Adversary profile"><input value={adversary} onChange={e => setAdversary(e.target.value)} /></Field>
                  </div>
                  <Field label="Objective"><input value={objective} onChange={e => setObjective(e.target.value)} /></Field>
                  <Field label="Rules of engagement"><textarea rows={3} value={roe} onChange={e => setRoe(e.target.value)} /></Field>
                  <Field label="Operation template">
                    <select value={template} onChange={e => setTemplate(e.target.value)}>
                      <option value="">auto-match from adversary profile</option>
                      {(templates.data?.items || []).map(t => <option key={t.id} value={t.id}>{t.name}</option>)}
                    </select>
                  </Field>
                  <div className="row" style={{ flexWrap: "wrap" }}><Button variant="ghost" onClick={plan} disabled={busy}>Draft plan from target</Button>{!canActivate ? <Button variant="warn" onClick={autofill} disabled={busy}>Autofill requirements</Button> : null}<Button onClick={() => save()} disabled={busy || (requiresAuth && !canActivate)}>{busy ? "Saving…" : "Save activity"}</Button>{detail.data.status !== "active" && detail.data.status !== "complete" ? <Button onClick={() => save("active")} disabled={busy || !canActivate}>Save & activate</Button> : null}<Button variant="ghost" onClick={() => downloadFile(`/api/red-team-activities/${selectedId}/report.md?download=1`, `red-team-${selectedId}.md`)}>Report .md</Button><Button variant="ghost" onClick={() => downloadFile(`/api/red-team-activities/${selectedId}/runbook.md?download=1`, `runbook-${selectedId}.md`)}>Runbook .md</Button><div className="spacer" /><Button variant="danger" onClick={remove} disabled={busy}>Delete</Button></div>
                  {!canActivate ? <div className="muted small">Approval/activation is blocked until an authorization reference and at least one phase exist. “Autofill requirements” generates both for competition use.</div> : null}
                </>
              ) : null}
              {notice ? <div className="notice">{notice}</div> : null}
              {error ? <ErrorBox message={error} /> : null}
              <Field label="Phase / TTP plan (JSON; phase = recon|initial_access|execution|persistence|privilege_escalation|lateral_movement|objective)" hint={requiresAuth && phases.length === 0 ? "At least one phase is required for approved/active." : undefined}><textarea rows={12} value={phaseText} onChange={e => setPhaseText(e.target.value)} disabled={!canWrite} /></Field>
              <div className="table-wrap"><table><thead><tr><th>Phase</th><th>Goal</th><th>ATT&CK</th><th>Arsenal</th><th>Status</th></tr></thead><tbody>
                {phases.map((p, i) => <tr key={i}><td>{p.phase}</td><td className="muted small">{truncate(p.goal, 100)}</td><td>{(p.technique_ids || []).map(id => <Pill key={id} tone="info">{id} {techMap.get(id)?.name || ""}</Pill>)}</td><td>{(p.tool_slugs || []).map(slug => <a key={slug} href={`/red-team/arsenal?q=${encodeURIComponent(slug)}`}><Pill tone="muted">{slug}</Pill></a>)}</td><td>{p.status}</td></tr>)}
              </tbody></table></div>
              {!phases.length ? <p className="muted small">No phases yet. Use “Draft plan from target” or edit the JSON above; activation requires at least one phase.</p> : null}
              <h3>Linked tasks</h3>
              {detail.data.tasks.length === 0 ? <p className="muted small">No tasks linked. Create a task and choose this activity on the Tasks form.</p> : <div className="table-wrap"><table><thead><tr><th>Task</th><th>Status</th><th>Created</th></tr></thead><tbody>{detail.data.tasks.map(t => <tr key={t.id}><td><a href={`/tasks/detail?id=${t.id}`}>{truncate(t.goal, 100)}</a></td><td><StatusPill status={t.status} /></td><td className="muted small">{fmtTime(t.created_at)}</td></tr>)}</tbody></table></div>}
            </div>
          ) : null}
        </Card>
      </div>
    </div>
  );
}
