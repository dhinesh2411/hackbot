"use client";

import React, { useEffect, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi, useInterval } from "@/lib/hooks";
import type { Campaign, EngagementTool, ListResponse, LLMProfile, RedTeamActivity, ScopePreview, Task, TaskLLMConfig } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, Progress, StatusPill, fmtTime, truncate } from "@/components/ui";

function TaskLLMCell({ taskId }: { taskId: string }) {
  const { data } = useApi<TaskLLMConfig>(`/api/tasks/${taskId}/llm`);
  if (!data) return <span className="muted small">…</span>;
  const list = data.worker_profiles || [];
  return (
    <div className="small">
      <div><span className="muted">planner</span> {data.planner?.name || "task default"}</div>
      <div><span className="muted">worker</span> {data.worker ? <strong>{data.worker.name} (fixed)</strong> : list.length ? list.map(p => p.name).join(" → ") : (data.planner?.name || "task default")}</div>
      {data.worker_rotation_enabled ? <Pill tone="info">rotation</Pill> : null}
    </div>
  );
}

export default function TasksPage() {
  const { selected } = useEngagement();
  const { role } = useAuth();
  const canWrite = role === "admin" || role === "offense";
  const [tick, setTick] = useState(0);
  const tasks = useApi<ListResponse<Task>>(selected ? `/api/tasks?engagement_id=${selected.id}&limit=100&_=${tick}` : null);
  const profiles = useApi<ListResponse<LLMProfile>>("/api/llm-profiles");
  const campaigns = useApi<ListResponse<Campaign>>("/api/campaigns?limit=100");
  const activities = useApi<ListResponse<RedTeamActivity>>(selected ? `/api/engagements/${selected.id}/red-team-activities?limit=100` : null);
  const scopePreview = useApi<ScopePreview>(selected ? `/api/engagements/${selected.id}/scope-preview` : null);
  const engagementTools = useApi<{ items: EngagementTool[]; enabled: number }>(selected ? `/api/engagements/${selected.id}/tools` : null);
  const [goal, setGoal] = useState("");
  const [profileId, setProfileId] = useState("");
  const [budgetTokens, setBudgetTokens] = useState(4000000);
  const [budgetTurns, setBudgetTurns] = useState(1000);
  const [maxWorkers, setMaxWorkers] = useState(8);
  const [campaignId, setCampaignId] = useState("");
  const [approvalMode, setApprovalMode] = useState("semi");
  const [redTeamActivityId, setRedTeamActivityId] = useState("");
  const [startNow, setStartNow] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [actionError, setActionError] = useState("");

  const usableProfiles = (profiles.data?.items || []).filter(p => p.enabled && !p.name.startsWith("DEMO -"));
  useEffect(() => {
    if (!profileId && usableProfiles.length) setProfileId(usableProfiles[0].id);
  }, [profiles.data, profileId]);

  useInterval(() => setTick(t => t + 1), 4000, Boolean(selected));

  const create = async (e: React.FormEvent) => {
    e.preventDefault(); setError(""); setBusy(true);
    try {
      const t = await api<Task>("/api/tasks", jsonInit("POST", {
        engagement_id: selected?.id, goal, llm_profile_id: profileId,
        budget_tokens: Number(budgetTokens) || 0, budget_turns: Number(budgetTurns) || 0,
        max_workers: Number(maxWorkers) || 1, campaign_id: campaignId || undefined,
        approval_mode: approvalMode,
        red_team_activity_id: redTeamActivityId || undefined,
      }));
      if (startNow) await api(`/api/tasks/${t.id}/start`, { method: "POST" });
      window.location.href = `/tasks/detail?id=${t.id}`;
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  const action = async (id: string, path: string, method = "POST") => {
    setActionError("");
    try { await api(`/api/tasks/${id}/${path}`, { method }); setTick(t => t + 1); }
    catch (e) { setActionError(errMessage(e)); }
  };

  if (!selected) return <EmptyState title="Select an engagement" hint="Use the engagement picker in the top bar, or create one on the Engagements page." action={<a className="btn btn-primary" href="/engagements">Open Engagements</a>} />;

  return (
    <div className="stack" style={{ gap: 20 }}>
      <PageHeader title="Tasks / scans" description={<>Scoped to <strong>{selected.name}</strong>. Start, pause, resume or stop runs; open a task for the live session tree.</>} />
      <Card>
        <div className="row" style={{ alignItems: "flex-start" }}>
          <div style={{ flex: 1 }}>
            <h2 style={{ marginBottom: 4 }}>Scope preview before start</h2>
            <p className="muted small" style={{ marginTop: 0 }}>Live count from the selected engagement's stored scope. The same compiled scope engine runs at the gate.</p>
            {scopePreview.loading ? <Loading /> : scopePreview.error ? <ErrorBox message={scopePreview.error} /> : scopePreview.data ? (
              <div className="stack">
                <div className="row">
                  <Pill tone={scopePreview.data.included ? "ok" : "bad"}>{scopePreview.data.included} included</Pill>
                  <Pill tone={scopePreview.data.excluded ? "warn" : "muted"}>{scopePreview.data.excluded} excluded</Pill>
                  <Pill tone={scopePreview.data.assets_out ? "warn" : "ok"}>{scopePreview.data.assets_in} in-scope asset(s)</Pill>
                  <Pill tone={scopePreview.data.assets_out ? "bad" : "muted"}>{scopePreview.data.assets_out} out-of-scope asset(s)</Pill>
                  <Pill tone="info">{engagementTools.data?.enabled ?? "…"} tool(s) enabled</Pill>
                </div>
                {scopePreview.data.empty ? <div className="scope-warning">⚠ Empty scope: task creation is blocked (default deny). Add include rows on Engagements.</div> : null}
                {scopePreview.data.assets_total === 0 ? <p className="muted small">No known assets in this engagement yet. The scope is still enforced for every target.</p> : (
                  <div className="table-wrap"><table><thead><tr><th>Asset</th><th>Type</th><th>In scope</th><th>Reason</th></tr></thead><tbody>
                    {scopePreview.data.assets.slice(0, 30).map(a => <tr key={a.id}><td className="mono small">{a.value}</td><td>{a.type}</td><td><Pill tone={a.in_scope ? "ok" : "bad"}>{a.in_scope ? "IN" : "OUT"}</Pill></td><td className="muted small">{a.reason}</td></tr>)}
                  </tbody></table></div>
                )}
              </div>
            ) : null}
          </div>
          <a className="btn btn-ghost" href="/engagements">Edit scope</a>
        </div>
      </Card>
      <div className="grid grid-2">
        {canWrite ? <Card>
          <h2>New scan</h2>
          <form className="stack" onSubmit={create}>
            <Field label="Goal" hint="Be explicit about the authorized target and what proves the finding.">
              <textarea rows={6} value={goal} onChange={e => setGoal(e.target.value)} required placeholder="Probe http://127.0.0.1:19090/api/users; record a high finding with evidence; stop." />
            </Field>
            <div className="form-grid">
              <Field label="LLM profile (planner/default)">
                <select value={profileId} onChange={e => setProfileId(e.target.value)} required>
                  {usableProfiles.map(p => <option key={p.id} value={p.id}>{p.name} — {p.format}/{p.model}</option>)}
                </select>
              </Field>
              <Field label="Campaign (optional)">
                <select value={campaignId} onChange={e => setCampaignId(e.target.value)}>
                  <option value="">no campaign</option>
                  {(campaigns.data?.items || []).map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
                </select>
              </Field>
              <Field label="Red-team activity (optional)">
                <select value={redTeamActivityId} onChange={e => setRedTeamActivityId(e.target.value)}>
                  <option value="">no activity</option>
                  {(activities.data?.items || []).filter(a => a.status !== "archived").map(a => <option key={a.id} value={a.id}>{a.name} — {a.status}</option>)}
                </select>
              </Field>
              <Field label="Max concurrent workers" hint="Each worker is a separate opencode session. 8–16 on a 32 GB host; remote LLM rate limits may cap real throughput."><input type="number" min={1} max={32} value={maxWorkers} onChange={e => setMaxWorkers(Number(e.target.value))} /></Field>
              <Field label="Token budget (0 = unlimited; hard ceiling applies to positive values)"><input type="number" min={0} max={20000000} value={budgetTokens} onChange={e => setBudgetTokens(Number(e.target.value))} /></Field>
              <Field label="Turn budget (0 = unlimited; hard ceiling applies to positive values)"><input type="number" min={0} max={5000} value={budgetTurns} onChange={e => setBudgetTurns(Number(e.target.value))} /></Field>
            </div>
            <div className="field">
              <span>Approval mode</span>
              <div className="segmented">
                <button type="button" className={approvalMode === "manual" ? "active" : ""} onClick={() => setApprovalMode("manual")}>Human</button>
                <button type="button" className={approvalMode === "semi" ? "active" : ""} onClick={() => setApprovalMode("semi")}>Semi-human</button>
                <button type="button" className={approvalMode === "auto" ? "active" : ""} onClick={() => setApprovalMode("auto")}>Full auto</button>
              </div>
              <small className="muted">{approvalMode === "manual" ? "Human: every tool waits for you unless an explicit rule or an internal evidence tool allows it." : approvalMode === "semi" ? "Semi-human: safe recon/collection auto-approves; exploitation, destructive tools and opaque shell wait for you." : "Full auto: nothing asks. Every tool auto-approves and a linked red-team activity activates automatically. The scope gate still denies out-of-scope targets."}</small>
            </div>
            <label className="checkline"><input type="checkbox" checked={startNow} onChange={e => setStartNow(e.target.checked)} /> Start immediately after create</label>
            <div className="row"><Button type="submit" disabled={busy || !profileId || !scopePreview.data || scopePreview.data.empty}>{busy ? "Creating…" : "Create scan"}</Button><a className="btn btn-ghost" href="/llm-profiles">Manage profiles</a></div>
            {error ? <ErrorBox message={error} /> : null}
          </form>
        </Card> : <Card><h2>Read-only role</h2><p className="muted">DFIR can inspect tasks and add incident notes; task creation and execution are offense/admin actions.</p></Card>}
        <Card>
          <h2>Assignment preview</h2>
          <p className="muted small">A task uses the chosen profile as planner/default. On the task detail you can add an ordered worker list and enable A,B,A,B rotation or a fixed worker override.</p>
          {(profiles.data?.items || []).length === 0 ? <div className="notice">No LLM profiles yet. Create one on the LLM Profiles page, then return here.</div> : null}
          <div className="kv" style={{ marginTop: 12 }}>
            <div><span>engagement</span>{selected.name}</div>
            <div><span>max workers</span>{maxWorkers}</div>
            <div><span>tokens</span>{budgetTokens || "unlimited"}</div>
            <div><span>turns</span>{budgetTurns || "unlimited"}</div>
            <div><span>coverage profile</span>{selected.coverage_profile || "standard"} <a className="small" href="/engagements">change</a></div>
          </div>
        </Card>
      </div>
      <Card>
        <h2>Run list</h2>
        {actionError ? <ErrorBox message={actionError} /> : null}
        {tasks.loading ? <Loading /> : null}
        {tasks.error ? <ErrorBox message={tasks.error} /> : null}
        {!tasks.loading && !tasks.error && (tasks.data?.items || []).length === 0 ? <EmptyState title="No tasks yet" hint="Create one above; it will start the planner loop." /> : null}
        {(tasks.data?.items || []).length ? (
          <div className="table-wrap">
            <table>
              <thead><tr><th>Status</th><th>Goal</th><th>LLM profiles</th><th>Budget</th><th>Created</th><th>Actions</th></tr></thead>
              <tbody>
                {(tasks.data?.items || []).map(t => {
                  const tPct = t.budget_tokens > 0 ? (t.tokens_used / t.budget_tokens) * 100 : 0;
                  return (
                    <tr key={t.id}>
                      <td><StatusPill status={t.status} /></td>
                      <td style={{ maxWidth: 430 }}>
                        <a href={`/tasks/detail?id=${t.id}`}>{truncate(t.goal, 130)}</a>
                        <div className="muted mono small">{t.id.slice(0, 8)}</div>
                        <div className="row" style={{ marginTop: 4 }}><Pill tone={t.approval_mode === "auto" ? "warn" : t.approval_mode === "semi" ? "info" : "muted"}>{t.approval_mode === "auto" ? "full auto" : t.approval_mode === "semi" ? "semi-human" : "human"}</Pill><span className="muted small">{(t.tool_ids || []).length} tool(s)</span></div>
                        {t.error ? <div className="small" style={{ color: "var(--danger)" }}>{truncate(t.error, 140)}</div> : null}
                      </td>
                      <td><TaskLLMCell taskId={t.id} /></td>
                      <td style={{ minWidth: 150 }}>
                        <div className="small">{t.tokens_used} / {t.budget_tokens || "∞"} tok</div>
                        <Progress value={t.tokens_used} max={t.budget_tokens || 0} tone={tPct > 80 ? "bad" : tPct > 60 ? "warn" : ""} />
                        <div className="muted small">{t.turns_used} / {t.budget_turns || "∞"} turns</div>
                      </td>
                      <td className="muted small">{fmtTime(t.created_at)}</td>
                      <td>
                        <div className="actions">
                          {canWrite && ["queued", "paused", "failed", "stalled"].includes(t.status) ? <Button className="btn-sm" onClick={() => action(t.id, "start")}>Start</Button> : null}
                          {canWrite && t.status === "running" ? <Button variant="warn" className="btn-sm" onClick={() => action(t.id, "pause")}>Pause</Button> : null}
                          {canWrite && ["running", "paused", "awaiting_approval"].includes(t.status) ? <Button variant="danger" className="btn-sm" onClick={() => action(t.id, "stop")}>Stop</Button> : null}
                          <a className="btn btn-ghost btn-sm" href={`/tasks/detail?id=${t.id}`}>Open</a>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : null}
      </Card>
    </div>
  );
}
