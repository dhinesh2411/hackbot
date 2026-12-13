"use client";

import React, { useEffect, useMemo, useState } from "react";
import { api, errMessage, getToken } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi, useQueryParam } from "@/lib/hooks";
import type { ArsenalFacet, ArsenalItem, ArsenalResponse, ListResponse, RedTeamTemplate } from "@/lib/types";
import {
  Button, Card, EmptyState, ErrorBox, Loading, PageHeader, Pill, truncate,
} from "@/components/ui";

const PHASES = ["recon", "initial_access", "execution", "persistence", "privilege_escalation", "lateral_movement", "objective"];
const PHASE_LABEL: Record<string, string> = {
  recon: "Recon", initial_access: "Initial access", execution: "Execution", persistence: "Persistence",
  privilege_escalation: "Privilege escalation", lateral_movement: "Lateral movement", objective: "Objective",
};
const KIND_LABEL: Record<string, string> = { tool: "Tool", framework: "Framework", resource: "Reference" };
const ADAPTER_TONE: Record<string, string> = { native: "ok", external: "warn", reference: "muted" };

function adapterLabel(v: string) {
  if (v === "native") return "native adapter";
  if (v === "external") return "external adapter";
  return "reference";
}

export default function ArsenalPage() {
  const { selected } = useEngagement();
  const { role } = useAuth();
  const canWrite = role === "admin" || role === "offense";
  const qActivity = useQueryParam("activity");
  const [rawQuery, setRawQuery] = useState("");
  const [query, setQuery] = useState("");
  const [category, setCategory] = useState("");
  const [phase, setPhase] = useState("");
  const [kind, setKind] = useState("");
  const [adapter, setAdapter] = useState("");
  const [nativeOnly, setNativeOnly] = useState(false);
  const [limit, setLimit] = useState(120);
  const [active, setActive] = useState<ArsenalItem | null>(null);
  const [playbook, setPlaybook] = useState("");
  const [loadingPlaybook, setLoadingPlaybook] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");

  useEffect(() => {
    const t = window.setTimeout(() => setQuery(rawQuery.trim()), 250);
    return () => window.clearTimeout(t);
  }, [rawQuery]);

  const params = new URLSearchParams();
  if (query) params.set("q", query);
  if (category) params.set("category", category);
  if (phase) params.set("phase", phase);
  if (kind) params.set("kind", kind);
  if (adapter) params.set("adapter", adapter);
  if (nativeOnly) params.set("native", "1");
  params.set("limit", String(limit));
  const data = useApi<ArsenalResponse>(`/api/red-team/arsenal?${params.toString()}`);
  const templates = useApi<ListResponse<RedTeamTemplate>>("/api/red-team/templates");

  const facets = data.data?.facets;
  const items = data.data?.items || [];

  const playbookUrl = (item: ArsenalItem) => {
    const p = new URLSearchParams();
    if (selected) p.set("engagement_id", selected.id);
    if (qActivity) p.set("activity_id", qActivity);
    return `/api/red-team/arsenal/${item.slug}/playbook.md?${p.toString()}`;
  };

  const openPlaybook = async (item: ArsenalItem) => {
    setActive(item); setPlaybook(""); setLoadingPlaybook(true); setError("");
    try {
      const res = await fetch(playbookUrl(item), { headers: { authorization: "Bearer " + getToken() } });
      if (!res.ok) throw new Error("playbook HTTP " + res.status);
      setPlaybook(await res.text());
    } catch (e) { setError(errMessage(e)); }
    finally { setLoadingPlaybook(false); }
  };

  const enable = async (item: ArsenalItem) => {
    if (!selected) { setError("Select an engagement before enabling a tool."); return; }
    setBusy(item.slug); setError(""); setNotice("");
    try {
      const out = await api<{ enabled: number; message: string }>(
        `/api/engagements/${selected.id}/arsenal/${item.slug}/enable`, { method: "POST" },
      );
      setNotice(`${item.name}: ${out.message} (${out.enabled} enabled).`);
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(""); }
  };

  const reset = () => {
    setRawQuery(""); setQuery(""); setCategory(""); setPhase(""); setKind(""); setAdapter(""); setNativeOnly(false);
  };

  const allCategories = useMemo(() => facets?.categories || [], [facets]);

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader
        title="Red Team Arsenal"
        description={<>
          Full catalog generated from <a href="https://github.com/JoasASantos/Awesome-Red-Team-Operations" target="_blank" rel="noreferrer">Awesome Red Team Operations</a> plus featured projects.
          Search by tool, technique, category or phase; generate an authorized playbook; enable native adapters per engagement.
        </>}
        actions={<a className="btn btn-ghost" href="/red-team">Back to Red Team</a>}
      />

      <div className="arsenal-stats">
        <div><span>CATALOG</span><strong>{facets?.total ?? "…"}</strong></div>
        <div><span>NATIVE</span><strong>{facets?.native ?? "…"}</strong></div>
        <div><span>RESULTS</span><strong>{data.data?.total ?? "…"}</strong></div>
        <div><span>PHASES</span><strong>{facets?.phases?.length ?? "…"}</strong></div>
        <div><span>TEMPLATES</span><strong>{templates.data?.items?.length ?? "…"}</strong></div>
      </div>

      {notice ? <div className="notice">{notice}</div> : null}
      {error ? <ErrorBox message={error} /> : null}

      <div className="arsenal-layout">
        <aside className="arsenal-filters">
          <div className="arsenal-filter-block">
            <label className="arsenal-label" htmlFor="arsenal-search">SEARCH</label>
            <input id="arsenal-search" value={rawQuery} onChange={e => setRawQuery(e.target.value)} placeholder="nmap, Kerberos, prompt injection, T1190…" />
          </div>
          <div className="arsenal-filter-block">
            <span className="arsenal-label">PHASE</span>
            <div className="arsenal-chips">
              <button type="button" className={"arsenal-chip" + (phase === "" ? " active" : "")} onClick={() => setPhase("")}>All</button>
              {PHASES.map(p => <button key={p} type="button" className={"arsenal-chip" + (phase === p ? " active" : "")} onClick={() => setPhase(phase === p ? "" : p)}>{PHASE_LABEL[p]}</button>)}
            </div>
          </div>
          <div className="arsenal-filter-block">
            <span className="arsenal-label">CATEGORY</span>
            <div className="arsenal-cat-list">
              <button type="button" className={"arsenal-cat" + (category === "" ? " active" : "")} onClick={() => setCategory("")}>
                <span>All categories</span><em>{facets?.total ?? ""}</em>
              </button>
              {allCategories.map((c: ArsenalFacet) => (
                <button key={c.value} type="button" className={"arsenal-cat" + (category === c.value ? " active" : "")} onClick={() => setCategory(category === c.value ? "" : c.value)}>
                  <span>{c.label || c.value}</span><em>{c.count}</em>
                </button>
              ))}
            </div>
          </div>
          <div className="arsenal-filter-block">
            <span className="arsenal-label">TYPE</span>
            <select value={kind} onChange={e => setKind(e.target.value)}>
              <option value="">any type</option>
              {(["tool", "framework", "resource"] as const).map(k => <option key={k} value={k}>{KIND_LABEL[k]}</option>)}
            </select>
            <select value={adapter} onChange={e => setAdapter(e.target.value)}>
              <option value="">any adapter</option>
              <option value="native">native</option>
              <option value="external">external</option>
              <option value="reference">reference</option>
            </select>
            <label className="checkline"><input type="checkbox" checked={nativeOnly} onChange={e => setNativeOnly(e.target.checked)} /> native only</label>
          </div>
          <Button variant="ghost" onClick={reset}>Reset filters</Button>
        </aside>

        <div className="stack" style={{ gap: 12 }}>
          {templates.data?.items?.length ? (
            <Card>
              <div className="row"><h2 style={{ margin: 0 }}>Operation templates</h2><div className="spacer" /><span className="muted small">Use on Red Team → draft plan</span></div>
              <div className="arsenal-templates">
                {templates.data.items.map(t => (
                  <a key={t.id} className="arsenal-template" href={`/red-team?template=${encodeURIComponent(t.id)}`}>
                    <strong>{t.name}</strong>
                    <span>{truncate(t.description, 130)}</span>
                    <em>{t.phases.length} phases</em>
                  </a>
                ))}
              </div>
            </Card>
          ) : null}

          <Card>
            <div className="row">
              <h2 style={{ margin: 0 }}>Catalog</h2>
              <div className="spacer" />
              <span className="muted small">{data.data?.source || data.data?.facets ? "bundled snapshot" : ""}</span>
            </div>
            {data.loading ? <Loading /> : null}
            {data.error ? <ErrorBox message={data.error} /> : null}
            {!data.loading && items.length === 0 ? <EmptyState title="No matches" hint="Try a broader query or reset the filters." /> : null}
            <div className="arsenal-grid">
              {items.map(it => (
                <article key={it.slug} className="arsenal-card">
                  <div className="arsenal-card-head">
                    <strong>{it.name}</strong>
                    <Pill tone={ADAPTER_TONE[it.adapter] || "muted"}>{adapterLabel(it.adapter)}</Pill>
                  </div>
                  <div className="arsenal-card-meta">
                    <span>{it.category_label}</span>
                    <span>·</span>
                    <span>{PHASE_LABEL[it.phase] || it.phase}</span>
                    <span>·</span>
                    <span>{KIND_LABEL[it.kind] || it.kind}</span>
                  </div>
                  {it.description ? <p className="small">{truncate(it.description, 190)}</p> : null}
                  <div className="arsenal-tags">
                    {(it.techniques || []).slice(0, 4).map(t => <Pill key={t} tone="info">{t}</Pill>)}
                    {(it.tags || []).slice(0, 2).map(t => <Pill key={t} tone="muted">{truncate(t, 34)}</Pill>)}
                    <Pill tone={it.risk_tier === "destructive" ? "bad" : it.risk_tier === "safe" ? "ok" : "warn"}>{it.risk_tier}</Pill>
                  </div>
                  <div className="row arsenal-card-actions">
                    <Button variant="ghost" className="btn-sm" onClick={() => openPlaybook(it)}>Playbook</Button>
                    {it.adapter === "native" && canWrite && it.registry_tier > 0 && it.registry_tier <= 2 ? <Button className="btn-sm" disabled={busy === it.slug} onClick={() => enable(it)}>{busy === it.slug ? "Enabling…" : "Enable tool"}</Button> : null}
                    {it.adapter === "native" && it.registry_tier === 3 ? <Pill tone="muted">tier 3 — adapter required</Pill> : null}
                    <a className="btn btn-ghost btn-sm" href={it.url} target="_blank" rel="noreferrer">Source</a>
                    {it.tool_slug ? <span className="mono muted small" style={{ marginLeft: "auto" }}>{it.tool_slug}</span> : null}
                  </div>
                </article>
              ))}
            </div>
            {(data.data?.total || 0) > items.length ? (
              <div className="row" style={{ marginTop: 12 }}>
                <Button variant="ghost" onClick={() => setLimit(l => Math.min(500, l + 120))}>Show more</Button>
                <span className="muted small">showing {items.length} of {data.data?.total}</span>
              </div>
            ) : null}
          </Card>
        </div>
      </div>

      {active ? (
        <div className="arsenal-modal" role="dialog" aria-modal="true" aria-label={"Playbook for " + active.name}>
          <div className="arsenal-modal-box">
            <div className="row">
              <div>
                <div className="ops-label">AUTHORIZED PLAYBOOK</div>
                <h2 style={{ margin: 0 }}>{active.name}</h2>
                <div className="muted small">{active.category_label} · {PHASE_LABEL[active.phase] || active.phase} · {adapterLabel(active.adapter)}</div>
              </div>
              <div className="spacer" />
              <Button variant="ghost" onClick={() => { setActive(null); setPlaybook(""); }}>Close</Button>
            </div>
            {loadingPlaybook ? <Loading label="Generating playbook…" /> : null}
            {playbook ? <pre className="arsenal-playbook">{playbook}</pre> : null}
            <div className="row" style={{ marginTop: 10 }}>
              <a className="btn btn-primary" href={playbookUrl(active)} target="_blank" rel="noreferrer">Open Markdown</a>
              {selected ? <span className="muted small">Context: {selected.name}</span> : <span className="muted small">Select an engagement for target-aware context.</span>}
            </div>
          </div>
        </div>
      ) : null}
    </div>
  );
}
