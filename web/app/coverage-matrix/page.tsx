"use client";
import React, { useState } from "react";
import { useEngagement } from "@/lib/engagement";
import { useApi, useInterval } from "@/lib/hooks";
import { api, errMessage, jsonInit } from "@/lib/api";
import { Button } from "@/components/ui";
import type { Endpoint, EndpointTest, Principal } from "@/lib/types";
import { Card, EmptyState, ErrorBox, Loading, PageHeader, Pill } from "@/components/ui";

const TONE: Record<string, "muted" | "ok" | "bad" | "warn"> = {
  untested: "muted", tested_clean: "ok", tested_vulnerable: "bad", inconclusive: "warn",
};

export default function CoverageMatrixPage() {
  const { selected } = useEngagement();
  const [source, setSource] = useState("httpx");
  const [text, setText] = useState("");
  const [importMsg, setImportMsg] = useState("");
  const [busy, setBusy] = useState(false);
  const [principal, setPrincipal] = useState("all");
  const [triageMsg, setTriageMsg] = useState("");

  const d = useApi<{ endpoints: Endpoint[]; tests: EndpointTest[]; principals: Principal[]; classes: string[]; coverage_profile?: string }>(
    selected ? `/api/engagements/${selected.id}/coverage-matrix` : null,
  );
  useInterval(() => d.refresh(), 5000, Boolean(selected));

  const triage = async () => {
    if (!selected) return;
    setBusy(true); setTriageMsg("");
    try {
      const out = await api<{ inserted: number; candidates: number; message: string }>(`/api/engagements/${selected.id}/coverage/triage`, { method: "POST" });
      setTriageMsg(`Triage: ${out.inserted} non-applicable cells marked inconclusive (${out.candidates} candidates). ${out.message}`);
      d.refresh();
    } catch (e) { setTriageMsg(errMessage(e)); }
    finally { setBusy(false); }
  };

  const doImport = async () => {
    if (!selected) return;
    setBusy(true); setImportMsg("");
    try {
      const records = text.split("\n").map(l => l.trim()).filter(Boolean).map(l => JSON.parse(l));
      const r = await api<{ accepted: number; failed: string[] }>(`/api/engagements/${selected.id}/endpoints/import`, jsonInit("POST", { source, records }));
      setImportMsg(`accepted ${r.accepted}, failed ${(r.failed || []).length}`);
      d.refresh();
    } catch (e) { setImportMsg(errMessage(e)); }
    finally { setBusy(false); }
  };

  if (!selected) return <EmptyState title="Select an engagement" hint="Coverage is engagement-scoped." />;
  if (d.loading) return <Loading />;
  if (d.error) return <ErrorBox message={d.error} />;

  const classes = d.data?.classes || [];
  const eps = d.data?.endpoints || [];
  const tests = d.data?.tests || [];
  const prs = d.data?.principals || [];
  const identities = [...prs.map(p => ({ id: p.id as string, name: p.name })), { id: "", name: "unauthenticated" }];
  const selectedIdentities = principal === "all" ? identities : identities.filter(p => p.id === principal);
  const total = eps.length * classes.length * selectedIdentities.length;
  const testedSet = new Set(
    tests
      .filter(t => t.result && t.result !== "untested")
      .filter(t => principal === "all" || (t.principal_id || "") === principal)
      .map(t => `${t.endpoint_id}|${t.vulnerability_class}|${t.principal_id || ""}`),
  );
  const done = testedSet.size;

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Coverage Matrix" description={<>Endpoint × vulnerability class × principal. Profile: <strong>{d.data?.coverage_profile || selected.coverage_profile || "standard"}</strong> ({classes.length} classes). Change it on Engagements. Updates automatically from evidence/findings and explicit clean-test coverage.</>} />

      <div className="grid grid-4">
        <Card><div className="muted small">endpoints</div><strong>{eps.length}</strong></Card>
        <Card><div className="muted small">principals</div><strong>{identities.length}</strong></Card>
        <Card><div className="muted small">classes</div><strong>{classes.length}</strong></Card>
        <Card><div className="muted small">untested combinations</div><strong>{Math.max(0, total - done)} / {total}</strong></Card>
      </div>

      <Card>
        <div className="row" style={{ gap: 8 }}>
          <label className="field" style={{ margin: 0 }}><span>Principal</span>
            <select value={principal} onChange={e => setPrincipal(e.target.value)}>
              <option value="all">all identities</option>
              {identities.map(p => <option key={p.id || "unauth"} value={p.id}>{p.name}</option>)}
            </select>
          </label>
          <div className="spacer" />
          <Button variant="ghost" onClick={triage} disabled={busy}>Triage non-applicable</Button>
          <Button variant="ghost" onClick={() => d.refresh()}>Refresh</Button>
        </div>
        {triageMsg ? <div className="notice">{triageMsg}</div> : null}
        <p className="help">Triage marks classes that cannot apply to a GET/HEAD endpoint (state-changing or parameter-dependent) as <strong>inconclusive</strong>; it never claims clean and never overwrites a real test. Findings mark their endpoint/class/principal as vulnerable automatically. For a clean class test, call the HTTP tool with <span className="mono">vulnerability_class</span> and <span className="mono">coverage_result="tested_clean"</span>; the next refresh (5s) shows it here.</p>
      </Card>

      <Card>
        <div className="row">
          <select value={source} onChange={e => setSource(e.target.value)}>
            <option value="httpx">httpx</option><option value="katana">katana</option><option value="nuclei">nuclei</option>
            <option value="openapi">openapi</option><option value="graphql">graphql</option><option value="js">js</option>
          </select>
          <textarea rows={3} value={text} onChange={e => setText(e.target.value)} placeholder="Paste JSONL records…" style={{ flex: 1 }} />
          <Button onClick={doImport} disabled={busy || !text.trim()}>{busy ? "Importing…" : "Import"}</Button>
        </div>
        {importMsg ? <div className="notice">{importMsg}</div> : null}
      </Card>

      <Card>
        {eps.length === 0 ? <EmptyState title="No endpoints" hint="Import httpx/katana/nuclei JSON or run an HTTP test; evidence creates endpoints automatically." /> : (
          <div className="table-wrap">
            <table>
              <thead><tr><th>Endpoint</th>{classes.map(c => <th key={c}>{c}</th>)}</tr></thead>
              <tbody>
                {eps.map(ep => (
                  <tr key={ep.id}>
                    <td className="mono small">{ep.method} {ep.host}{ep.path}</td>
                    {classes.map(c => {
                      const ts = tests.filter(t => t.endpoint_id === ep.id && t.vulnerability_class === c && (principal === "all" || (t.principal_id || "") === principal));
                      const worst = ts.some(t => t.result === "tested_vulnerable") ? "tested_vulnerable"
                        : ts.some(t => t.result === "inconclusive") ? "inconclusive"
                        : ts.some(t => t.result === "tested_clean") ? "tested_clean" : "untested";
                      return <td key={c}><Pill tone={TONE[worst]}>{worst.replace("tested_", "")}</Pill>{ts.length ? <span className="muted small"> ×{ts.length}</span> : null}</td>;
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}
