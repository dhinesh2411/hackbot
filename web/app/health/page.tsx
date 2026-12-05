"use client";

import React, { useState } from "react";
import { useEngagement } from "@/lib/engagement";
import { useApi, useInterval } from "@/lib/hooks";
import type { OperatorHealth } from "@/lib/types";
import { Card, EmptyState, ErrorBox, Loading, PageHeader, Pill, Progress, Stat, StatusPill, fmtTime, truncate } from "@/components/ui";

export default function HealthPage() {
  const { selected } = useEngagement();
  const [tick, setTick] = useState(0);
  useInterval(() => setTick(t => t + 1), 5000, true);
  const q = selected ? `?engagement_id=${selected.id}&_=${tick}` : `?_=${tick}`;
  const health = useApi<OperatorHealth>(`/api/operator/health${q}`);

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Operator health"
        description={<>Single pane for the offensive team: profile quality, budget burn, active sessions and approval depth{selected ? <> for <strong>{selected.name}</strong></> : null}.</>}
        actions={<Pill tone={health.data?.db_ok ? "ok" : "bad"}>{health.data ? (health.data.db_ok ? "DB OK" : "DB DEGRADED") : "checking"}</Pill>} />
      {health.loading ? <Loading label="Loading operator health…" /> : null}
      {health.error ? <ErrorBox message={health.error} /> : null}
      {health.data ? (
        <>
          <div className="grid grid-4">
            <Stat label="Active sessions" value={health.data.active_sessions} sub="starting/running" />
            <Stat label="Approval queue" value={health.data.pending_approvals} sub="pending human decisions" />
            <Stat label="Running tasks" value={health.data.running_tasks} sub="planning/running/awaiting" />
            <Stat label="Stalled tasks" value={health.data.stalled_tasks} sub="needs operator attention" />
          </div>
          <Card>
            <h2>LLM profiles</h2>
            <p className="muted small">Last success and error rate use sessions attributed to the profile (last hour). A failure here is the first place to look when a task stalls.</p>
            {health.data.profiles.length === 0 ? <EmptyState title="No LLM profiles" hint="Create one on the LLM Profiles page." /> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Profile</th><th>Enabled</th><th>Last success</th><th>Recent calls</th><th>Error rate</th><th>Last error</th></tr></thead>
                <tbody>
                  {health.data.profiles.map(p => (
                    <tr key={p.id}>
                      <td><strong>{p.name}</strong><div className="muted mono small">{p.format} / {p.model}</div></td>
                      <td>{p.enabled ? <Pill tone="ok">yes</Pill> : <Pill tone="muted">disabled</Pill>}</td>
                      <td className="muted small">{p.last_success_at ? fmtTime(p.last_success_at) : "—"}</td>
                      <td>{p.recent_calls}</td>
                      <td><Pill tone={p.error_rate > 0.5 ? "bad" : p.error_rate > 0 ? "warn" : "ok"}>{(p.error_rate * 100).toFixed(0)}%</Pill><div className="muted small">{p.recent_fails} fail(s)</div></td>
                      <td className="muted small" style={{ maxWidth: 420, overflowWrap: "anywhere" }}>{p.last_error ? truncate(p.last_error, 180) : "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table></div>
            )}
          </Card>
          <Card>
            <h2>Tasks & budget burn</h2>
            {health.data.tasks.length === 0 ? <EmptyState title="No tasks in this engagement" /> : (
              <div className="table-wrap"><table>
                <thead><tr><th>Status</th><th>Goal / reason</th><th>Tokens</th><th>Burn</th><th>Sessions</th><th>Approvals</th><th>Updated</th></tr></thead>
                <tbody>
                  {health.data.tasks.map(t => (
                    <tr key={t.id}>
                      <td><StatusPill status={t.status} /></td>
                      <td style={{ maxWidth: 460 }}><a href={`/tasks/detail?id=${t.id}`}>{truncate(t.goal, 120)}</a>{t.error ? <div className="small" style={{ color: "var(--danger)", overflowWrap: "anywhere" }}>{truncate(t.error, 220)}</div> : null}</td>
                      <td style={{ minWidth: 170 }}><div className="small">{t.tokens_used} / {t.budget_tokens || "∞"} tok</div><Progress value={t.tokens_used} max={t.budget_tokens || 0} /><div className="muted small">{t.turns_used} / {t.budget_turns || "∞"} turns</div></td>
                      <td className="small">{Math.round(t.burn_tokens_per_min)} tok/min<br />{Math.round(t.burn_turns_per_hour)} turns/hr</td>
                      <td>{t.active_sessions}</td>
                      <td>{t.pending_approvals}</td>
                      <td className="muted small">{fmtTime(t.updated_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table></div>
            )}
          </Card>
          <p className="help">Generated {fmtTime(health.data.generated_at)} · auto-refresh 5 s. This view is for the operator, not the judge.</p>
        </>
      ) : null}
    </div>
  );
}
