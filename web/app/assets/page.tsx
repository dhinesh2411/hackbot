"use client";

import React, { useMemo, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi, useDebounced } from "@/lib/hooks";
import type { Asset, CoverageGraph, Graph, ListResponse, ProcessingNode, Task } from "@/lib/types";
import GraphCanvas from "@/components/GraphCanvas";
import { JsonBlock } from "@/components/JsonBlock";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, Progress, Tabs, fmtTime, truncate } from "@/components/ui";

const TYPES = ["domain", "subdomain", "ip", "service", "endpoint"];

function nodeLabel(n: ProcessingNode): string {
  const c = (n.content || {}) as Record<string, unknown>;
  switch (n.type) {
    case "goal": return String(c.goal || "goal");
    case "intent": return String(c.goal || "intent");
    case "fact": return String(c.claim || "fact");
    case "hint": return String(c.text || "hint");
    case "finding": return String(c.title || "finding");
    default: return n.type;
  }
}

function AssetTreeNode({ asset, children, depth, selectedId, onSelect }: {
  asset: Asset; children: Asset[]; depth: number; selectedId: string;
  onSelect: (id: string) => void;
}) {
  const kids = children.filter(c => c.parent_id === asset.id);
  return (
    <div style={{ marginLeft: depth === 0 ? 0 : 16 }} className={"asset-node" + (selectedId === asset.id ? " selected" : "")}>
      <div className="row" style={{ padding: "7px 8px", borderRadius: 8, background: selectedId === asset.id ? "var(--selected)" : undefined, cursor: "pointer" }} onClick={() => onSelect(asset.id)}>
        <span className="muted mono small" style={{ minWidth: 58 }}>{asset.type}</span>
        <strong className="mono" style={{ overflowWrap: "anywhere" }}>{asset.value}</strong>
        {asset.tested ? <Pill tone="ok">tested</Pill> : <Pill tone="bad">untested</Pill>}
        {asset.findings_count ? <Pill tone="warn">{asset.findings_count} findings</Pill> : null}
      </div>
      {kids.map(k => <AssetTreeNode key={k.id} asset={k} children={children} depth={depth + 1} selectedId={selectedId} onSelect={onSelect} />)}
    </div>
  );
}

export default function AssetsPage() {
  const { selected } = useEngagement();
  const { role } = useAuth();
  const canWrite = role === "admin" || role === "offense";
  const [tab, setTab] = useState("tree");
  const [typeFilter, setTypeFilter] = useState("");
  const [coverageFilter, setCoverageFilter] = useState("");
  const [q, setQ] = useState("");
  const search = useDebounced(q, 250);
  const [assetId, setAssetId] = useState("");
  const [tick, setTick] = useState(0);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [newType, setNewType] = useState("ip");
  const [newValue, setNewValue] = useState("");
  const [newParent, setNewParent] = useState("");
  const [taskId, setTaskId] = useState("");
  const [nodeId, setNodeId] = useState("");

  const assets = useApi<ListResponse<Asset>>(selected ? `/api/engagements/${selected.id}/assets?limit=500&_=${tick}` : null);
  const graph = useApi<CoverageGraph>(selected ? `/api/engagements/${selected.id}/coverage-graph?_=${tick}` : null);
  const tasks = useApi<ListResponse<Task>>(selected && role !== "blue" ? `/api/tasks?engagement_id=${selected.id}&limit=200` : null);
  const exploration = useApi<Graph>(taskId ? `/api/tasks/${taskId}/graph` : null);

  const filtered = useMemo(() => {
    let list = assets.data?.items || [];
    if (typeFilter) list = list.filter(a => a.type === typeFilter);
    if (coverageFilter === "tested") list = list.filter(a => a.tested);
    if (coverageFilter === "untested") list = list.filter(a => !a.tested);
    if (search) list = list.filter(a => a.value.toLowerCase().includes(search.toLowerCase()));
    return list;
  }, [assets.data, typeFilter, coverageFilter, search]);

  const ids = useMemo(() => new Set(filtered.map(a => a.id)), [filtered]);
  const roots = filtered.filter(a => !a.parent_id || !ids.has(a.parent_id) || !filtered.some(p => p.id === a.parent_id));
  const selectedAsset = (assets.data?.items || []).find(a => a.id === assetId) || null;
  const anchors = (graph.data?.anchors || []).filter(a => a.asset_id === assetId);
  const anchorNodeIds = new Set(anchors.map(a => a.node_id));
  const assetFindings = (graph.data?.findings || []).filter(f => f.node_id && anchorNodeIds.has(f.node_id));

  const coverageNodes = (assets.data?.items || []).map(a => ({
    id: a.id, label: a.value, sublabel: a.type, kind: a.type, tested: Boolean(a.tested),
  }));
  const coverageEdges = (assets.data?.items || []).filter(a => a.parent_id).map(a => ({ source: a.parent_id as string, target: a.id, label: "parent" }));

  const explorationNodes = (exploration.data?.nodes || []).map(n => ({
    id: n.id, label: nodeLabel(n), sublabel: n.type, kind: n.type,
  }));
  const explorationEdges = (exploration.data?.edges || []).map(e => ({ source: e.from_node_id, target: e.to_node_id, label: e.kind, kind: e.kind }));
  const selectedNode = exploration.data?.nodes?.find(n => n.id === nodeId) || null;

  const addAsset = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected) return;
    setBusy(true); setError("");
    try {
      await api(`/api/engagements/${selected.id}/assets`, jsonInit("POST", {
        type: newType, value: newValue, parent_id: newParent || undefined,
      }));
      setNewValue("");
      setTick(t => t + 1);
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  if (!selected) return <EmptyState title="Select an engagement" hint="Assets are scoped to the engagement in the top bar." />;

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Assets & coverage" description={<>Assets for <strong>{selected.name}</strong>. Green nodes have an anchored fact/finding; click a node to see what tested it.</>}
        actions={<Button variant="ghost" onClick={() => setTick(t => t + 1)}>Refresh</Button>} />
      {canWrite ? <Card>
        <form className="row" onSubmit={addAsset}>
          <Field label="Type"><select value={newType} onChange={e => setNewType(e.target.value)}>{TYPES.map(t => <option key={t} value={t}>{t}</option>)}</select></Field>
          <Field label="Value"><input value={newValue} onChange={e => setNewValue(e.target.value)} placeholder="10.0.0.5 / app.example.com / https://…" required style={{ minWidth: 260 }} /></Field>
          <Field label="Parent (optional)"><select value={newParent} onChange={e => setNewParent(e.target.value)}><option value="">none</option>{(assets.data?.items || []).map(a => <option key={a.id} value={a.id}>{a.type}: {truncate(a.value, 40)}</option>)}</select></Field>
          <Button type="submit" disabled={busy}>{busy ? "Adding…" : "Add asset"}</Button>
        </form>
        {error ? <ErrorBox message={error} /> : null}
      </Card> : null}
      <div className="row">
        <select value={typeFilter} onChange={e => setTypeFilter(e.target.value)}><option value="">all types</option>{TYPES.map(t => <option key={t} value={t}>{t}</option>)}</select>
        <select value={coverageFilter} onChange={e => setCoverageFilter(e.target.value)}><option value="">all coverage</option><option value="tested">tested</option><option value="untested">untested</option></select>
        <input placeholder="search value…" value={q} onChange={e => setQ(e.target.value)} style={{ minWidth: 240 }} />
        <div className="spacer" />
        <span className="muted small">{(assets.data?.items || []).length} assets · {graph.data?.assets.filter(a => a.tested).length || 0} tested</span>
      </div>

      <Tabs active={tab} onChange={setTab} tabs={[
        { id: "tree", label: "Tree", count: filtered.length },
        { id: "coverage", label: "Coverage graph" },
        ...(role !== "blue" ? [{ id: "exploration", label: "Exploration graph" }] : []),
      ]} />

      {tab === "tree" ? (
        <div className="split">
          <Card>
            <h2>Asset tree</h2>
            {assets.loading ? <Loading /> : null}
            {assets.error ? <ErrorBox message={assets.error} /> : null}
            {!assets.loading && filtered.length === 0 ? <EmptyState title="No assets" hint="Add the domain/IP/endpoint above." /> : null}
            {roots.map(a => <AssetTreeNode key={a.id} asset={a} children={filtered} depth={0} selectedId={assetId} onSelect={setAssetId} />)}
          </Card>
          <Card>
            <h2>Asset detail</h2>
            {!selectedAsset ? <p className="muted">Select an asset.</p> : (
              <div className="stack">
                <div className="row"><Pill>{selectedAsset.type}</Pill><span className="mono">{selectedAsset.value}</span>{selectedAsset.tested ? <Pill tone="ok">tested</Pill> : <Pill tone="bad">untested</Pill>}</div>
                <div className="kv">
                  <div><span>engagements</span>{selectedAsset.engagement_id.slice(0, 8)}</div>
                  <div><span>findings</span>{selectedAsset.findings_count ?? 0}</div>
                  <div><span>discovered by</span>{selectedAsset.discovered_by}</div>
                  <div><span>created</span>{fmtTime(selectedAsset.created_at)}</div>
                </div>
                <div>
                  <h2>Anchored exploration</h2>
                  {anchors.length === 0 ? <p className="muted">No anchored intent/fact/finding yet.</p> : anchors.map(a => (
                    <div key={a.node_id} className="order-item" style={{ marginBottom: 6 }}>
                      <Pill tone={a.node_type === "finding" ? "bad" : a.node_type === "fact" ? "ok" : "info"}>{a.node_type}</Pill>
                      <div className="order-name"><strong>{truncate(a.task_goal, 90)}</strong><div className="muted mono small">{a.node_id}</div></div>
                      <a className="btn btn-ghost btn-sm" href={`/tasks/detail?id=${a.task_id}`}>task</a>
                    </div>
                  ))}
                </div>
                <div>
                  <h2>Findings on this asset</h2>
                  {assetFindings.length === 0 ? <p className="muted">No findings anchored to this asset (or its intent nodes).</p> : assetFindings.map(f => (
                    <div key={f.id} className="row" style={{ marginBottom: 6 }}><Pill tone={f.severity}>{f.severity}</Pill><a href={`/findings/detail?id=${f.id}`}>{f.title}</a></div>
                  ))}
                </div>
              </div>
            )}
          </Card>
        </div>
      ) : null}

      {tab === "coverage" ? (
        <div className="split">
          <Card>
            <h2>Coverage graph</h2>
            {assets.loading ? <Loading /> : null}
            {coverageNodes.length === 0 ? <EmptyState title="No assets to graph" hint="Add assets above." /> : (
              <GraphCanvas nodes={coverageNodes} edges={coverageEdges} onSelect={setAssetId} selectedId={assetId} rankdir="TB" height={560} />
            )}
            <p className="help">Green = tested (anchored fact/finding), red = untested. Click a node for anchors.</p>
          </Card>
          <Card>
            <h2>Selected asset</h2>
            {!selectedAsset ? <p className="muted">Click a node.</p> : (
              <div className="stack">
                <div className="row"><Pill>{selectedAsset.type}</Pill><span className="mono">{selectedAsset.value}</span></div>
                <div className="kv"><div><span>tested</span>{selectedAsset.tested ? "yes" : "no"}</div><div><span>findings</span>{selectedAsset.findings_count ?? 0}</div></div>
                <div className="stack">
                  {anchors.map(a => <div key={a.node_id} className="row"><Pill tone={a.node_type === "finding" ? "bad" : "info"}>{a.node_type}</Pill><span className="small" style={{ flex: 1 }}>{truncate(a.task_goal, 100)}</span><a className="btn btn-ghost btn-sm" href={`/tasks/detail?id=${a.task_id}`}>task</a></div>)}
                  {anchors.length === 0 ? <p className="muted small">No anchors.</p> : null}
                </div>
              </div>
            )}
          </Card>
        </div>
      ) : null}

      {tab === "exploration" ? (
        <div className="split">
          <Card>
            <div className="row" style={{ marginBottom: 10 }}>
              <select value={taskId} onChange={e => { setTaskId(e.target.value); setNodeId(""); }}>
                <option value="">select a task…</option>
                {(tasks.data?.items || []).map(t => <option key={t.id} value={t.id}>{truncate(t.goal, 80)}</option>)}
              </select>
              <a className="btn btn-ghost btn-sm" href={taskId ? `/tasks/detail?id=${taskId}` : "/tasks"}>open task</a>
            </div>
            {!taskId ? <EmptyState title="Pick a task" hint="The exploration graph is per task: goal → intents → facts → findings." /> : null}
            {exploration.loading ? <Loading /> : null}
            {exploration.error ? <ErrorBox message={exploration.error} /> : null}
            {taskId && exploration.data && exploration.data.nodes.length === 0 ? <EmptyState title="Empty graph" /> : null}
            {exploration.data && exploration.data.nodes.length > 0 ? <GraphCanvas nodes={explorationNodes} edges={explorationEdges} onSelect={setNodeId} selectedId={nodeId} rankdir="LR" height={560} /> : null}
          </Card>
          <Card>
            <h2>Node detail</h2>
            {selectedNode ? <><div className="row"><Pill>{selectedNode.type}</Pill><span className="mono small">{selectedNode.id}</span></div><JsonBlock value={selectedNode.content} maxHeight={460} /></> : <p className="muted">Click a node.</p>}
          </Card>
        </div>
      ) : null}
    </div>
  );
}
