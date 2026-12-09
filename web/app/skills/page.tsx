"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi } from "@/lib/hooks";
import type { ListResponse, Skill, SkillPolicy } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, fmtTime, truncate } from "@/components/ui";

type HelperDraft = { text: string; error?: string; draft?: { name?: string; description?: string; content?: string } };
const SOURCE_TONE: Record<string, "muted" | "info" | "ok"> = { builtin: "muted", imported: "info", "ai-generated": "ok" };

export default function SkillsPage() {
  const { role } = useAuth();
  const { selected } = useEngagement();
  const canWrite = role === "admin" || role === "offense";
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
  const [q, setQ] = useState("");
  const [tag, setTag] = useState("");
  const [enabledFilter, setEnabledFilter] = useState("all");
  const [offset, setOffset] = useState(0);
  const limit = 20;
  const policyApi = useApi<SkillPolicy>(selected ? `/api/engagements/${selected.id}/skill-policy` : null);
  const [polMode, setPolMode] = useState("manual");
  const [polWorker, setPolWorker] = useState("6");
  const [polPlanner, setPolPlanner] = useState("2");
  const [polReporter, setPolReporter] = useState("2");
  const [polChars, setPolChars] = useState("40000");
  const [polInclude, setPolInclude] = useState("");
  const [polExclude, setPolExclude] = useState("");
  const [polBusy, setPolBusy] = useState(false);
  const [polMsg, setPolMsg] = useState("");
  const [importDir, setImportDir] = useState("");
  const [importBusy, setImportBusy] = useState(false);
  const [importMsg, setImportMsg] = useState("");

  useEffect(() => { setOffset(0); }, [q, tag, enabledFilter]);
  useEffect(() => {
    const p = policyApi.data;
    if (!p) return;
    setPolMode(p.mode || "manual");
    setPolWorker(String(p.max_worker || 6));
    setPolPlanner(String(p.max_planner || 2));
    setPolReporter(String(p.max_reporter || 2));
    setPolChars(String(p.max_chars || 40000));
    setPolInclude((p.include || []).join(", "));
    setPolExclude((p.exclude || []).join(", "));
  }, [policyApi.data]);

  const listPath = useMemo(() => {
    const params = new URLSearchParams({ limit: String(limit), offset: String(offset) });
    if (q.trim()) params.set("q", q.trim());
    if (tag.trim()) params.set("tag", tag.trim());
    if (enabledFilter !== "all") params.set("enabled", enabledFilter);
    return `/api/skills?${params.toString()}`;
  }, [q, tag, enabledFilter, offset, limit]);
  const skills = useApi<ListResponse<Skill>>(listPath);

  const reset = () => { setEditing(""); setName(""); setDescription(""); setContent(""); setFiles([]); setSource("imported"); setError(""); setNotice(""); };
  const edit = async (s: Skill) => {
    setBusy(true); setError(""); setNotice("");
    try {
      const full = await api<Skill>(`/api/skills/${s.id}`);
      setEditing(full.id); setName(full.name); setDescription(full.description);
      setContent(full.content || ""); setFiles(Array.isArray(full.files) ? full.files : []);
      setSource(full.source); setError(""); setNotice("");
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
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
  const toggleEnabled = async (s: Skill) => {
    setBusy(true); setError("");
    try { await api(`/api/skills/${s.id}`, jsonInit("PATCH", { enabled: !s.enabled })); skills.refresh(); }
    catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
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
  const total = Number(skills.data?.total || 0);
  const canPrev = offset > 0;
  const canNext = offset + limit < total;
  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Skills" description="Metadata-only catalog. Full skill content is fetched only when you edit a skill; attach selected skills to a task role on the Agents page." />
      {error ? <ErrorBox message={error} /> : null}
      {notice ? <div className="notice">{notice}</div> : null}
      <Card>
        <h2>Skill policy</h2>
        <p className="muted small">Auto mode snapshots planner/worker/reporter skills when a task starts. Empty roles are filled; manual role attachments are preserved.</p>
        {policyApi.error ? <ErrorBox message={policyApi.error} /> : null}
        <div className="grid grid-4">
          <Field label="Mode"><select value={polMode} disabled={!canWrite} onChange={e => setPolMode(e.target.value)}><option value="manual">manual</option><option value="auto">auto</option><option value="off">off</option></select></Field>
          <Field label="Max worker"><input type="number" min={1} max={100} value={polWorker} disabled={!canWrite} onChange={e => setPolWorker(e.target.value)} /></Field>
          <Field label="Max planner"><input type="number" min={1} max={100} value={polPlanner} disabled={!canWrite} onChange={e => setPolPlanner(e.target.value)} /></Field>
          <Field label="Max reporter"><input type="number" min={1} max={100} value={polReporter} disabled={!canWrite} onChange={e => setPolReporter(e.target.value)} /></Field>
        </div>
        <Card>
        <h2>Bulk import from server directory</h2>
        <p className="muted small">Server-side path (read-only). Use the canonical skills root, e.g. <span className="mono">/home/hackbot/.agents/skills</span> or <span className="mono">~/.agents/skills</span>. Import is idempotent and never attaches skills.</p>
        <div className="row"><input value={importDir} onChange={e => setImportDir(e.target.value)} placeholder="/home/hackbot/.agents/skills" style={{ flex: 1 }} />
          <Button variant="ghost" disabled={importBusy || !importDir.trim()} onClick={async () => {
            setImportBusy(true); setImportMsg("");
            try {
              const out = await api<{ imported: number; updated: number; skipped: number; errors?: string[] }>("/api/skills/import", jsonInit("POST", { dir: importDir.trim(), dry_run: true }));
              setImportMsg(`Dry run: ${out.imported} new, ${out.updated} updated, ${out.skipped} skipped, ${(out.errors || []).length} errors.`);
            } catch (e) { setImportMsg(errMessage(e)); }
            finally { setImportBusy(false); }
          }}>Dry run</Button>
          <Button disabled={importBusy || !importDir.trim()} onClick={async () => {
            setImportBusy(true); setImportMsg("");
            try {
              const out = await api<{ imported: number; updated: number; skipped: number; errors?: string[] }>("/api/skills/import", jsonInit("POST", { dir: importDir.trim(), dry_run: false }));
              setImportMsg(`Imported ${out.imported}, updated ${out.updated}, skipped ${out.skipped}, ${(out.errors || []).length} errors.`);
              skills.refresh();
            } catch (e) { setImportMsg(errMessage(e)); }
            finally { setImportBusy(false); }
          }}>{importBusy ? "Working…" : "Import"}</Button></div>
        {importMsg ? <div className="notice">{importMsg}</div> : null}
      </Card>
      <div className="grid grid-2">
          <Field label="Max total chars"><input type="number" min={1000} max={200000} value={polChars} disabled={!canWrite} onChange={e => setPolChars(e.target.value)} /></Field>
          <Field label="Include (comma-separated names/tags/categories)"><input value={polInclude} disabled={!canWrite} onChange={e => setPolInclude(e.target.value)} placeholder="hunt-*, bb-methodology" /></Field>
        </div>
        <Field label="Exclude (comma-separated)"><input value={polExclude} disabled={!canWrite} onChange={e => setPolExclude(e.target.value)} placeholder="ai-*, claude-video-*" /></Field>
        {canWrite ? <div className="row"><Button variant="ghost" disabled={polBusy} onClick={async () => {
          if (!selected) return;
          setPolBusy(true); setPolMsg("");
          try {
            const split = (v: string) => v.split(",").map(s => s.trim()).filter(Boolean);
            await api(`/api/engagements/${selected.id}/skill-policy`, jsonInit("PUT", {
              mode: polMode, max_worker: Number(polWorker) || 6, max_planner: Number(polPlanner) || 2,
              max_reporter: Number(polReporter) || 2, max_chars: Number(polChars) || 40000,
              include: split(polInclude), exclude: split(polExclude),
            }));
            setPolMsg("Policy saved."); policyApi.refresh();
          } catch (e) { setPolMsg(errMessage(e)); }
          finally { setPolBusy(false); }
        }}>{polBusy ? "Saving…" : "Save policy"}</Button>{polMsg ? <span className="muted small">{polMsg}</span> : null}</div> : <p className="muted small">Read-only role.</p>}
      </Card>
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
          <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
            <input value={q} onChange={e => { setQ(e.target.value); setOffset(0); }} placeholder="Search name/description/tag" style={{ flex: "1 1 180px" }} />
            <input value={tag} onChange={e => { setTag(e.target.value); setOffset(0); }} placeholder="Exact tag" style={{ flex: "0 1 140px" }} />
            <select value={enabledFilter} onChange={e => { setEnabledFilter(e.target.value); setOffset(0); }}>
              <option value="all">all</option><option value="true">enabled</option><option value="false">disabled</option>
            </select>
          </div>
          <div className="muted small" style={{ margin: "8px 0" }}>{total} matching skill(s) · page offset {offset}</div>
          {skills.loading ? <Loading /> : skills.error ? <ErrorBox message={skills.error} /> : null}
          {!skills.loading && (skills.data?.items || []).length === 0 ? <EmptyState title="No skills" hint="Import a markdown skill or let the helper draft one." /> : null}
          <div className="stack">
            {(skills.data?.items || []).map(s => <div key={s.id} className="skill-card">
              <div className="row"><strong>{s.name}</strong><Pill tone={SOURCE_TONE[s.source] || "muted"}>{s.source}</Pill>{s.enabled === false ? <Pill tone="bad">disabled</Pill> : null}<div className="spacer" />{canWrite ? <><Button variant="ghost" className="btn-sm" onClick={() => edit(s)} disabled={busy}>edit</Button><Button variant="ghost" className="btn-sm" onClick={() => toggleEnabled(s)} disabled={busy}>{s.enabled === false ? "enable" : "disable"}</Button><Button variant="ghost" className="btn-sm" onClick={() => remove(s)}>delete</Button></> : null}</div>
              <div className="muted small">{s.description || "—"}</div>
              <div className="muted small">{(s.tags || []).length ? (s.tags || []).join(", ") : "no tags"} · {s.category || "uncategorized"} · {s.content_chars || 0} chars · {s.pack || "no pack"}</div>
              <div className="muted small">updated {fmtTime(s.updated_at)}{s.source_path ? ` · ${truncate(s.source_path, 120)}` : ""}</div>
            </div>)}
          </div>
          <div className="row" style={{ marginTop: 10 }}><Button variant="ghost" onClick={() => setOffset(Math.max(0, offset - limit))} disabled={!canPrev || skills.loading}>Previous</Button><Button variant="ghost" onClick={() => setOffset(offset + limit)} disabled={!canNext || skills.loading}>Next</Button></div>
        </Card>
      </div>
    </div>
  );
}

function helperName(s: string) {
  return s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 60) || "draft-skill";
}
