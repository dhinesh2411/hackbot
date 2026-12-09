"use client";

import React, { useEffect, useMemo, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi } from "@/lib/hooks";
import type { AgentDefinition, ListResponse, LLMProfile, Skill, Task, TaskLLMConfig } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, Stat, fmtTime } from "@/components/ui";

export default function AgentsPage() {
  const { selected } = useEngagement();
  const { role } = useAuth();
  const canWrite = role === "admin" || role === "offense";
  const tasks = useApi<ListResponse<Task>>(selected ? `/api/tasks?engagement_id=${selected.id}&limit=200` : null);
  const profiles = useApi<ListResponse<LLMProfile>>("/api/llm-profiles");
  const [taskId, setTaskId] = useState("");
  const [cfg, setCfg] = useState<TaskLLMConfig | null>(null);
  const [fixed, setFixed] = useState("");
  const [rotation, setRotation] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState("");
  const resolved = useApi<{ roles: Record<string, { name?: string; model?: string; format?: string; profile_id?: string; error?: string }> }>(taskId ? `/api/tasks/${taskId}/agents/resolved` : null);
  const skills = useApi<ListResponse<Skill>>("/api/skills");
  const [skillRole, setSkillRole] = useState("worker");
  const taskSkills = useApi<{ role: string; items: Skill[]; attached_ids: string[] }>(taskId ? `/api/tasks/${taskId}/skills?role=${skillRole}` : null);
  const [attached, setAttached] = useState<Set<string>>(new Set());
  const [skillSaved, setSkillSaved] = useState("");
  const [skillAutoBusy, setSkillAutoBusy] = useState(false);
  const customAgents = useApi<ListResponse<AgentDefinition>>("/api/agent-definitions");
  const [agentDesc, setAgentDesc] = useState("");
  const [agentName, setAgentName] = useState("");
  const [agentRole, setAgentRole] = useState("worker");
  const [agentPrompt, setAgentPrompt] = useState("");
  const [agentTools, setAgentTools] = useState<string[]>([]);
  const [agentSkills, setAgentSkills] = useState<string[]>([]);
  const [agentNotice, setAgentNotice] = useState("");
  const [agentBusy, setAgentBusy] = useState(false);

  useEffect(() => {
    if (!taskId && tasks.data?.items?.length) setTaskId(tasks.data.items[0].id);
  }, [tasks.data, taskId]);

  useEffect(() => { setAttached(new Set(taskSkills.data?.attached_ids || [])); }, [taskSkills.data]);
  useEffect(() => {
    if (!taskId) { setCfg(null); return; }
    let alive = true;
    api<TaskLLMConfig>(`/api/tasks/${taskId}/llm`).then(c => {
      if (!alive) return;
      setCfg(c); setFixed(c.worker?.profile_id || ""); setRotation(c.worker_rotation_enabled);
    }).catch(e => { if (alive) setError(errMessage(e)); });
    return () => { alive = false; };
  }, [taskId]);

  const save = async () => {
    if (!taskId || !cfg) return;
    setBusy(true); setError(""); setSaved("");
    try {
      const next = await api<TaskLLMConfig>(`/api/tasks/${taskId}/llm`, jsonInit("PUT", {
        planner_llm_profile_id: cfg.planner?.profile_id || null,
        worker_llm_profile_id: fixed || null,
        reporter_llm_profile_id: cfg.reporter?.profile_id || null,
        worker_profiles: cfg.worker_profiles.map(p => p.profile_id),
        worker_rotation_enabled: rotation,
      }));
      setCfg(next); setSaved("Saved. Future worker dispatches use this assignment."); resolved.refresh();
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };

  const profileMap = useMemo(() => new Map((profiles.data?.items || []).map(p => [p.id, p])), [profiles.data]);
  const task = tasks.data?.items?.find(t => t.id === taskId);

  const saveSkills = async () => {
    if (!taskId) return;
    setSkillSaved(""); setError("");
    try { await api(`/api/tasks/${taskId}/skills`, jsonInit("PUT", { role: skillRole, skill_ids: [...attached] })); taskSkills.refresh(); setSkillSaved(`Attached ${attached.size} skill(s) to the ${skillRole} role.`); }
    catch (e) { setError(errMessage(e)); }
  };
  const autoSkills = async () => {
    if (!taskId) return;
    setSkillAutoBusy(true); setSkillSaved(""); setError("");
    try {
      const out = await api<{ skills: Array<{ name: string }>; total_chars: number }>(`/api/tasks/${taskId}/skills/auto`, jsonInit("POST", { role: skillRole }));
      taskSkills.refresh();
      setSkillSaved(`Auto-selected ${out.skills?.length || 0} skill(s) for ${skillRole} (${out.total_chars || 0} chars).`);
    } catch (e) { setError(errMessage(e)); }
    finally { setSkillAutoBusy(false); }
  };
  const draftAgent = async () => {
    if (!agentDesc.trim()) return;
    setAgentBusy(true); setError(""); setAgentNotice("");
    try {
      const out = await api<{ text: string; error?: string; draft?: { name?: string; base_role?: string; system_prompt?: string; tool_ids?: string[]; skill_ids?: string[] } }>("/api/helper", jsonInit("POST", { engagement_id: selected?.id, task_id: taskId || undefined, message: agentDesc, kind: "agent" }));
      const d = out.draft;
      if (d) { setAgentName(d.name || "custom-agent"); setAgentRole(d.base_role || "worker"); setAgentPrompt(d.system_prompt || ""); setAgentTools(d.tool_ids || []); setAgentSkills(d.skill_ids || []); }
      setAgentNotice(out.error || out.text || "AI draft filled the form. Review and save; nothing is active until you save.");
    } catch (e) { setError(errMessage(e)); }
    finally { setAgentBusy(false); }
  };
  const saveAgent = async () => {
    setAgentBusy(true); setError("");
    try {
      await api("/api/agent-definitions", jsonInit("POST", { name: agentName, base_role: agentRole, system_prompt: agentPrompt, tool_ids: agentTools, skill_ids: agentSkills }));
      customAgents.refresh(); setAgentNotice("Custom agent saved. It is a saved definition; no running task was changed.");
    } catch (e) { setError(errMessage(e)); }
    finally { setAgentBusy(false); }
  };
  const removeAgent = async (a: AgentDefinition) => {
    if (!confirm(`Delete custom agent ${a.name}?`)) return;
    try { await api(`/api/agent-definitions/${a.id}`, { method: "DELETE" }); customAgents.refresh(); }
    catch (e) { setError(errMessage(e)); }
  };
  if (!selected) return <EmptyState title="Select an engagement" hint="Agents resolve per task within the engagement." />;

  const roleCard = (role: string, entry: TaskLLMConfig["planner"], detail: string) => (
    <Card>
      <div className="row"><h2 style={{ margin: 0 }}>{role}</h2><Pill tone="info">{entry ? entry.format : "unassigned"}</Pill></div>
      <div className="stat-value" style={{ marginTop: 8 }}>{entry?.name || "task default"}</div>
      <div className="muted mono">{entry ? `${entry.format} / ${entry.model}` : "no resolved profile"}</div>
      <p className="muted small" style={{ marginTop: 10 }}>{detail}</p>
    </Card>
  );

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Agents" description={<>Fixed roles resolve from the selected task's LLM assignment (<strong>{selected.name}</strong>). The worker override wins over rotation.</>} />
      <Card>
        <div className="row">
          <Field label="Task"><select value={taskId} onChange={e => setTaskId(e.target.value)}><option value="">select a task…</option>{(tasks.data?.items || []).map(t => <option key={t.id} value={t.id}>{t.goal.slice(0, 90)}</option>)}</select></Field>
          <Field label="Fixed worker override (beats rotation)">
            <select value={fixed} disabled={!canWrite} onChange={e => setFixed(e.target.value)}>
              <option value="">none — use ordered list / task default</option>
              {(profiles.data?.items || []).map(p => <option key={p.id} value={p.id}>{p.name} — {p.model}</option>)}
            </select>
          </Field>
          <div className="field"><span>Rotation</span><label className="checkline"><input type="checkbox" checked={rotation} disabled={!canWrite} onChange={e => setRotation(e.target.checked)} /> A,B,A,B across intents</label></div>
          {canWrite ? <Button onClick={save} disabled={!taskId || busy}>{busy ? "Saving…" : "Save assignment"}</Button> : <Pill tone="muted">read-only role</Pill>}
        </div>
        {error ? <ErrorBox message={error} /> : null}
        {saved ? <div className="notice">{saved}</div> : null}
        {task ? <p className="help">Task {task.id.slice(0, 8)} · {task.status} · created {fmtTime(task.created_at)}</p> : null}
      </Card>
      {!taskId ? <EmptyState title="Pick a task" hint="Roles are resolved per task." /> : cfg ? (
        <>
          <div className="grid grid-3">
            {roleCard("planner", cfg.planner, "Decomposes the goal into intents. Only hackbot_submit_intents is enabled.")}
            {roleCard("worker", cfg.worker || cfg.worker_profiles[0] || cfg.planner, cfg.worker ? "Fixed worker override is set; rotation is ignored for this task." : cfg.worker_profiles.length ? "Ordered worker list; rotation/failover applies." : "Falls back to the task default profile.")}
            {roleCard("reporter", cfg.reporter || cfg.planner, "Used by retest sessions. No planner/worker tools by default.")}
          </div>
          <Card>
            <h2>Worker order</h2>
            {cfg.worker_profiles.length === 0 ? <p className="muted">No ordered list. Workers use the fixed override or the task default.</p> : (
              <div className="order-list">
                {cfg.worker_profiles.map((p, i) => (
                  <div key={p.profile_id} className="order-item">
                    <span className="order-pos">{i + 1}</span>
                    <div className="order-name"><strong>{p.name}</strong><div className="muted mono small">{p.format} / {p.model}</div></div>
                    {cfg.worker?.profile_id === p.profile_id ? <Pill tone="warn">fixed</Pill> : null}
                  </div>
                ))}
              </div>
            )}
            <p className="help">Edit the ordered list on Tasks → Detail → LLM config. This page sets the fixed override and rotation toggle.</p>
          </Card>
          <div className="grid grid-3">
            <Stat label="opencode agent" value="planner" sub="mode all" />
            <Stat label="opencode agent" value="worker" sub="mode all" />
            <Stat label="opencode agent" value="reporter" sub="mode all" />
          </div>
          <Card>
            <div className="row"><h2 style={{ margin: 0 }}>Resolved at session start</h2><div className="spacer" /><Button variant="ghost" className="btn-sm" onClick={resolved.refresh}>Refresh</Button></div>
            <p className="muted small">Same resolver the task runner uses for planner/worker/reporter (explicit role → task default → worker list/fallback).</p>
            <div className="grid grid-3">
              {["planner", "worker", "reporter"].map(r => <div key={r} className="stat"><div className="stat-label">{r}</div><div className="stat-value" style={{ fontSize: 16 }}>{resolved.data?.roles?.[r]?.name || "…"}</div><div className="stat-sub muted mono">{resolved.data?.roles?.[r]?.model || resolved.data?.roles?.[r]?.error || ""}</div></div>)}
            </div>
          </Card>
          <div className="grid grid-2">
            <Card>
              <h2>Skills attached to task role</h2>
              <div className="row"><select value={skillRole} onChange={e => setSkillRole(e.target.value)}><option value="planner">planner</option><option value="worker">worker</option><option value="reporter">reporter</option></select><span className="muted small">{attached.size} selected</span><div className="spacer" />{canWrite ? <><Button variant="ghost" onClick={autoSkills} disabled={skillAutoBusy}>{skillAutoBusy ? "Selecting…" : "Auto-select"}</Button><Button onClick={saveSkills}>Save skills</Button></> : <Pill tone="muted">read-only</Pill>}</div>
              <p className="muted small">Selected skills are appended to that role's system prompt and written into the opencode skill workspace; the task debug view shows the exact prompt.</p>
              <div className="stack" style={{ maxHeight: 280, overflow: "auto", marginTop: 8 }}>
                {(taskSkills.data?.items || []).length === 0 ? <p className="muted small">No skills registered. Create/import one on Skills.</p> : (taskSkills.data?.items || []).map(s => <label key={s.id} className="checkline"><input type="checkbox" disabled={!canWrite} checked={attached.has(s.id)} onChange={() => setAttached(prev => { const n = new Set(prev); n.has(s.id) ? n.delete(s.id) : n.add(s.id); return n; })} /><strong>{s.name}</strong><span className="muted small">{s.source}</span></label>)}
              </div>
              {skillSaved ? <div className="notice">{skillSaved}</div> : null}
            </Card>
            <Card>
              <h2>Create agent with AI</h2>
              <p className="muted small">Describe a role/goal. The helper drafts a name, base role, prompt, tool subset and skill list; review/edit and save separately. Nothing is active until you save.</p>
              <div className="row"><input value={agentDesc} onChange={e => setAgentDesc(e.target.value)} placeholder="worker focused on JS source maps and secret extraction" style={{ flex: 1 }} /><Button variant="ghost" onClick={draftAgent} disabled={agentBusy || !agentDesc.trim()}>AI draft agent</Button></div>
              {agentNotice ? <div className="notice">{agentNotice}</div> : null}
              <div className="form-grid" style={{ marginTop: 10 }}>
                <Field label="Name"><input value={agentName} onChange={e => setAgentName(e.target.value)} /></Field>
                <Field label="Base role"><select value={agentRole} onChange={e => setAgentRole(e.target.value)}><option value="planner">planner</option><option value="worker">worker</option><option value="reporter">reporter</option></select></Field>
              </div>
              <Field label="System prompt"><textarea rows={6} value={agentPrompt} onChange={e => setAgentPrompt(e.target.value)} /></Field>
              <Field label="Tools draft (IDs)"><input value={agentTools.join(", ")} onChange={e => setAgentTools(e.target.value.split(/[,\s]+/).filter(Boolean))} /></Field>
              <div className="field"><span>Skills</span><div className="row">{(skills.data?.items || []).map(s => <label key={s.id} className="checkline"><input type="checkbox" checked={agentSkills.includes(s.id)} onChange={() => setAgentSkills(prev => prev.includes(s.id) ? prev.filter(x => x !== s.id) : [...prev, s.id])} /> {s.name}</label>)}</div></div>
              <div className="row" style={{ marginTop: 8 }}><Button onClick={saveAgent} disabled={agentBusy || !agentName.trim()}>Save custom agent</Button><span className="muted small">Draft-then-confirm; no auto-save.</span></div>
            </Card>
          </div>
          <Card>
            <h2>Custom agents</h2>
            {customAgents.loading ? <Loading /> : null}
            {!customAgents.loading && (customAgents.data?.items || []).length === 0 ? <p className="muted small">No saved custom agents.</p> : <div className="table-wrap"><table><thead><tr><th>Name</th><th>Base role</th><th>Tools</th><th>Skills</th><th>Updated</th><th></th></tr></thead><tbody>{(customAgents.data?.items || []).map(a => <tr key={a.id}><td><strong>{a.name}</strong></td><td>{a.base_role}</td><td>{a.tool_ids.length}</td><td>{a.skill_ids.length}</td><td className="muted small">{fmtTime(a.updated_at)}</td><td>{canWrite ? <Button variant="ghost" className="btn-sm" onClick={() => removeAgent(a)}>delete</Button> : null}</td></tr>)}</tbody></table></div>}
          </Card>
        </>
      ) : <Loading />}
    </div>
  );
}
