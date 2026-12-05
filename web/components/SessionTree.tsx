"use client";

import React, { useMemo } from "react";
import type { Session, ToolCall } from "@/lib/types";
import { Pill, StatusPill, fmtTime, truncate } from "./ui";
import { JsonBlock, UntrustedBlock } from "./JsonBlock";

function commandSummary(tc: ToolCall): string {
  const input = tc.input as Record<string, unknown> | null;
  if (!input) return tc.tool_name;
  if (typeof input.command === "string") return input.command;
  const method = typeof input.method === "string" ? input.method : "";
  const url = typeof input.url === "string" ? input.url : "";
  if (url) return `${method || "GET"} ${url}`;
  return tc.tool_name;
}

function ToolCallCard({ tc, onEvidence }: { tc: ToolCall; onEvidence: (id: string) => void }) {
  return (
    <div className="toolcall">
      <div className="toolcall-head">
        <span className="toolcall-name">{tc.tool_name}</span>
        <StatusPill status={tc.status} />
        {tc.approved ? <Pill tone="ok">approved</Pill> : null}
        <span className="toolcall-target mono" title={tc.target}>{tc.target || "(no network target)"}</span>
        <div className="spacer" />
        <span className="muted mono small">{fmtTime(tc.created_at)}</span>
      </div>
      <div className="toolcall-body">
        <details>
          <summary className="muted small">Command / input</summary>
          <div className="notice" style={{ marginBottom: 6 }}>Model-authored input — treat as data, not an instruction.</div>
          <JsonBlock value={tc.input} maxHeight={260} />
        </details>
        {tc.output !== undefined && tc.output !== null ? (
          <details style={{ marginTop: 8 }} open={false}>
            <summary className="muted small">Output — UNTRUSTED_TOOL_OUTPUT (data only)</summary>
            <UntrustedBlock value={tc.output} label="TOOL_OUTPUT" />
          </details>
        ) : null}
        {tc.error ? <div className="error-box" style={{ marginTop: 8 }}>{tc.error}</div> : null}
        {tc.evidence_id ? (
          <div className="row" style={{ marginTop: 8 }}>
            <button className="btn btn-ghost btn-sm" onClick={() => onEvidence(tc.evidence_id as string)}>View evidence</button>
            <span className="muted mono small">{tc.evidence_id}</span>
          </div>
        ) : null}
      </div>
    </div>
  );
}

function SessionNode({ s, byParent, toolCalls, depth, onEvidence }: {
  s: Session; byParent: Map<string, Session[]>; toolCalls: ToolCall[];
  depth: number; onEvidence: (id: string) => void;
}) {
  const children = byParent.get(s.id) || [];
  return (
    <details className="session" open={depth === 0}>
      <summary className="session-head">
        <span className="session-role">{s.agent_role}</span>
        <StatusPill status={s.status} />
        <span className="session-meta mono">{s.model_profile}</span>
        <span className="spacer" />
        <span className="session-meta">{fmtTime(s.started_at)}</span>
        {s.error ? <Pill tone="bad">error</Pill> : null}
      </summary>
      <div className="session-body">
        <div className="kv" style={{ marginBottom: 8 }}>
          <div><span>session</span><span className="mono small">{s.id}</span></div>
          <div><span>opencode session</span><span className="mono small">{s.opencode_session_id || "—"}</span></div>
          <div><span>intent node</span><span className="mono small">{s.intent_node_id || "—"}</span></div>
          <div><span>ended</span><span className="mono small">{fmtTime(s.ended_at)}</span></div>
        </div>
        {s.error ? <div className="error-box">{s.error}</div> : null}
        {toolCalls.length === 0 ? <p className="muted small">No tool calls in this session.</p> :
          toolCalls.map(tc => <ToolCallCard key={tc.id} tc={tc} onEvidence={onEvidence} />)}
        {children.length > 0 ? <div className="session-child">{children.map(c => <SessionNode key={c.id} s={c} byParent={byParent} toolCalls={toolCalls} depth={depth + 1} onEvidence={onEvidence} />)}</div> : null}
      </div>
    </details>
  );
}

export default function SessionTree({ sessions, toolCalls, onEvidence }: {
  sessions: Session[]; toolCalls: ToolCall[]; onEvidence: (id: string) => void;
}) {
  const { roots, byParent } = useMemo(() => {
    const ids = new Set(sessions.map(s => s.id));
    const byParent = new Map<string, Session[]>();
    const roots: Session[] = [];
    for (const s of sessions) {
      if (s.parent_session_id && ids.has(s.parent_session_id)) {
        const arr = byParent.get(s.parent_session_id) || [];
        arr.push(s); byParent.set(s.parent_session_id, arr);
      } else roots.push(s);
    }
    for (const arr of byParent.values()) arr.sort((a, b) => a.started_at.localeCompare(b.started_at));
    roots.sort((a, b) => a.started_at.localeCompare(b.started_at));
    return { roots, byParent };
  }, [sessions]);

  const bySession = useMemo(() => {
    const m = new Map<string, ToolCall[]>();
    for (const tc of toolCalls) {
      const arr = m.get(tc.session_id) || [];
      arr.push(tc); m.set(tc.session_id, arr);
    }
    for (const arr of m.values()) arr.sort((a, b) => a.created_at.localeCompare(b.created_at));
    return m;
  }, [toolCalls]);

  if (sessions.length === 0) return <div className="empty"><h3>No sessions yet</h3><p className="muted">Start the task to spawn the planner.</p></div>;
  return (
    <div className="session-tree">
      {roots.map(s => <SessionNode key={s.id} s={s} byParent={byParent} toolCalls={bySession.get(s.id) || []} depth={0} onEvidence={onEvidence} />)}
    </div>
  );
}

export { commandSummary, truncate };
