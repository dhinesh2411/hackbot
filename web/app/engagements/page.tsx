"use client";

import React, { useEffect, useState } from "react";
import { api, downloadFile, errMessage, jsonInit } from "@/lib/api";
import { useEngagement } from "@/lib/engagement";
import { useApi } from "@/lib/hooks";
import type { Engagement, EngagementMemory, ListResponse, ScopeRules } from "@/lib/types";
import ScopeEditor from "@/components/ScopeEditor";
import { Button, Card, ErrorBox, EmptyState, Field, Loading, PageHeader, Pill, Stat, fmtTime, scopeSummary } from "@/components/ui";

export default function EngagementsPage() {
  const { engagements, selected, selectedId, select, refresh, loading, error: listError } = useEngagement();
  const [name, setName] = useState("");
  const [coverageProfile, setCoverageProfile] = useState<"quick" | "standard" | "deep">("standard");
  const [createRules, setCreateRules] = useState<ScopeRules>({});
  const [createValid, setCreateValid] = useState(false);
  const [editRules, setEditRules] = useState<ScopeRules>({});
  const [editValid, setEditValid] = useState(false);
  const [createError, setCreateError] = useState("");
  const [saveError, setSaveError] = useState("");
  const [aiScopeDesc, setAiScopeDesc] = useState("");
  const [scopeDraft, setScopeDraft] = useState<ScopeRules | null>(null);
  const [scopeDraftKey, setScopeDraftKey] = useState(0);
  const [aiScopeBusy, setAiScopeBusy] = useState(false);
  const [saving, setSaving] = useState(false);
  const [creating, setCreating] = useState(false);
  const [checkTarget, setCheckTarget] = useState("https://app.example.com/api");
  const [checkResult, setCheckResult] = useState<Record<string, unknown> | null>(null);
  const [checkError, setCheckError] = useState("");
  const [memoryText, setMemoryText] = useState("");
  const [memoryTitle, setMemoryTitle] = useState("");
  const [memoryBusy, setMemoryBusy] = useState(false);
  const [memoryError, setMemoryError] = useState("");

  const coverage = useApi<{ total: number; tested: number; untested: number; percent: number }>(
    selected ? `/api/engagements/${selected.id}/coverage` : null
  );
  const memories = useApi<ListResponse<EngagementMemory>>(
    selected ? `/api/engagements/${selected.id}/memories?limit=20` : null
  );

  useEffect(() => {
    if (selected) {
      setEditRules((selected.scope_rules || {}) as ScopeRules);
      setCoverageProfile(selected.coverage_profile || "standard");
    }
  }, [selected]);

  const create = async (e: React.FormEvent) => {
    e.preventDefault();
    setCreateError(""); setCreating(true);
    if (!createValid) { setCreateError("Add at least one valid include scope row (default deny)."); setCreating(false); return; }
    try {
      const eng = await api<Engagement>("/api/engagements", jsonInit("POST", { name, scope_rules: createRules, coverage_profile: coverageProfile }));
      select(eng.id);
      refresh();
      setName("");
      setCheckResult(null);
    } catch (e) { setCreateError(errMessage(e)); }
    finally { setCreating(false); }
  };

  const saveScope = async () => {
    if (!selected) return;
    setSaveError(""); setSaving(true);
    if (!editValid) { setSaveError("Add at least one valid include scope row (default deny)."); setSaving(false); return; }
    try {
      await api(`/api/engagements/${selected.id}`, jsonInit("PATCH", { scope_rules: editRules, coverage_profile: coverageProfile }));
      refresh();
    } catch (e) { setSaveError(errMessage(e)); }
    finally { setSaving(false); }
  };

  const draftScope = async () => {
    if (!aiScopeDesc.trim()) return;
    setAiScopeBusy(true); setCreateError("");
    try {
      const out = await api<{ text: string; error?: string; draft?: ScopeRules }>("/api/helper", jsonInit("POST", { engagement_id: selected?.id, message: aiScopeDesc, kind: "scope" }));
      if (out.draft) { setScopeDraft(out.draft); setScopeDraftKey(k => k + 1); }
      if (out.error) setCreateError(out.error);
    } catch (e) { setCreateError(errMessage(e)); }
    finally { setAiScopeBusy(false); }
  };
  const addMemory = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected || !memoryText.trim()) return;
    setMemoryBusy(true); setMemoryError("");
    try {
      await api(`/api/engagements/${selected.id}/memories`, jsonInit("POST", {
        kind: "note", title: memoryTitle.trim() || memoryText.trim().slice(0, 120), content: memoryText.trim(),
      }));
      setMemoryText(""); setMemoryTitle(""); memories.refresh();
    } catch (e) { setMemoryError(errMessage(e)); }
    finally { setMemoryBusy(false); }
  };

  const check = async () => {
    if (!selected) return;
    setCheckError(""); setCheckResult(null);
    try {
      const out = await api<Record<string, unknown>>(`/api/engagements/${selected.id}/scope-check`, jsonInit("POST", { target: checkTarget }));
      setCheckResult(out);
    } catch (e) { setCheckError(errMessage(e)); }
  };

  const remove = async () => {
    if (!selected) return;
    if (!confirm(`Delete engagement "${selected.name}"? This cascades assets, tasks, findings, evidence and tool calls.`)) return;
    try {
      await api(`/api/engagements/${selected.id}?confirm=true`, { method: "DELETE" });
      select("");
      refresh();
    } catch (e) { setSaveError(errMessage(e)); }
  };

  return (
    <div className="stack" style={{ gap: 20 }}>
      <PageHeader title="Engagements" description="Authorized scope, assets and tasks live under one engagement. The top bar keeps your selection." />
      <div className="grid grid-2">
        <Card>
          <h2>New engagement</h2>
          <form className="stack" onSubmit={create}>
            <Field label="Name"><input value={name} onChange={e => setName(e.target.value)} placeholder="ACME internal Q4" required /></Field>
            <Field label="Coverage profile" hint="quick = 6 classes, standard = 12, deep = all 20. Use quick for a short event window.">
              <select value={coverageProfile} onChange={e => setCoverageProfile(e.target.value as "quick" | "standard" | "deep")}>
                <option value="quick">quick — 6 classes</option>
                <option value="standard">standard — 12 classes</option>
                <option value="deep">deep — 20 classes</option>
              </select>
            </Field>
            <div className="field"><span>Scope</span>
              <div className="row" style={{ marginBottom: 8 }}><input value={aiScopeDesc} onChange={e => setAiScopeDesc(e.target.value)} placeholder="AI draft scope: describe targets, e.g. lab at 127.0.0.1:18080 excluding /admin" style={{ flex: 1 }} /><Button type="button" variant="ghost" onClick={draftScope} disabled={aiScopeBusy || !aiScopeDesc.trim()}>{aiScopeBusy ? "Drafting…" : "AI draft scope"}</Button></div>
              <ScopeEditor key={`create-scope-${scopeDraftKey}`} initial={scopeDraft || undefined} onChange={(r, ok) => { setCreateRules(r); setCreateValid(ok); }} />
            </div>
            <div className="row"><Button type="submit" disabled={creating || !createValid}>{creating ? "Creating…" : "Create engagement"}</Button><span className="muted small">Empty scope is blocked; excludes always win.</span></div>
            {createError ? <ErrorBox message={createError} /> : null}
          </form>
        </Card>
        <Card>
          <h2>Engagements</h2>
          {loading ? <Loading /> : null}
          {listError ? <ErrorBox message={listError} /> : null}
          {!loading && engagements.length === 0 ? <EmptyState title="No engagements" hint="Create the first authorized scope to start." /> : null}
          {engagements.length ? (
            <div className="table-wrap">
              <table>
                <thead><tr><th>Name</th><th>Scope</th><th>Created</th><th></th></tr></thead>
                <tbody>
                  {engagements.map(e => (
                    <tr key={e.id} style={e.id === selectedId ? { background: "var(--selected)" } : undefined}>
                      <td><strong>{e.name}</strong><div className="muted mono small">{e.id.slice(0, 8)} · {e.coverage_profile || "standard"}</div></td>
                      <td className="muted">{scopeSummary(e.scope_rules)}</td>
                      <td className="muted small">{fmtTime(e.created_at)}</td>
                      <td className="right"><Button variant={e.id === selectedId ? "primary" : "ghost"} className="btn-sm" onClick={() => select(e.id)}>{e.id === selectedId ? "Selected" : "Select"}</Button></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : null}
        </Card>
      </div>

      {selected ? (
        <>
          <PageHeader title={selected.name} description={<span className="mono">{selected.id}</span>}
            actions={<>
              <Button variant="ghost" onClick={() => downloadFile(`/api/engagements/${selected.id}/report.md?download=1`, `hackbot-${selected.name.replace(/\s+/g, "-")}.md`)}>Report .md</Button>
              <Button onClick={() => window.open(`/api/engagements/${selected.id}/report.html?print=1`, "_blank", "noopener,noreferrer")}>Findings Report PDF</Button>
              <Button variant="danger" onClick={remove}>Delete</Button>
            </>} />
          <div className="grid grid-4">
            <Stat label="Assets" value={coverage.data?.total ?? "—"} sub={coverage.data ? `${coverage.data.tested} tested` : undefined} />
            <Stat label="Coverage" value={coverage.data ? `${coverage.data.percent.toFixed(0)}%` : "—"} sub="anchored fact/finding" />
            <Stat label="Tasks" value={engagements.find(e => e.id === selectedId) ? `${selected.id.slice(0, 8)}…` : "—"} sub="open Tasks for the list" />
            <Stat label="Scope" value={scopeSummary(selected.scope_rules)} sub="hard gate" />
          </div>
          <div className="grid grid-2">
            <Card>
              <h2>Scope rules</h2>
              <Field label="Coverage profile" hint="Controls how many classes the Coverage Matrix counts. Findings/evidence can still use any canonical class.">
                <select value={coverageProfile} onChange={e => setCoverageProfile(e.target.value as "quick" | "standard" | "deep")}>
                  <option value="quick">quick — 6 classes (fastest)</option>
                  <option value="standard">standard — 12 classes</option>
                  <option value="deep">deep — 20 classes</option>
                </select>
              </Field>
              <ScopeEditor key={selected.id} initial={selected.scope_rules as ScopeRules} onChange={(r, ok) => { setEditRules(r); setEditValid(ok); }} />
              <div className="row" style={{ marginTop: 10 }}><Button onClick={saveScope} disabled={saving || !editValid}>{saving ? "Saving…" : "Save scope & profile"}</Button></div>
              {saveError ? <ErrorBox message={saveError} /> : null}
            </Card>
            <Card>
              <h2>Scope check</h2>
              <Field label="Target (URL / host / CIDR)"><input value={checkTarget} onChange={e => setCheckTarget(e.target.value)} /></Field>
              <div className="row" style={{ marginTop: 10 }}><Button onClick={check}>Test target</Button></div>
              {checkError ? <ErrorBox message={checkError} /> : null}
              {checkResult ? (
                <div className="stack" style={{ marginTop: 12 }}>
                  <div className="row"><Pill tone={checkResult.allowed ? "ok" : "bad"}>{checkResult.allowed ? "ALLOWED" : "DENIED"}</Pill><span className="muted small">{String(checkResult.reason || "")}</span></div>
                  <pre className="json-block">{JSON.stringify(checkResult, null, 2)}</pre>
                </div>
              ) : <p className="muted small" style={{ marginTop: 10 }}>Runs the same compiled scope engine as the tool gate.</p>}
            </Card>
          </div>
          <Card>
            <div className="row"><h2 style={{ margin: 0 }}>Learning memory</h2><div className="spacer" /><Pill tone="muted">{memories.data?.total ?? 0} note(s)</Pill></div>
            <p className="muted small">Findings and fix-verification results automatically leave lessons here. The planner includes recent memories in later tasks for this engagement.</p>
            <form className="row" onSubmit={addMemory} style={{ gap: 8, flexWrap: "wrap", marginBottom: 10 }}>
              <input value={memoryTitle} onChange={e => setMemoryTitle(e.target.value)} placeholder="Title (optional)" style={{ width: 240 }} />
              <input value={memoryText} onChange={e => setMemoryText(e.target.value)} placeholder="What should the next scan remember?" style={{ flex: 1, minWidth: 320 }} />
              <Button type="submit" disabled={memoryBusy || !memoryText.trim()}>{memoryBusy ? "Saving…" : "Remember"}</Button>
            </form>
            {memoryError ? <ErrorBox message={memoryError} /> : null}
            {memories.data?.items?.length ? (
              <div className="table-wrap"><table><thead><tr><th>Kind</th><th>Lesson</th><th>When</th></tr></thead><tbody>
                {memories.data.items.map(m => <tr key={m.id}><td><Pill tone={m.kind === "finding" ? "bad" : m.kind === "retest" ? "warn" : "muted"}>{m.kind}</Pill></td><td><strong>{m.title}</strong><div className="muted small">{m.content}</div></td><td className="muted small">{fmtTime(m.created_at)}</td></tr>)}
              </tbody></table></div>
            ) : <p className="muted small">No memories yet. Finding and retest events will populate this automatically, or add a note above.</p>}
          </Card>
        </>
      ) : null}
    </div>
  );
}
