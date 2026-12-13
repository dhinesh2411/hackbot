"use client";

import React, { useEffect, useState } from "react";
import { useApi, useInterval, useQueryParam } from "@/lib/hooks";
import { useEngagement } from "@/lib/engagement";
import type {
  ApprovalQueueItem, Asset, Engagement, Finding, ListResponse, RedTeamActivity,
  RedTeamActivityDetail, Task,
} from "@/lib/types";
import {
  Button, Card, EmptyState, ErrorBox, Loading, PageHeader, Pill, StatusPill, fmtTime, truncate,
} from "@/components/ui";

interface Coverage { total: number; tested: number; untested: number; percent: number }
interface EndpointRow { id: string; host: string; method: string; path: string; detected_tech?: string }

export default function RedTeamOpsPage() {
  const { selected } = useEngagement();
  const qEngagement = useQueryParam("engagement");
  const qActivity = useQueryParam("activity");
  const engId = qEngagement || selected?.id || "";
  const [activityId, setActivityId] = useState(qActivity);

  const eng = useApi<Engagement>(engId ? `/api/engagements/${engId}` : null);
  const assets = useApi<ListResponse<Asset>>(engId ? `/api/engagements/${engId}/assets?limit=200` : null);
  const endpoints = useApi<ListResponse<EndpointRow>>(engId ? `/api/engagements/${engId}/endpoints?limit=200` : null);
  const coverage = useApi<Coverage>(engId ? `/api/engagements/${engId}/coverage` : null);
  const tasks = useApi<ListResponse<Task>>(engId ? `/api/tasks?engagement_id=${engId}&limit=100` : null);
  const findings = useApi<ListResponse<Finding>>(engId ? `/api/findings?engagement_id=${engId}&limit=30` : null);
  const approvals = useApi<ListResponse<ApprovalQueueItem>>(engId ? `/api/approvals?status=pending&engagement_id=${engId}&limit=50` : null);
  const activities = useApi<ListResponse<RedTeamActivity>>(engId ? `/api/engagements/${engId}/red-team-activities?limit=100` : null);
  const activity = useApi<RedTeamActivityDetail>(activityId ? `/api/red-team-activities/${activityId}` : null);

  useEffect(() => {
    if (activityId || !activities.data?.items?.length) return;
    const active = activities.data.items.find(a => a.status === "active");
    setActivityId((active || activities.data.items[0]).id);
  }, [activities.data, activityId]);

  useInterval(() => {
    assets.refresh(); endpoints.refresh(); coverage.refresh(); tasks.refresh();
    findings.refresh(); approvals.refresh(); activities.refresh(); activity.refresh();
  }, 10000, Boolean(engId));

  if (!engId) return <EmptyState title="No engagement selected" hint="Pick an engagement, then enter Red Team Mode." />;

  const assetItems = assets.data?.items || [];
  const endpointItems = endpoints.data?.items || [];
  const taskItems = tasks.data?.items || [];
  const findingItems = findings.data?.items || [];
  const pending = approvals.data?.items || [];
  const activeTasks = taskItems.filter(t => ["running", "planning", "awaiting_approval", "paused"].includes(t.status));
  const act = activity.data;

  return (
    <div className="ops-shell">
      <div className="ops-head">
        <div className="ops-brand"><span className="ops-glyph">RT</span><div><div className="ops-kicker">RED TEAM OPERATOR PORTAL</div><h1>{eng.data?.name || "Engagement"}</h1></div></div>
        <div className="row" style={{ gap: 8 }}>
          {act ? <StatusPill status={act.status} /> : <Pill tone="muted">no activity</Pill>}
          <Button variant="ghost" onClick={() => { window.location.href = act ? `/red-team?id=${act.id}` : "/red-team"; }}>Exit operator mode</Button>
        </div>
      </div>

      <div className="ops-sub">
        <span>{eng.data ? "scope enforced" : ""}</span>
        <span>{assetItems.length} assets</span>
        <span>{endpointItems.length} endpoints</span>
        <span>{coverage.data?.tested ?? 0}/{coverage.data?.total ?? 0} coverage</span>
        <span>{activeTasks.length} active task(s)</span>
        <span>{pending.length} approval(s) waiting</span>
        <div className="spacer" />
        <span className="mono">{engId.slice(0, 8)}</span>
      </div>

      <div className="ops-stats">
        <div><span>ASSETS</span><strong>{assetItems.length}</strong></div>
        <div><span>ENDPOINTS</span><strong>{endpointItems.length}</strong></div>
        <div><span>FINDINGS</span><strong>{findingItems.length}</strong></div>
        <div><span>COVERAGE</span><strong>{coverage.data ? coverage.data.percent.toFixed(1) + "%" : "—"}</strong></div>
        <div><span>ACTIVE TASKS</span><strong>{activeTasks.length}</strong></div>
        <div><span>APPROVALS</span><strong>{pending.length}</strong></div>
      </div>

      {approvals.error ? <ErrorBox message={approvals.error} /> : null}
      {activity.error ? <ErrorBox message={activity.error} /> : null}

      <div className="ops-grid">
        <Card>
          <div className="row"><h2>Mission / ROE</h2><div className="spacer" />{act ? <StatusPill status={act.status} /> : null}</div>
          {!act ? <p className="muted small">No red-team activity selected. Create one on the Red Team page and activate it before starting linked tasks.</p> : (
            <div className="stack" style={{ gap: 10 }}>
              <div><div className="ops-label">ACTIVITY</div><strong>{act.name}</strong></div>
              <div><div className="ops-label">OBJECTIVE</div><div className="small">{act.objective || "—"}</div></div>
              <div><div className="ops-label">ADVERSARY</div><div className="small">{act.adversary_profile || "—"}</div></div>
              <div><div className="ops-label">AUTHORIZATION</div><div className="small mono">{act.authorization_ref || "not set — activation blocked"}</div></div>
              <div><div className="ops-label">RULES OF ENGAGEMENT</div><div className="small" style={{ whiteSpace: "pre-wrap", maxHeight: 120, overflow: "auto" }}>{act.rules_of_engagement || "—"}</div></div>
              <div><div className="ops-label">PHASES</div><div className="stack" style={{ gap: 4 }}>{(act.phases || []).map((p, i) => <div key={i} className="row small" style={{ flexWrap: "wrap" }}><Pill tone={p.status === "done" ? "ok" : p.status === "running" ? "warn" : "muted"}>{p.phase}</Pill><span>{p.status}</span><span className="muted">{truncate(p.goal, 60)}</span>{(p.tool_slugs || []).slice(0, 4).map(slug => <a key={slug} href={`/red-team/arsenal?q=${encodeURIComponent(slug)}`}><Pill tone="info">{slug}</Pill></a>)}</div>)}</div></div>
              <div className="row"><a className="btn btn-ghost btn-sm" href={`/red-team?id=${act.id}`}>Manage activity</a><a className="btn btn-ghost btn-sm" href={`/api/red-team-activities/${act.id}/report.md`}>Report .md</a></div>
            </div>
          )}
        </Card>

        <Card>
          <div className="row"><h2>Current scan</h2><div className="spacer" /><span className="muted small">{findingItems.length} finding(s)</span></div>
          <div className="ops-label">RECENT FINDINGS</div>
          {findingItems.length === 0 ? <p className="muted small">No findings yet.</p> : (
            <div className="stack" style={{ gap: 5 }}>{findingItems.slice(0, 8).map(f => <div key={f.id} className="row small" style={{ gap: 6 }}><Pill tone={f.severity}>{f.severity}</Pill><a href={`/findings/detail?id=${f.id}`}>{truncate(f.title, 90)}</a><span className="muted">{f.status}</span></div>)}</div>
          )}
          <div className="ops-label" style={{ marginTop: 12 }}>TASKS</div>
          {taskItems.length === 0 ? <p className="muted small">No tasks in this engagement.</p> : (
            <div className="table-wrap"><table><thead><tr><th>Task</th><th>Status</th><th>Mode</th><th>Findings</th></tr></thead><tbody>{taskItems.slice(0, 10).map(t => <tr key={t.id}><td><a href={`/tasks/detail?id=${t.id}`}>{truncate(t.goal, 70)}</a></td><td><StatusPill status={t.status} /></td><td><Pill tone={t.approval_mode === "auto" ? "warn" : t.approval_mode === "semi" ? "info" : "muted"}>{t.approval_mode === "auto" ? "full auto" : t.approval_mode === "semi" ? "semi-human" : "human"}</Pill></td><td>{findingItems.filter(f => f.task_id === t.id).length}</td></tr>)}</tbody></table></div>
          )}
          <div className="ops-label" style={{ marginTop: 12 }}>PENDING APPROVALS</div>
          {pending.length === 0 ? <p className="muted small">Nothing waiting.</p> : <div className="stack" style={{ gap: 5 }}>{pending.slice(0, 6).map(a => <div key={a.id} className="row small"><Pill tone="warn">{a.tool_name}</Pill><span className="mono">{truncate(a.target, 60)}</span><span className="muted">{truncate(a.task_goal, 50)}</span></div>)}</div>}
        </Card>
      </div>

      <div className="ops-actions">
        <a className="btn btn-primary" href="/tasks">Task console</a>
        <a className="btn btn-ghost" href="/findings">Findings</a>
        <a className="btn btn-ghost" href="/coverage-matrix">Coverage Matrix</a>
        <a className="btn btn-ghost" href="/approvals">Approvals</a>
        <a className="btn btn-ghost" href="/toolset">Toolset</a>
        <a className="btn btn-ghost" href={`/red-team/arsenal?${new URLSearchParams(act ? { activity: act.id } : {}).toString()}`}>Arsenal</a>
        <a className="btn btn-ghost" href="/red-team">Red Team activity</a>
      </div>
      <div className="ops-foot">Scope, rules of engagement and task approval modes remain enforced. This portal is a read-only mission view plus navigation; it does not bypass the gate.</div>
    </div>
  );
}
