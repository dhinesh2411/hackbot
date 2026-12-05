"use client";

import React, { useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useApi } from "@/lib/hooks";
import type { ListResponse, MCPServerConfig } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, fmtTime, truncate } from "@/components/ui";

const DEFAULT_CONNECTION = JSON.stringify({ command: ["/usr/local/bin/hackbot-mcp-echo"] }, null, 2);
const ROLES = ["planner", "worker", "reporter"];
const RISKS = ["needs_approval", "safe", "destructive"];

export default function MCPServersPage() {
  const { role } = useAuth();
  const canWrite = role === "admin" || role === "offense";
  const data = useApi<ListResponse<MCPServerConfig>>("/api/mcp-servers");
  const [editing, setEditing] = useState("");
  const [name, setName] = useState("");
  const [transport, setTransport] = useState("stdio");
  const [connection, setConnection] = useState(DEFAULT_CONNECTION);
  const [enabled, setEnabled] = useState(true);
  const [roles, setRoles] = useState<string[]>(["worker"]);
  const [risk, setRisk] = useState("needs_approval");
  const [note, setNote] = useState("");
  const [test, setTest] = useState<{ ok: boolean; tools?: string[]; error?: string } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [aiDesc, setAiDesc] = useState("");
  const [aiNotice, setAiNotice] = useState("");

  const reset = () => {
    setEditing(""); setName(""); setTransport("stdio"); setConnection(DEFAULT_CONNECTION);
    setEnabled(true); setRoles(["worker"]); setRisk("needs_approval"); setNote(""); setTest(null); setError("");
  };
  const edit = (m: MCPServerConfig) => {
    setEditing(m.id); setName(m.name); setTransport(m.transport);
    setConnection(JSON.stringify(m.connection || {}, null, 2));
    setEnabled(m.enabled); setRoles(Array.isArray(m.allowed_agent_roles) ? m.allowed_agent_roles : ["worker"]);
    setRisk(m.risk_tier || "needs_approval"); setNote(m.note || ""); setTest(null); setError("");
  };
  const parseConnection = () => {
    try { return JSON.parse(connection); } catch { throw new Error("connection must be valid JSON"); }
  };
  const doTest = async () => {
    setBusy(true); setError(""); setTest(null);
    try {
      const out = await api<{ ok: boolean; tools?: string[]; error?: string }>("/api/mcp-servers/test", jsonInit("POST", { transport, connection: parseConnection() }));
      setTest(out);
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };
  const save = async () => {
    setBusy(true); setError("");
    try {
      const body = { name, transport, connection: parseConnection(), enabled, allowed_agent_roles: roles, risk_tier: risk, note };
      if (editing) await api(`/api/mcp-servers/${editing}`, jsonInit("PATCH", body));
      else await api("/api/mcp-servers", jsonInit("POST", body));
      data.refresh(); reset();
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };
  const remove = async (m: MCPServerConfig) => {
    if (!confirm(`Delete MCP server ${m.name}?`)) return;
    setError("");
    try { await api(`/api/mcp-servers/${m.id}`, { method: "DELETE" }); data.refresh(); if (editing === m.id) reset(); }
    catch (e) { setError(errMessage(e)); }
  };
  const toggle = async (m: MCPServerConfig) => {
    setError("");
    try { await api(`/api/mcp-servers/${m.id}`, jsonInit("PATCH", { enabled: !m.enabled })); data.refresh(); }
    catch (e) { setError(errMessage(e)); }
  };
  const toggleRole = (r: string) => setRoles(prev => prev.includes(r) ? prev.filter(x => x !== r) : [...prev, r]);
  const aiDraft = async () => {
    if (!aiDesc.trim()) return;
    setBusy(true); setError(""); setAiNotice("");
    try {
      const out = await api<{ text: string; error?: string; draft?: Record<string, unknown> }>("/api/helper", jsonInit("POST", { message: aiDesc, kind: "mcp" }));
      if (out.error) { setAiNotice(out.error); return; }
      const d = out.draft || {};
      setName(String(d.name || "ai-mcp-draft"));
      setTransport(String(d.transport || "stdio"));
      setConnection(JSON.stringify(d.connection || {}, null, 2));
      setEnabled(Boolean(d.enabled));
      setRoles(Array.isArray(d.allowed_agent_roles) ? d.allowed_agent_roles as string[] : ["worker"]);
      setRisk(String(d.risk_tier || "needs_approval"));
      setNote(String(d.note || "AI draft"));
      setEditing("");
      setAiNotice(out.text || "AI draft filled the form. Review, test, then save; nothing is active until you save.");
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="MCP Servers" description="Custom MCP servers merged into opencode agent configs. Default risk is needs_approval; every custom tool call still goes through the Hackbot gate. Allowed roles control which session configs include the server." />
      {error ? <ErrorBox message={error} /> : null}
      <div className="grid grid-2">
        {canWrite ? <Card>
          <h2>{editing ? "Edit MCP server" : "Add MCP server"}</h2>
          <div className="stack">
            <div className="notice"><strong>Describe a tool, AI drafts the config:</strong> for an existing MCP server/command/URL only. It never writes or deploys server code and never saves automatically.<div className="row" style={{ marginTop: 8 }}><input value={aiDesc} onChange={e => setAiDesc(e.target.value)} placeholder="e.g. use the bundled echo MCP test server" style={{ flex: 1 }} /><Button variant="ghost" onClick={aiDraft} disabled={busy || !aiDesc.trim()}>AI draft MCP config</Button></div>{aiNotice ? <div className="help">{aiNotice}</div> : null}</div>
            <Field label="Name"><input value={name} onChange={e => setName(e.target.value)} placeholder="internal-echo" /></Field>
            <div className="grid grid-2">
              <Field label="Transport"><select value={transport} onChange={e => setTransport(e.target.value)}><option value="stdio">stdio</option><option value="http">http</option><option value="sse">sse</option></select></Field>
              <Field label="Default risk"><select value={risk} onChange={e => setRisk(e.target.value)}>{RISKS.map(r => <option key={r} value={r}>{r}</option>)}</select></Field>
            </div>
            <Field label="Connection (JSON)" hint={transport === "stdio" ? '{"command":["/usr/local/bin/hackbot-mcp-echo"]}' : '{"url":"https://mcp.example.com","headers":{"Authorization":"Bearer …"}}'}>
              <textarea rows={6} value={connection} onChange={e => setConnection(e.target.value)} spellCheck={false} />
            </Field>
            <div className="field"><span>Allowed agent roles</span><div className="row">{ROLES.map(r => <label key={r} className="checkline"><input type="checkbox" checked={roles.includes(r)} onChange={() => toggleRole(r)} /> {r}</label>)}</div></div>
            <label className="checkline"><input type="checkbox" checked={enabled} onChange={e => setEnabled(e.target.checked)} /> Enabled</label>
            <Field label="Note"><input value={note} onChange={e => setNote(e.target.value)} placeholder="internal echo test server" /></Field>
            <div className="row"><Button onClick={doTest} disabled={busy || !name || !roles.length}>{busy ? "Testing…" : "Test connection"}</Button><Button onClick={save} disabled={busy || !name || !roles.length}>{editing ? "Save changes" : "Add server"}</Button>{editing ? <Button variant="ghost" onClick={reset}>Cancel</Button> : null}</div>
            {test ? test.ok ? <div className="notice">Connection OK — tools: <span className="mono">{test.tools?.join(", ")}</span></div> : <div className="error-box">Connection failed: {test.error}</div> : null}
            <p className="help">The test performs initialize + tools/list before save. The server is only merged into the selected agent roles at session start.</p>
          </div>
        </Card> : <Card><h2>Read-only role</h2><p className="muted">DFIR can inspect MCP server configs; only offense/admin can add, test, edit or delete them.</p></Card>}
        <Card>
          <h2>Configured servers</h2>
          {data.loading ? <Loading /> : data.error ? <ErrorBox message={data.error} /> : null}
          {!data.loading && (data.data?.items || []).length === 0 ? <EmptyState title="No custom MCP servers" hint="Add the echo test server to verify the pipeline." /> : null}
          <div className="stack">
            {(data.data?.items || []).map(m => <div key={m.id} className="mcp-card">
              <div className="row"><strong>{m.name}</strong><Pill tone={m.enabled ? "ok" : "muted"}>{m.enabled ? "enabled" : "disabled"}</Pill><Pill tone="info">{m.transport}</Pill><Pill tone={m.risk_tier === "safe" ? "ok" : m.risk_tier === "destructive" ? "bad" : "warn"}>{m.risk_tier}</Pill><div className="spacer" />{canWrite ? <><Button variant="ghost" className="btn-sm" onClick={() => edit(m)}>edit</Button><Button variant="ghost" className="btn-sm" onClick={() => toggle(m)}>{m.enabled ? "disable" : "enable"}</Button><Button variant="ghost" className="btn-sm" onClick={() => remove(m)}>delete</Button></> : null}</div>
              <div className="muted small">roles: {(m.allowed_agent_roles || []).join(", ") || "—"} · updated {fmtTime(m.updated_at)}</div>
              {m.note ? <div className="muted small">{m.note}</div> : null}
              <pre className="json-block" style={{ maxHeight: 140 }}>{JSON.stringify(m.connection, null, 2)}</pre>
            </div>)}
          </div>
          <p className="help">Test the echo server with <span className="mono">{"/usr/local/bin/hackbot-mcp-echo"}</span> in the container, or <span className="mono">bin/hackbot-mcp-echo</span> locally.</p>
        </Card>
      </div>
    </div>
  );
}
