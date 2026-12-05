"use client";

import React, { useEffect, useMemo, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi } from "@/lib/hooks";
import type { EngagementTool } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Loading, PageHeader, Pill } from "@/components/ui";

const CATEGORY_ORDER = ["recon", "web_probe", "fuzzing", "vuln_scan", "injection", "js_analysis", "tls", "misc"];

function riskTone(risk: string) {
  return risk === "safe" ? "ok" : risk === "destructive" ? "bad" : "warn";
}

export default function ToolsetPage() {
  const { selected } = useEngagement();
  const { role } = useAuth();
  const canWrite = role === "admin" || role === "offense";
  const data = useApi<{ items: EngagementTool[]; enabled: number }>(selected ? `/api/engagements/${selected.id}/tools` : null);
  const [enabled, setEnabled] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  useEffect(() => {
    if (data.data) setEnabled(new Set(data.data.items.filter(t => t.enabled).map(t => t.id)));
  }, [data.data]);
  const grouped = useMemo(() => {
    const map = new Map<string, EngagementTool[]>();
    for (const t of data.data?.items || []) {
      const arr = map.get(t.category) || []; arr.push(t); map.set(t.category, arr);
    }
    return [...map.entries()].sort((a, b) => CATEGORY_ORDER.indexOf(a[0]) - CATEGORY_ORDER.indexOf(b[0]));
  }, [data.data]);
  const toggle = (id: string) => {
    if (!canWrite) return;
    setSaved(false);
    setEnabled(prev => { const n = new Set(prev); n.has(id) ? n.delete(id) : n.add(id); return n; });
  };
  const save = async () => {
    if (!selected) return;
    setBusy(true); setError("");
    try {
      await api(`/api/engagements/${selected.id}/tools`, jsonInit("PUT", { enabled_ids: [...enabled] }));
      data.refresh(); setSaved(true);
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };
  if (!selected) return <EmptyState title="Select an engagement" hint="The toolset is per engagement; choose one in the top bar." action={<a className="btn btn-primary" href="/engagements">Engagements</a>} />;
  const tier1 = (data.data?.items || []).filter(t => t.tier === 1);
  const advanced = (data.data?.items || []).filter(t => t.tier > 1);
  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Toolset" description={<>Tools enabled for <strong>{selected.name}</strong>. Changes are snapshotted into <em>new</em> tasks; running tasks keep their toolset.</>}
        actions={canWrite ? <Button onClick={save} disabled={busy}>{busy ? "Saving…" : "Save toolset"}</Button> : <Pill tone="muted">read-only</Pill>} />
      {error ? <ErrorBox message={error} /> : null}
      {saved ? <div className="notice">Toolset saved. New tasks will use it; running tasks are unchanged.</div> : null}
      {!canWrite ? <div className="notice">DFIR can inspect the toolset; only offense/admin can change it.</div> : null}
      {data.loading ? <Loading /> : data.error ? <ErrorBox message={data.error} /> : null}
      <div className="row"><Pill tone="ok">{enabled.size} enabled</Pill><Pill tone="muted">{tier1.length} tier-1 defaults</Pill><Pill tone="warn">{advanced.length} advanced/situational</Pill></div>
      {grouped.filter(([cat]) => tier1.some(t => t.category === cat)).map(([cat]) => (
        <Card key={cat}>
          <h2>{cat.replaceAll("_", " ")}</h2>
          <div className="tool-grid">
            {tier1.filter(t => t.category === cat).map(t => <label key={t.id} className="tool-card">
              <input type="checkbox" checked={enabled.has(t.id)} disabled={!canWrite} onChange={() => toggle(t.id)} />
              <div><strong>{t.name}</strong><div className="muted small">{t.note || (t.binary_or_mcp === "mcp_server" ? "MCP/browser tool" : "local binary")}</div></div>
              <Pill tone={riskTone(t.risk_tier)}>{t.risk_tier}</Pill>
            </label>)}
          </div>
        </Card>
      ))}
      <details className="advanced-tools">
        <summary><strong>Advanced / situational tools</strong> <span className="muted small">({advanced.length}; tier-2 and disabled tier-3 placeholders)</span></summary>
        <div className="stack" style={{ marginTop: 12 }}>
          <div className="notice">Tier-3 rows are registered for later but intentionally disabled; they cannot be enabled in phase 6.</div>
          {grouped.filter(([cat]) => advanced.some(t => t.category === cat)).map(([cat]) => (
            <Card key={cat}>
              <h2>{cat.replaceAll("_", " ")}</h2>
              <div className="tool-grid">
                {advanced.filter(t => t.category === cat).map(t => <label key={t.id} className={"tool-card" + (t.tier === 3 ? " tool-disabled" : "")}>
                  <input type="checkbox" checked={enabled.has(t.id)} disabled={!canWrite || t.tier === 3} onChange={() => toggle(t.id)} />
                  <div><strong>{t.name}</strong><div className="muted small">{t.note || "situational tool"}</div></div>
                  <Pill tone={riskTone(t.risk_tier)}>{t.risk_tier}</Pill>
                  <Pill tone="muted">tier {t.tier}</Pill>
                </label>)}
              </div>
            </Card>
          ))}
        </div>
      </details>
    </div>
  );
}
