"use client";

import React, { useEffect, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import type { ListResponse, LLMProfile, TaskLLMConfig, TaskLLMProfile } from "@/lib/types";
import { Button, ErrorBox, Loading, Pill } from "./ui";

export default function TaskLLMEditor({ taskId, readOnly = false }: { taskId: string; readOnly?: boolean }) {
  const [config, setConfig] = useState<TaskLLMConfig | null>(null);
  const [profiles, setProfiles] = useState<LLMProfile[]>([]);
  const [planner, setPlanner] = useState("");
  const [worker, setWorker] = useState("");
  const [reporter, setReporter] = useState("");
  const [order, setOrder] = useState<string[]>([]);
  const [rotation, setRotation] = useState(false);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState("");

  useEffect(() => {
    let alive = true;
    Promise.all([
      api<TaskLLMConfig>(`/api/tasks/${taskId}/llm`),
      api<ListResponse<LLMProfile>>("/api/llm-profiles"),
    ]).then(([cfg, profs]) => {
      if (!alive) return;
      setConfig(cfg);
      setProfiles(profs.items || []);
      setPlanner(cfg.planner?.profile_id || "");
      setWorker(cfg.worker?.profile_id || "");
      setReporter(cfg.reporter?.profile_id || "");
      setOrder((cfg.worker_profiles || []).map(p => p.profile_id));
      setRotation(cfg.worker_rotation_enabled);
      setError("");
    }).catch(e => { if (alive) setError(errMessage(e)); })
      .finally(() => { if (alive) setLoading(false); });
    return () => { alive = false; };
  }, [taskId]);

  const profileMap = new Map(profiles.map(p => [p.id, p]));
  interface SelectedProfile { id: string; name: string; format: string; model: string }
  const selectedProfiles: SelectedProfile[] = order.map(id => {
    const fromConfig = config?.worker_profiles.find(p => p.profile_id === id);
    if (fromConfig) return { id: fromConfig.profile_id, name: fromConfig.name, format: fromConfig.format, model: fromConfig.model };
    const p = profileMap.get(id);
    return p ? { id: p.id, name: p.name, format: p.format, model: p.model } : null;
  }).filter((p): p is SelectedProfile => Boolean(p));

  const addWorker = (id: string) => {
    if (!id || order.includes(id)) return;
    setOrder([...order, id]);
  };
  const move = (idx: number, dir: number) => {
    const next = [...order];
    const j = idx + dir;
    if (j < 0 || j >= next.length) return;
    [next[idx], next[j]] = [next[j], next[idx]];
    setOrder(next);
  };

  const save = async () => {
    setSaving(true); setError(""); setSaved("");
    try {
      const cfg = await api<TaskLLMConfig>(`/api/tasks/${taskId}/llm`, jsonInit("PUT", {
        planner_llm_profile_id: planner || null,
        worker_llm_profile_id: worker || null,
        reporter_llm_profile_id: reporter || null,
        worker_profiles: order,
        worker_rotation_enabled: rotation,
      }));
      setConfig(cfg);
      setSaved("Saved. New dispatches use this config; in-flight calls are untouched.");
    } catch (e) { setError(errMessage(e)); }
    finally { setSaving(false); }
  };

  if (loading) return <Loading label="Loading LLM assignment…" />;
  if (profiles.length === 0) {
    return <div className="empty"><h3>No LLM profiles</h3><p className="muted">Create one first, then assign it to this task.</p><a className="btn btn-primary" href="/llm-profiles">Open LLM Profiles</a></div>;
  }

  const roleSelect = (value: string, set: (v: string) => void, label: string, hint: string) => (
    <label className="field">
      <span>{label}</span>
      <select value={value} disabled={readOnly} onChange={e => set(e.target.value)}>
        <option value="">Task default ({config?.planner?.name || "none"})</option>
        {profiles.map(p => <option key={p.id} value={p.id}>{p.name} — {p.format} / {p.model}</option>)}
      </select>
      <small className="muted">{hint}</small>
    </label>
  );

  return (
    <div className="stack">
      {readOnly ? <div className="notice">Read-only role: LLM assignment is visible but cannot be changed.</div> : null}
      <div className="form-grid">
        {roleSelect(planner, setPlanner, "Planner model", "Decomposes the goal. No network tools.")}
        {roleSelect(worker, setWorker, "Fixed worker model (overrides rotation)", "When set, every worker uses this profile; the ordered list is ignored.")}
        {roleSelect(reporter, setReporter, "Reporter / retester model", "Used by retest sessions and the reporter role.")}
        <div className="field">
          <span>Multi-LLM worker rotation</span>
          <label className="checkline"><input type="checkbox" checked={rotation} disabled={readOnly} onChange={e => setRotation(e.target.checked)} /> A,B,A,B across intents</label>
          <small className="muted">Off: ordered failover — primary first, next on session failure. Fixed worker model wins.</small>
        </div>
      </div>

      <div>
        <div className="row" style={{ marginBottom: 8 }}>
          <strong style={{ fontSize: 12, textTransform: "uppercase", letterSpacing: ".08em", color: "var(--muted)" }}>Worker profile order</strong>
          <div className="spacer" />
          <select value="" disabled={readOnly} onChange={e => { addWorker(e.target.value); e.currentTarget.value = ""; }}>
            <option value="">+ add profile</option>
            {profiles.filter(p => !order.includes(p.id)).map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </div>
        {selectedProfiles.length === 0 ? (
          <p className="muted small">No ordered list. Workers fall back to the fixed model or task default.</p>
        ) : (
          <div className="order-list">
            {selectedProfiles.map((p, idx) => (
              <div className="order-item" key={p.id}>
                <span className="order-pos">{idx + 1}</span>
                <div className="order-name"><strong>{p.name}</strong><div className="muted mono">{p.format} / {p.model}</div></div>
                <Button variant="ghost" className="btn-sm" onClick={() => move(idx, -1)} disabled={readOnly || idx === 0}>↑</Button>
                <Button variant="ghost" className="btn-sm" onClick={() => move(idx, 1)} disabled={readOnly || idx === selectedProfiles.length - 1}>↓</Button>
                <Button variant="ghost" className="btn-sm" onClick={() => setOrder(order.filter(id => id !== p.id))} disabled={readOnly}>remove</Button>
              </div>
            ))}
          </div>
        )}
      </div>

      <div className="row">
        {!readOnly ? <Button onClick={save} disabled={saving}>{saving ? "Saving…" : "Save LLM assignment"}</Button> : null}
        {config?.worker ? <Pill tone="warn">fixed worker wins</Pill> : null}
        {config?.worker_profiles?.length ? <span className="muted small">{config.worker_profiles.length} ordered worker profile(s)</span> : null}
      </div>
      {error ? <ErrorBox message={error} /> : null}
      {saved ? <div className="notice">{saved}</div> : null}
      <p className="help">PUT /api/tasks/{taskId}/llm is a full replacement. It never interrupts an in-flight opencode call; the next worker dispatch uses the new order.</p>
    </div>
  );
}
