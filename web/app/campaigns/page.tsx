"use client";

import React, { useEffect, useMemo, useState } from "react";
import { api, downloadFile, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useApi } from "@/lib/hooks";
import type { AttackCatalog, Campaign, CampaignDetail, FindingDetail, ListResponse, ProcessingNode, Task } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, StatusPill, fmtTime, truncate } from "@/components/ui";

interface ChainItem { id: string; title: string; kind: string; stage: string; time: string; taskId: string; findingId?: string; techniques: string[]; severity?: string; detected?: string; }

function nodeTitle(n: ProcessingNode): string {
  const c = (n.content || {}) as Record<string, unknown>;
  return String(c.goal || c.title || c.claim || n.type);
}

export default function CampaignsPage() {
  const { role } = useAuth();
  const canWrite = role === "admin" || role === "offense";
  const campaigns = useApi<ListResponse<Campaign>>("/api/campaigns?limit=100");
  const catalog = useApi<AttackCatalog>("/api/attack/techniques");
  const [selectedId, setSelectedId] = useState("");
  const [name, setName] = useState("");
  const [objective, setObjective] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [tick, setTick] = useState(0);
  const detail = useApi<CampaignDetail>(selectedId ? `/api/campaigns/${selectedId}?_=${tick}` : null);

  useEffect(() => {
    if (!selectedId && campaigns.data?.items?.length) setSelectedId(campaigns.data.items[0].id);
  }, [campaigns.data, selectedId]);

  const techMap = useMemo(() => new Map((catalog.data?.items || []).map(t => [t.id, t])), [catalog.data]);
  const stages = catalog.data?.stages || ["recon", "initial_access", "execution", "persistence", "privilege_escalation", "lateral_movement", "objective"];

  const items = useMemo<ChainItem[]>(() => {
    const d = detail.data;
    if (!d) return [];
    const out: ChainItem[] = [];
    for (const f of d.findings) {
      const ids = f.technique_ids || [];
      const techs = ids.map(id => techMap.get(id)).filter(Boolean);
      const stage = techs.length ? techs[0]!.stage : "objective";
      out.push({ id: f.id, title: f.title, kind: f.technique_ids?.length ? "finding" : "untagged finding", stage, time: f.created_at, taskId: f.task_id, findingId: f.id, techniques: ids, severity: f.severity, detected: f.detected });
    }
    for (const n of d.nodes) {
      const ids = n.technique_ids || [];
      const techs = ids.map(id => techMap.get(id)).filter(Boolean);
      const stage = techs.length ? techs[0]!.stage : "objective";
      out.push({ id: n.id, title: nodeTitle(n), kind: n.type, stage, time: n.created_at, taskId: n.task_id, techniques: ids, detected: n.detected });
    }
    return out.sort((a, b) => a.time.localeCompare(b.time));
  }, [detail.data, techMap]);

  const create = async (e: React.FormEvent) => {
    e.preventDefault(); setError(""); setBusy(true);
    try {
      const c = await api<Campaign>("/api/campaigns", jsonInit("POST", { name, objective }));
      setName(""); setObjective(""); campaigns.refresh(); setSelectedId(c.id);
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  const setStatus = async (status: string) => {
    if (!selectedId) return;
    setError(""); setBusy(true);
    try { await api(`/api/campaigns/${selectedId}`, jsonInit("PATCH", { status })); detail.refresh(); campaigns.refresh(); }
    catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Campaigns" description="Multi-task red-team objectives spanning engagements. Findings and tagged facts plot on the kill-chain timeline." />
      {canWrite ? (
        <Card>
          <h2>New campaign</h2>
          <form className="row" onSubmit={create} style={{ alignItems: "flex-end" }}>
            <Field label="Name"><input value={name} onChange={e => setName(e.target.value)} required style={{ minWidth: 240 }} /></Field>
            <Field label="Objective"><input value={objective} onChange={e => setObjective(e.target.value)} placeholder="Foothold → escalation → target data" style={{ minWidth: 420 }} /></Field>
            <Button type="submit" disabled={busy}>{busy ? "Creating…" : "Create campaign"}</Button>
          </form>
          {error ? <ErrorBox message={error} /> : null}
        </Card>
      ) : null}
      <div className="grid grid-2">
        <Card>
          <h2>Campaigns</h2>
          {campaigns.loading ? <Loading /> : null}
          {campaigns.error ? <ErrorBox message={campaigns.error} /> : null}
          {!campaigns.loading && (campaigns.data?.items || []).length === 0 ? <EmptyState title="No campaigns" hint="Create one to group tasks across engagements." /> : null}
          <div className="table-wrap">
            <table>
              <thead><tr><th>Name</th><th>Status</th><th>Objective</th><th>Created</th></tr></thead>
              <tbody>
                {(campaigns.data?.items || []).map(c => (
                  <tr key={c.id} style={{ cursor: "pointer", background: c.id === selectedId ? "var(--selected)" : undefined }} onClick={() => setSelectedId(c.id)}>
                    <td><strong>{c.name}</strong><div className="muted mono small">{c.id.slice(0, 8)}</div></td>
                    <td><StatusPill status={c.status} /></td>
                    <td className="muted small" style={{ maxWidth: 360 }}>{truncate(c.objective, 120)}</td>
                    <td className="muted small">{fmtTime(c.created_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
        <Card>
          <h2>Campaign detail</h2>
          {!selectedId ? <p className="muted">Select a campaign.</p> : detail.loading ? <Loading /> : detail.error ? <ErrorBox message={detail.error} /> : detail.data ? (
            <div className="stack">
              <div className="row"><h3 style={{ margin: 0 }}>{detail.data.name}</h3><StatusPill status={detail.data.status} /><div className="spacer" /><span className="muted small">{detail.data.tasks.length} task(s) · {detail.data.findings.length} finding(s)</span></div>
              <p className="muted">{detail.data.objective}</p>
              <div className="row">
                <Button variant="ghost" onClick={() => downloadFile(`/api/campaigns/${selectedId}/incident-timeline.md?download=1`, `incident-${selectedId}.md`)}>Export incident timeline</Button>
                {canWrite ? <select value={detail.data.status} onChange={e => setStatus(e.target.value)} disabled={busy}><option value="active">active</option><option value="objective_reached">objective_reached</option><option value="closed">closed</option></select> : null}
              </div>
              <div className="table-wrap">
                <table>
                  <thead><tr><th>Task</th><th>Status</th><th>Findings</th><th>Created</th></tr></thead>
                  <tbody>
                    {detail.data.tasks.map(t => <tr key={t.id}><td><a href={`/tasks/detail?id=${t.id}`}>{truncate(t.goal, 100)}</a></td><td><StatusPill status={t.status} /></td><td>{detail.data!.findings.filter(f => f.task_id === t.id).length}</td><td className="muted small">{fmtTime(t.created_at)}</td></tr>)}
                  </tbody>
                </table>
              </div>
              <p className="help">Assign a task to this campaign on Tasks → Detail → Campaign, or at task creation.</p>
            </div>
          ) : null}
        </Card>
      </div>
      {detail.data ? (
        <Card>
          <div className="row"><h2 style={{ margin: 0 }}>Kill-chain timeline</h2><div className="spacer" /><span className="muted small">{items.length} plotted item(s)</span></div>
          <p className="muted small">Findings, intent/finding nodes, and tagged fact nodes are placed by the first tagged ATT&CK tactic. Untagged items appear in objective.</p>
          <div className="killchain">
            {stages.map(stage => (
              <div className="kc-col" key={stage}>
                <div className="kc-head">{stage.replaceAll("_", " ")}</div>
                {items.filter(i => i.stage === stage).map(i => (
                  <div className={"kc-card " + (i.severity || "")} key={i.id}>
                    <div className="row"><Pill tone={i.severity || "muted"}>{i.kind}</Pill>{i.detected ? <Pill tone={i.detected === "yes" ? "ok" : i.detected === "no" ? "bad" : "muted"}>{i.detected}</Pill> : null}</div>
                    <div className="kc-title">{i.findingId ? <a href={`/findings/detail?id=${i.findingId}`}>{i.title}</a> : i.title}</div>
                    <div className="kc-tech">{i.techniques.length ? i.techniques.map(id => `${id} ${techMap.get(id)?.name || ""}`).join(" · ") : "untagged"}</div>
                    <div className="muted small">{fmtTime(i.time)}</div>
                  </div>
                ))}
              </div>
            ))}
          </div>
        </Card>
      ) : null}
    </div>
  );
}
