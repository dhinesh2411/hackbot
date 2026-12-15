"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, downloadFile, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useApi, useInterval, useQueryParam, useSSE } from "@/lib/hooks";
import type {
  Campaign, Graph, ListResponse, Session, TaskDetail, TaskMessage, ToolCall, UsageResponse, OOBToken, OOBHit,
} from "@/lib/types";
import GraphCanvas from "@/components/GraphCanvas";
import SessionTree from "@/components/SessionTree";
import TaskLLMEditor from "@/components/TaskLLMEditor";
import EvidenceViewer from "@/components/EvidenceViewer";
import { JsonBlock } from "@/components/JsonBlock";
import {
  Button, Card, ErrorBox, EmptyState, Loading, PageHeader, Pill, Progress,
  Stat, StatusPill, Tabs, fmtTime, truncate,
} from "@/components/ui";

function nodeLabel(n: { type: string; content: unknown }): string {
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

export default function TaskDetailPage() {
  const id = useQueryParam("id");
  const { role } = useAuth();
  const canWrite = role === "admin" || role === "offense";
  const canNote = canWrite || role === "dfir";
  const [tick, setTick] = useState(0);
  const [tab, setTab] = useState("sessions");
  const eventSeq = useRef(0);
  const [events, setEvents] = useState<{ id: number; type: string; data: unknown; at: string }[]>([]);
  const [lastHeartbeat, setLastHeartbeat] = useState<number | null>(null);
  const [evidenceId, setEvidenceId] = useState<string | null>(null);
  const [selectedNode, setSelectedNode] = useState<string | null>(null);
  const [actionError, setActionError] = useState("");
  const [chatText, setChatText] = useState("");
  const [chatBusy, setChatBusy] = useState(false);
  const [budgetTokens, setBudgetTokens] = useState(0);
  const [budgetTurns, setBudgetTurns] = useState(0);
  const [approvalMode, setApprovalMode] = useState("");
  const [coverageNote, setCoverageNote] = useState("");
  const prevCoverage = useRef<{ total: number; percent: number } | null>(null);
  const [debug, setDebug] = useState<unknown>(null);
  const [debugError, setDebugError] = useState("");
  const [debugBusy, setDebugBusy] = useState(false);
  const eventBox = useRef<HTMLDivElement>(null);
  const stick = useRef(true);
  const refreshTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const task = useApi<TaskDetail>(id ? `/api/tasks/${id}?_=${tick}` : null);
  const sessions = useApi<ListResponse<Session>>(id ? `/api/tasks/${id}/sessions?_=${tick}` : null);
  const calls = useApi<ListResponse<ToolCall>>(id ? `/api/tasks/${id}/tool-calls?limit=500&_=${tick}` : null);
  const messages = useApi<ListResponse<TaskMessage>>(id ? `/api/tasks/${id}/messages?limit=200&_=${tick}` : null);
  const usage = useApi<UsageResponse>(id ? `/api/tasks/${id}/usage?_=${tick}` : null);
  const graph = useApi<Graph>(id ? `/api/tasks/${id}/graph?_=${tick}` : null);
  const oob = useApi<{ tokens: OOBToken[]; hits: OOBHit[] }>(id && canNote ? `/api/tasks/${id}/oob?_=${tick}` : null);
  const redTeam = useApi<import("@/lib/types").RedTeamActivity>(task.data?.red_team_activity_id ? `/api/red-team-activities/${task.data.red_team_activity_id}` : null);
  const pending = useApi<ListResponse<{ id: string }>>(id ? `/api/approvals?status=pending&task_id=${id}&limit=100&_=${tick}` : null);
  const campaigns = useApi<ListResponse<Campaign>>("/api/campaigns?limit=100");
  const [notes, setNotes] = useState("");
  const [campaignId, setCampaignId] = useState("");

  useEffect(() => {
    if (task.data?.approval_mode) setApprovalMode(task.data.approval_mode);
  }, [task.data?.approval_mode]);

  const saveApprovalMode = async (next: string) => {
    setApprovalMode(next);
    try { await api(`/api/tasks/${id}`, jsonInit("PATCH", { approval_mode: next })); task.refresh(); }
    catch (e) { setActionError(errMessage(e)); }
  };

  const scheduleRefresh = useCallback(() => {
    if (refreshTimer.current) return;
    refreshTimer.current = setTimeout(() => { refreshTimer.current = null; setTick(t => t + 1); }, 700);
  }, []);

  const onSSE = useCallback((type: string, data: unknown) => {
    const at = new Date().toISOString();
    eventSeq.current += 1;
    setEvents(prev => [{ id: eventSeq.current, type, data, at }, ...prev].slice(0, 250));
    if (type === "session.heartbeat") {
      const raw = (data as { at?: string } | null)?.at;
      const ts = raw ? new Date(raw).getTime() : Date.now();
      setLastHeartbeat(Number.isFinite(ts) ? ts : Date.now());
    }
    scheduleRefresh();
  }, [scheduleRefresh]);

  const connected = useSSE(id ? `/api/tasks/${id}/events` : null,
    ["hello", "task.updated", "session.started", "session.event", "session.usage", "session.completed",
      "approval.pending", "approval.auto_approved", "approval.decided", "approval.expired", "scope_violation",
      "planner.intents", "worker.report", "message.created", "retest.updated", "replay.updated",
      "session.heartbeat"],
    onSSE, Boolean(id));

  const running = task.data ? ["running", "planning", "awaiting_approval"].includes(task.data.status) : false;
  // SSE is the primary live channel. Poll only as a fallback while the stream
  // is disconnected, so two sources never fight over the same state.
  useInterval(() => setTick(t => t + 1), 3500, Boolean(id) && running && !connected);

  useEffect(() => {
    if (!eventBox.current) return;
    if (stick.current) eventBox.current.scrollTop = 0;
  }, [events]);
  const onScroll = () => {
    const el = eventBox.current;
    if (el) stick.current = el.scrollTop < 24;
  };

  useEffect(() => { if (task.data) { setNotes(task.data.incident_notes || ""); setCampaignId(task.data.campaign_id || ""); setBudgetTokens(task.data.budget_tokens || 0); setBudgetTurns(task.data.budget_turns || 0); } }, [task.data]);
  useEffect(() => {
    if (!task.data) return;
    const cur = { total: task.data.coverage_total, percent: task.data.coverage_percent };
    const prev = prevCoverage.current;
    if (prev && cur.total > prev.total && cur.percent < prev.percent) {
      setCoverageNote(`${cur.total - prev.total} new asset(s) discovered — coverage adjusted`);
    }
    prevCoverage.current = cur;
  }, [task.data?.coverage_total, task.data?.coverage_percent]);
  const saveBudget = async () => {
    if (!id) return;
    setActionError("");
    try { await api(`/api/tasks/${id}`, { method: "PATCH", body: JSON.stringify({ budget_tokens: budgetTokens, budget_turns: budgetTurns }) }); setTick(t => t + 1); }
    catch (e) { setActionError(errMessage(e)); }
  };
  const loadDebug = async () => {
    if (!id) return;
    setDebugBusy(true); setDebugError("");
    try { setDebug(await api(`/api/tasks/${id}/session-debug?role=worker`)); }
    catch (e) { setDebugError(errMessage(e)); }
    finally { setDebugBusy(false); }
  };
  const saveNotes = async () => {
    if (!id) return;
    setActionError("");
    try { await api(`/api/tasks/${id}`, { method: "PATCH", body: JSON.stringify({ incident_notes: notes }) }); setTick(t => t + 1); }
    catch (e) { setActionError(errMessage(e)); }
  };
  const saveCampaign = async () => {
    if (!id) return;
    setActionError("");
    try { await api(`/api/tasks/${id}`, { method: "PATCH", body: JSON.stringify({ campaign_id: campaignId || null, clear_campaign: !campaignId }) }); setTick(t => t + 1); }
    catch (e) { setActionError(errMessage(e)); }
  };
  const action = async (path: string) => {
    if (!id) return;
    setActionError("");
    try { await api(`/api/tasks/${id}/${path}`, { method: "POST" }); setTick(t => t + 1); }
    catch (e) { setActionError(errMessage(e)); }
  };

  const graphNodes = useMemo(() => (graph.data?.nodes || []).map(n => ({
    id: n.id, label: nodeLabel(n), sublabel: n.type, kind: n.type,
  })), [graph.data]);

  const graphEdges = useMemo(() => (graph.data?.edges || []).map(e => ({
    source: e.from_node_id, target: e.to_node_id, label: e.kind, kind: e.kind,
  })), [graph.data]);

  const selectedNodeData = useMemo(() => graph.data?.nodes?.find(n => n.id === selectedNode) || null, [graph.data, selectedNode]);
  const agentMessages = (messages.data?.items || []).filter(m => m.role === "agent").slice(-6);
  const chatMessages = messages.data?.items || [];
  const latestIntent = useMemo(() => (graph.data?.nodes || [])
    .filter(n => n.type === "intent" && n.content)
    .slice()
    .sort((a, b) => String(b.created_at).localeCompare(String(a.created_at)))[0], [graph.data]);
  const recentCalls = (calls.data?.items || []).slice(0, 5);
  const sendChat = async () => {
    if (!id || !chatText.trim()) return;
    setChatBusy(true); setActionError("");
    try {
      await api(`/api/tasks/${id}/messages`, { method: "POST", body: JSON.stringify({ content: chatText }) });
      setChatText(""); messages.refresh(); setTick(t => t + 1);
    } catch (e) { setActionError(errMessage(e)); }
    finally { setChatBusy(false); }
  };
  const scopeViolations = (calls.data?.items || []).filter(c => c.status === "scope_blocked").length;

  if (!id) return <EmptyState title="No task selected" hint="Open a task from the run list." action={<a className="btn btn-primary" href="/tasks">Tasks</a>} />;

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Task detail" description={task.data ? <span className="mono">{task.data.id}</span> : undefined}
        actions={<>
          {canWrite && task.data && ["queued", "paused", "failed", "stalled"].includes(task.data.status) ? <Button onClick={() => action("start")}>Start / Resume</Button> : null}
          {canWrite && task.data?.status === "running" ? <Button variant="warn" onClick={() => action("pause")}>Pause</Button> : null}
          {canWrite && task.data && ["running", "paused", "awaiting_approval"].includes(task.data.status) ? <Button variant="danger" onClick={() => action("stop")}>Stop</Button> : null}
          <Button variant="ghost" onClick={() => downloadFile(`/api/tasks/${id}/report.md?download=1`, `hackbot-task-${id}.md`)}>Report .md</Button>
          <Button variant="ghost" onClick={() => window.open(`/api/tasks/${id}/report.html?print=1`, "_blank", "noopener,noreferrer")}>Report PDF (HTML)</Button>
          <Button variant="ghost" onClick={loadDebug} disabled={debugBusy}>{debugBusy ? "Loading…" : "Debug session config"}</Button>
          <Button variant="ghost" onClick={() => downloadFile(`/api/tasks/${id}/incident-timeline.md?download=1`, `incident-task-${id}.md`)}>Incident timeline</Button>
        </>} />

      {task.loading ? <Loading label="Loading task…" /> : null}
      {task.error ? <ErrorBox message={task.error} /> : null}
      {actionError ? <ErrorBox message={actionError} /> : null}
      {task.data ? (
        <>
          <div className="grid grid-4">
            <Stat label="Status" value={<StatusPill status={task.data.status} />} sub={task.data.started_at ? `started ${fmtTime(task.data.started_at)}` : "not started"} />
            <Stat label="Approval mode" value={canWrite ? (
              <select value={approvalMode} onChange={e => saveApprovalMode(e.target.value)} aria-label="Approval mode">
                <option value="manual">Human</option>
                <option value="semi">Semi-human</option>
                <option value="auto">Full auto</option>
              </select>
            ) : <Pill tone={task.data.approval_mode === "auto" ? "warn" : task.data.approval_mode === "semi" ? "info" : "muted"}>{task.data.approval_mode === "auto" ? "full auto" : task.data.approval_mode === "semi" ? "semi-human" : "human"}</Pill>} sub={task.data.approval_mode === "auto" ? "nothing asks; activity auto-activates; scope still enforced" : task.data.approval_mode === "semi" ? "safe auto; risky + opaque shell need human" : "everything waits for a human unless a rule allows it"} />
            <Stat label="Toolset" value={(task.data.tool_ids || []).length} sub="snapshot at creation" />
            <Stat label="Budget" value={`${usage.data?.totals.tokens ?? task.data.tokens_used} / ${task.data.budget_tokens || "∞"} tok`}
              sub={<><Progress value={usage.data?.totals.tokens ?? task.data.tokens_used} max={task.data.budget_tokens || 0} /> {usage.data?.totals.turns ?? task.data.turns_used} / {task.data.budget_turns || "∞"} turns</>} />
            <Stat label="Sessions" value={task.data.session_count ?? sessions.data?.items.length ?? 0} sub={`${pending.data?.items.length ?? 0} pending approvals`} />
            <Stat label="Findings" value={task.data.findings_count ?? 0} sub={`${scopeViolations} scope violation(s)`} />
          </div>
          {coverageNote ? <div className="notice">{coverageNote}</div> : null}
          <Card>
            <div className="row"><h2 style={{ margin: 0 }}>Coverage completion</h2><div className="spacer" /><span className="mono">{task.data.coverage_percent.toFixed(1)}% ({task.data.coverage_tested}/{task.data.coverage_total} assets) · matrix {(task.data.matrix_percent || 0).toFixed(1)}% ({task.data.matrix_tested || 0}/{task.data.matrix_total || 0})</span></div>
            <Progress value={task.data.coverage_tested} max={task.data.coverage_total || 1} />
            <p className="help">Completion = tested assets / total known assets from the Phase 3 anchors. When new assets are discovered the denominator grows and the percentage may drop; the inline note explains the adjustment.</p>
          </Card>
          <Card>
            <div className="row"><h2 style={{ margin: 0 }}>Budget headroom</h2><div className="spacer" /><span className="muted small">remaining: {task.data.budget_tokens ? Math.max(0, task.data.budget_tokens - (usage.data?.totals.tokens ?? task.data.tokens_used)) : "∞"} tokens · {task.data.budget_turns ? Math.max(0, task.data.budget_turns - (usage.data?.totals.turns ?? task.data.turns_used)) : "∞"} turns</span></div>
            {canWrite ? <div className="row" style={{ marginTop: 8 }}><input type="number" min={0} max={20000000} value={budgetTokens} onChange={e => setBudgetTokens(Number(e.target.value))} style={{ maxWidth: 180 }} /><span className="muted small">tokens</span><input type="number" min={0} max={5000} value={budgetTurns} onChange={e => setBudgetTurns(Number(e.target.value))} style={{ maxWidth: 140 }} /><span className="muted small">turns</span><Button onClick={saveBudget}>Raise / update budget</Button></div> : <p className="muted small">Read-only role.</p>}
            <p className="help">Budgets are the adaptive stop control; there is no wall-clock task cap. 0 means unlimited for either field. The planner stops on no uncovered direction or budget exhaustion, with a high round-count safety backstop.</p>
          </Card>
          {debugError ? <ErrorBox message={debugError} /> : null}
          {debug ? <Card><h2>Debug: exact worker session context</h2><p className="muted small">Exact system prompt, tool list and attached skills saved at session start.</p><JsonBlock value={debug} maxHeight={620} /></Card> : null}
          <Card>
            <div className="muted small" style={{ marginBottom: 8 }}>GOAL</div>
            <div style={{ whiteSpace: "pre-wrap" }}>{task.data.goal}</div>
            <div className="muted small" style={{ marginTop: 10 }}>CAMPAIGN</div>
            <div className="row">
              <select value={campaignId} disabled={!canWrite} onChange={e => setCampaignId(e.target.value)}>
                <option value="">no campaign</option>
                {(campaigns.data?.items || []).map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
              </select>
              {canWrite ? <Button variant="ghost" className="btn-sm" onClick={saveCampaign}>Save campaign</Button> : null}
            </div>
            <div className="muted small" style={{ marginTop: 10 }}>INCIDENT NOTES</div>
            <textarea rows={3} value={notes} disabled={!canNote} onChange={e => setNotes(e.target.value)} />
            {canNote ? <div className="row" style={{ marginTop: 6 }}><Button variant="ghost" className="btn-sm" onClick={saveNotes}>Save incident notes</Button></div> : null}
            {task.data.error ? <div className="error-box" style={{ marginTop: 10 }}><strong>Terminal reason:</strong> {task.data.error}</div> : null}
            <div className="actions" style={{ marginTop: 12 }}>
              <a className="btn btn-ghost btn-sm" href={`/engagements`}>Engagement</a>
              <a className="btn btn-ghost btn-sm" href={`/findings?task_id=${id}`}>Findings</a>
              <a className="btn btn-ghost btn-sm" href={`/approvals`}>Approvals {pending.data?.items.length ? `(${pending.data.items.length})` : ""}</a>
            </div>
          </Card>

          {canNote ? (
            <Card>
              <div className="row">
                <h2 style={{ margin: 0 }}>Out-of-band callbacks</h2>
                <div className="spacer" />
                <span className="muted small">{(oob.data?.tokens || []).length} token(s) · {(oob.data?.hits || []).length} hit(s)</span>
              </div>
              <p className="help">HTTP-only callback collector. Workers mint a URL with <span className="mono">hackbot_oob</span> action=new and hand it to a blind SSRF/XXE/RCE target; hits appear here. Use action=evidence with a hit id to attach it to a finding.</p>
              {(oob.data?.tokens || []).length === 0 ? <p className="muted small">No callback tokens yet.</p> : (
                <div className="stack" style={{ gap: 6 }}>
                  {(oob.data?.tokens || []).map(t => (
                    <div className="row" key={t.id} style={{ gap: 8 }}>
                      <Pill tone={t.hits > 0 ? "ok" : "muted"}>{t.hits} hit(s)</Pill>
                      <span className="mono small" style={{ overflowWrap: "anywhere" }}>{t.url}</span>
                      <span className="muted small">{t.label || "unlabelled"} · expires {t.expires_at ? fmtTime(t.expires_at) : "never"}</span>
                      <div className="spacer" />
                      <Button variant="ghost" className="btn-sm" onClick={() => navigator.clipboard?.writeText(t.url)}>copy</Button>
                    </div>
                  ))}
                </div>
              )}
              {(oob.data?.hits || []).length > 0 ? (
                <div className="stack" style={{ gap: 6, marginTop: 10 }}>
                  {(oob.data?.hits || []).slice(0, 20).map(h => (
                    <div key={h.id} className="muted small" style={{ overflowWrap: "anywhere" }}>
                      <span className="mono">{fmtTime(h.created_at)}</span> · {h.method} <span className="mono">{h.path}{h.query ? "?" + h.query : ""}</span> · from {h.remote_addr || "?"} · {truncate(h.body || "(empty)", 200)}
                    </div>
                  ))}
                </div>
              ) : null}
            </Card>
          ) : null}

          <Tabs active={tab} onChange={setTab} tabs={[
            { id: "sessions", label: "Sessions & tool calls", count: sessions.data?.items.length },
            { id: "llm", label: "LLM config" },
            { id: "graph", label: "Exploration graph", count: graph.data?.nodes.length },
          ]} />

          {tab === "sessions" ? (
            <div className="split">
              <Card>
                <h2>Session tree</h2>
                <SessionTree sessions={sessions.data?.items || []} toolCalls={calls.data?.items || []} onEvidence={setEvidenceId} />
              </Card>
              <div className="stack">
                <Card>
                  <div className="row"><h2 style={{ margin: 0 }}>Live events</h2><div className="spacer" /><span className="muted small"><span className={"live-dot" + (connected ? "" : " off")} /> {connected ? "streaming" : "reconnecting / idle"}{lastHeartbeat ? ` · heartbeat ${Math.max(0, Math.round((Date.now() - lastHeartbeat) / 1000))}s ago` : ""}</span></div>
                  <div className="logs" ref={eventBox} onScroll={onScroll} style={{ height: "34vh", marginTop: 10 }}>
                    {events.length === 0 ? <div className="muted">No events yet. The stream reconnects automatically.</div> : events.map((e, i) => (
                      <div key={e.id} className="log-row" style={{ gridTemplateColumns: "64px 92px minmax(0,1fr)" }}>
                        <span className="log-time">{new Date(e.at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" })}</span>
                        <span className="log-level INFO" style={{ fontSize: 9 }}>{truncate(e.type, 14)}</span>
                        <span className="log-msg">{truncate(JSON.stringify(e.data), 240)}</span>
                      </div>
                    ))}
                  </div>
                </Card>
                <Card>
                  <div className="row"><h2 style={{ margin: 0 }}>Operator chat & task context</h2><div className="spacer" /><span className="muted small">{chatMessages.length} message(s)</span></div>
                  <details className="chat-context" open>
                    <summary className="muted small">Live context (status, planner reasoning, last tool calls)</summary>
                    <div className="stack" style={{ marginTop: 8 }}>
                      <div className="row"><span className="muted small">status</span><StatusPill status={task.data?.status || "unknown"} /><span className="muted small">coverage</span><Pill tone="info">{task.data ? `${task.data.coverage_percent.toFixed(0)}% (${task.data.coverage_tested}/${task.data.coverage_total})` : "—"}</Pill></div>
                      <div><div className="muted small">latest planner reasoning</div><div className="small" style={{ overflowWrap: "anywhere" }}>{latestIntent ? String((latestIntent.content as Record<string, unknown>).rationale || (latestIntent.content as Record<string, unknown>).goal || "(no rationale)") : "(none yet)"}</div></div>
                      <div><div className="muted small">last tool calls</div>{recentCalls.length === 0 ? <span className="muted small">none yet</span> : recentCalls.map(tc => <div key={tc.id} className="row" style={{ alignItems: "flex-start", borderTop: "1px dashed var(--line-soft)", paddingTop: 4 }}><span className="pill pill-muted" style={{ minWidth: 150 }}>{tc.tool_name}</span><StatusPill status={tc.status} /><span className="mono small" style={{ flex: 1, overflowWrap: "anywhere" }}>{tc.target || "(no target)"}</span><span className="muted small">{fmtTime(tc.created_at)}</span></div>)}</div>
                    </div>
                  </details>
                  <div className="chat-messages">
                    {chatMessages.length === 0 ? <p className="muted small">No chat yet. Messages are stored per task and steered into the next planner wake-up.</p> : chatMessages.map(m => <div key={m.id} className={"chat-msg " + (m.role === "human" ? "human" : "agent")}><div className="muted small">{m.role} · {fmtTime(m.created_at)}</div><div style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{m.content}</div></div>)}
                  </div>
                  {canWrite ? <div className="row" style={{ marginTop: 8 }}><input value={chatText} onChange={e => setChatText(e.target.value)} onKeyDown={e => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); sendChat(); } }} placeholder="Steer the planner (e.g. focus on auth bypass next)…" style={{ flex: 1 }} /><Button onClick={sendChat} disabled={chatBusy || !chatText.trim()}>{chatBusy ? "Sending…" : "Send"}</Button></div> : <p className="muted small">Read-only role: chat history/context is visible; only offense/admin can steer.</p>}
                </Card>
                <Card>
                  <h2>Agent output</h2>
                  {agentMessages.length === 0 ? <p className="muted small">No agent messages yet.</p> : agentMessages.map(m => (
                    <div key={m.id} style={{ marginBottom: 10 }}>
                      <div className="muted small">{m.role} · {fmtTime(m.created_at)}</div>
                      <pre className="json-block" style={{ maxHeight: 140 }}>{m.content}</pre>
                    </div>
                  ))}
                </Card>
              </div>
            </div>
          ) : null}

          {tab === "llm" ? <Card><h2>LLM assignment</h2><TaskLLMEditor taskId={id} readOnly={!canWrite} /></Card> : null}

          {tab === "graph" ? (
            <div className="grid grid-2">
              <Card>
                <h2>Exploration graph</h2>
                {graph.loading ? <Loading /> : null}
                {graph.error ? <ErrorBox message={graph.error} /> : null}
                {graph.data && graph.data.nodes.length === 0 ? <EmptyState title="Graph is empty" hint="The planner creates the goal/intent nodes when the task starts." /> : null}
                {graph.data && graph.data.nodes.length > 0 ? <GraphCanvas nodes={graphNodes} edges={graphEdges} onSelect={setSelectedNode} selectedId={selectedNode || undefined} rankdir="LR" height={560} /> : null}
                <p className="help">Edges: spawns, derived_from, yields, proves. Click a node for its content.</p>
              </Card>
              <Card>
                <h2>Node detail</h2>
                {selectedNodeData ? (
                  <div className="stack">
                    <div className="row"><Pill>{selectedNodeData.type}</Pill><span className="mono small">{selectedNodeData.id}</span></div>
                    <JsonBlock value={selectedNodeData.content} maxHeight={480} />
                  </div>
                ) : <p className="muted">Select a node in the graph.</p>}
              </Card>
            </div>
          ) : null}
        </>
      ) : null}

      {evidenceId ? (
        <div className="drawer-backdrop" onClick={() => setEvidenceId(null)}>
          <aside className="drawer" onClick={e => e.stopPropagation()}>
            <EvidenceViewer evidenceId={evidenceId} onClose={() => setEvidenceId(null)} />
          </aside>
        </div>
      ) : null}
    </div>
  );
}
