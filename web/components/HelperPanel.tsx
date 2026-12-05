"use client";

import React, { useState } from "react";
import { usePathname } from "next/navigation";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useQueryParam } from "@/lib/hooks";
import { Button } from "./ui";

interface Msg { id: number; role: "user" | "helper"; text: string; }
interface HelperResp { text: string; error?: string; engine?: string; draft?: unknown; }

export default function HelperPanel() {
  const { token } = useAuth();
  const { selected } = useEngagement();
  const pathname = usePathname();
  const queryId = useQueryParam("id");
  const taskId = pathname.startsWith("/tasks/detail") ? queryId : "";
  const [open, setOpen] = useState(false);
  const [input, setInput] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [msgs, setMsgs] = useState<Msg[]>([{ id: 1, role: "helper", text: "I’m the read-only Hackbot helper. I can summarize the selected engagement, explain a finding/tool call, or draft scope/approval rules, an agent, a skill, or an MCP config for you to review. I never save or execute anything." }]);
  const next = React.useRef(2);
  if (!token) return null;
  const send = async () => {
    if (!input.trim()) return;
    const text = input.trim(); setInput(""); setError("");
    setMsgs(prev => [...prev, { id: next.current++, role: "user", text }]);
    setBusy(true);
    try {
      const out = await api<HelperResp>("/api/helper", jsonInit("POST", { engagement_id: selected?.id, task_id: taskId || undefined, message: text, kind: "chat" }));
      setMsgs(prev => [...prev, { id: next.current++, role: "helper", text: out.error || out.text || "(no answer)" }]);
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };
  return (
    <>
      <button className="helper-fab" onClick={() => setOpen(o => !o)} aria-label="Open AI helper">{open ? "×" : "AI"}</button>
      {open ? <aside className="helper-panel">
        <div className="row"><strong>AI helper</strong><span className="pill pill-muted">read + draft</span><div className="spacer" /><Button variant="ghost" className="btn-sm" onClick={() => setOpen(false)}>close</Button></div>
        <p className="muted small">Context: {selected?.name || "no engagement selected"}{taskId ? " · task selected" : ""}. Answers use the same role-scoped APIs as this screen. Drafts never auto-save and tools never execute.</p>
        <div className="helper-msgs">{msgs.map(m => <div key={m.id} className={"chat-msg " + (m.role === "user" ? "human" : "agent")}><div className="muted small">{m.role}</div><div style={{ whiteSpace: "pre-wrap" }}>{m.text}</div></div>)}</div>
        {error ? <div className="error-box">{error}</div> : null}
        <div className="row"><textarea rows={2} value={input} onChange={e => setInput(e.target.value)} onKeyDown={e => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); send(); } }} placeholder="Ask about coverage, findings, or draft a config…" style={{ flex: 1 }} /><Button onClick={send} disabled={busy || !input.trim()}>{busy ? "…" : "Send"}</Button></div>
      </aside> : null}
    </>
  );
}
