"use client";

import React, { useRef, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi } from "@/lib/hooks";
import type { ListResponse, Skill } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, fmtTime, truncate } from "@/components/ui";

type HelperDraft = { text: string; error?: string; draft?: { name?: string; description?: string; content?: string } };
const SOURCE_TONE: Record<string, "muted" | "info" | "ok"> = { builtin: "muted", imported: "info", "ai-generated": "ok" };

export default function SkillsPage() {
  const { role } = useAuth();
  const { selected } = useEngagement();
  const canWrite = role === "admin" || role === "offense";
  const skills = useApi<ListResponse<Skill>>("/api/skills");
  const fileRef = useRef<HTMLInputElement>(null);
  const [editing, setEditing] = useState("");
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [content, setContent] = useState("");
  const [files, setFiles] = useState<Array<{ name: string; content: string }>>([]);
  const [source, setSource] = useState("imported");
  const [desc, setDesc] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const reset = () => { setEditing(""); setName(""); setDescription(""); setContent(""); setFiles([]); setSource("imported"); setError(""); setNotice(""); };
  const edit = (s: Skill) => {
    setEditing(s.id); setName(s.name); setDescription(s.description); setContent(s.content);
    setFiles(Array.isArray(s.files) ? s.files : []); setSource(s.source); setError(""); setNotice("");
  };
  const save = async () => {
    setBusy(true); setError(""); setNotice("");
    try {
      const body = { name, description, content, files, source };
      if (editing) await api(`/api/skills/${editing}`, jsonInit("PATCH", body));
      else await api("/api/skills", jsonInit("POST", body));
      skills.refresh(); setNotice(editing ? "Skill updated." : "Skill saved."); reset();
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };
  const remove = async (s: Skill) => {
    if (!confirm(`Delete skill ${s.name}?`)) return;
    setError("");
    try { await api(`/api/skills/${s.id}`, { method: "DELETE" }); skills.refresh(); if (editing === s.id) reset(); }
    catch (e) { setError(errMessage(e)); }
  };
  const importFiles = async (list: FileList | null) => {
    if (!list?.length) return;
    const out: Array<{ name: string; content: string }> = [];
    let main = "";
    for (const f of Array.from(list)) {
      const text = await f.text();
      out.push({ name: f.name, content: text });
      if (!main && /\.(md|markdown|txt)$/i.test(f.name)) main = text;
    }
    setFiles(out); setContent(main); setName((prev) => prev || (list[0]?.name || "imported-skill").replace(/\.[^.]+$/, ""));
    setSource("imported"); setNotice("Files loaded. Review and save.");
  };
  const aiDraft = async () => {
    if (!desc.trim()) return;
    setBusy(true); setError(""); setNotice("");
    try {
      const out = await api<HelperDraft>("/api/helper", jsonInit("POST", { engagement_id: selected?.id, message: desc, kind: "skill" }));
      const d = out.draft;
      if (d) { setName(d.name || helperName(desc)); setDescription(d.description || desc); setContent(d.content || ""); setSource("ai-generated"); setEditing(""); }
      setNotice(out.error || out.text || "AI draft filled the form. Review and save; nothing is active until you save.");
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };
  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Skills" description="Reusable instruction bundles imported from disk or drafted by the helper. Attach selected skills to a task role on the Agents page; the worker session receives them in its system prompt and opencode skill workspace." />
      {error ? <ErrorBox message={error} /> : null}
      {notice ? <div className="notice">{notice}</div> : null}
      <div className="grid grid-2">
        {canWrite ? <Card>
          <h2>{editing ? "Edit skill" : "Import / create skill"}</h2>
          <div className="stack">
            <div className="row"><input ref={fileRef} type="file" multiple accept=".md,.markdown,.txt,.json,.yaml,.yml" onChange={e => importFiles(e.target.files)} /><Button variant="ghost" onClick={() => fileRef.current?.click()}>Choose files</Button></div>
            <Field label="Name"><input value={name} onChange={e => setName(e.target.value)} /></Field>
            <Field label="Description"><input value={description} onChange={e => setDescription(e.target.value)} /></Field>
            <Field label="Source"><select value={source} onChange={e => setSource(e.target.value)}><option value="imported">imported</option><option value="builtin">builtin</option><option value="ai-generated">ai-generated</option></select></Field>
            <Field label="Instructions (markdown)"><textarea rows={14} value={content} onChange={e => setContent(e.target.value)} spellCheck={false} /></Field>
            {files.length > 1 ? <p className="muted small">Supporting files loaded: {files.map(f => f.name).join(", ")}</p> : null}
            <div className="row"><Button onClick={save} disabled={busy || !name.trim()}>{editing ? "Save changes" : "Save skill"}</Button>{editing ? <Button variant="ghost" onClick={reset}>Cancel</Button> : null}</div>
            <div className="notice"><strong>Create skill with AI:</strong> describe a repeatable procedure. The helper drafts markdown; you review and save separately.<div className="row" style={{ marginTop: 8 }}><input value={desc} onChange={e => setDesc(e.target.value)} placeholder="e.g. check JS bundles for source maps and secrets" style={{ flex: 1 }} /><Button variant="ghost" onClick={aiDraft} disabled={busy || !desc.trim()}>AI draft skill</Button></div></div>
          </div>
        </Card> : <Card><h2>Read-only role</h2><p className="muted">DFIR can inspect skills; offense/admin can import or edit them.</p></Card>}
        <Card>
          <h2>Registered skills</h2>
          {skills.loading ? <Loading /> : skills.error ? <ErrorBox message={skills.error} /> : null}
          {!skills.loading && (skills.data?.items || []).length === 0 ? <EmptyState title="No skills" hint="Import a markdown skill or let the helper draft one." /> : null}
          <div className="stack">
            {(skills.data?.items || []).map(s => <div key={s.id} className="skill-card">
              <div className="row"><strong>{s.name}</strong><Pill tone={SOURCE_TONE[s.source] || "muted"}>{s.source}</Pill><div className="spacer" />{canWrite ? <><Button variant="ghost" className="btn-sm" onClick={() => edit(s)}>edit</Button><Button variant="ghost" className="btn-sm" onClick={() => remove(s)}>delete</Button></> : null}</div>
              <div className="muted small">{s.description || "—"}</div>
              <pre className="json-block" style={{ maxHeight: 180 }}>{truncate(s.content, 1200)}</pre>
              <div className="muted small">updated {fmtTime(s.updated_at)} · {(s.files || []).length} supporting file(s)</div>
            </div>)}
          </div>
        </Card>
      </div>
    </div>
  );
}

function helperName(s: string) {
  return s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 60) || "draft-skill";
}
