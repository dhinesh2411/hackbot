"use client";

import React, { useEffect, useMemo, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi, useSSE } from "@/lib/hooks";
import type { ApprovalQueueItem, ApprovalRule, ListResponse } from "@/lib/types";
import { JsonBlock } from "@/components/JsonBlock";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, StatusPill, Tabs, fmtTime, truncate } from "@/components/ui";

const STATUSES = ["pending", "approved", "denied", "expired"];
const DECIDERS = ["human", "rule", "system"];

interface RuleForm {
  id: string; name: string; priority: number; match_type: string; pattern: string;
  tool_pattern: string; auto_decision: string; enabled: boolean; global: boolean;
}
const EMPTY_RULE: RuleForm = { id: "", name: "", priority: 100, match_type: "string", pattern: "", tool_pattern: "*", auto_decision: "require_approval", enabled: true, global: false };

function rulePatternForApi(form: RuleForm): unknown {
  if (form.match_type !== "argv_prefix") return form.pattern;
  const t = form.pattern.trim();
  if (t.startsWith("[")) { try { return JSON.parse(t); } catch {} }
  return form.pattern;
}

export default function ApprovalsPage() {
  const { selected } = useEngagement();
  const { role } = useAuth();
  const canDecide = role === "admin" || role === "offense";
  const isAdmin = role === "admin";
  const [tab, setTab] = useState("pending");
  const [tick, setTick] = useState(0);
  const [error, setError] = useState("");
  const [decisionFilter, setDecisionFilter] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [rule, setRule] = useState<RuleForm>(EMPTY_RULE);
  const [ruleBusy, setRuleBusy] = useState(false);
  const [sampleTool, setSampleTool] = useState("bash");
  const [sampleInput, setSampleInput] = useState('{"command":"curl -s https://app.example.com"}');
  const [testResult, setTestResult] = useState<Record<string, unknown> | null>(null);
  const [aiRuleDesc, setAiRuleDesc] = useState("");
  const [aiRuleBusy, setAiRuleBusy] = useState(false);
  const [aiRuleNotice, setAiRuleNotice] = useState("");

  const pending = useApi<ListResponse<ApprovalQueueItem>>(selected ? `/api/approvals?status=pending&engagement_id=${selected.id}&limit=200&_=${tick}` : null);
  const history = useApi<ListResponse<ApprovalQueueItem>>(selected ? `/api/approvals?status=all&engagement_id=${selected.id}&limit=500&_=${tick}` : null);
  const rules = useApi<ListResponse<ApprovalRule>>(selected && isAdmin ? `/api/approval-rules?engagement_id=${selected.id}&_=${tick}` : null);

  useSSE(selected ? `/api/approvals/stream?engagement_id=${selected.id}` : null,
    ["approval.pending", "approval.decided", "approval.auto_approved", "approval.expired", "scope_violation"],
    () => setTick(t => t + 1), Boolean(selected));

  const decide = async (id: string, decision: "approve" | "deny") => {
    setError("");
    try { await api(`/api/approvals/${id}/decide`, jsonInit("POST", { decision, reason: "console" })); setTick(t => t + 1); }
    catch (e) { setError(errMessage(e)); }
  };

  const filteredHistory = useMemo(() => {
    let list = history.data?.items || [];
    if (decisionFilter) list = list.filter(a => a.decided_by === decisionFilter);
    if (statusFilter) list = list.filter(a => a.decision === statusFilter);
    return list;
  }, [history.data, decisionFilter, statusFilter]);

  const beginEdit = (r: ApprovalRule) => {
    const pattern = Array.isArray(r.pattern_jsonb) ? JSON.stringify(r.pattern_jsonb) : r.pattern;
    setRule({
      id: r.id, name: r.name, priority: r.priority, match_type: r.match_type,
      pattern, tool_pattern: r.tool_pattern,
      auto_decision: r.auto_decision || (r.effect === "deny" ? "deny" : r.effect === "auto_approve" ? "approve" : "require_approval"),
      enabled: r.enabled, global: !r.engagement_id,
    });
    setTestResult(null);
  };

  const saveRule = async () => {
    if (!selected) return;
    setRuleBusy(true); setError("");
    try {
      const base: Record<string, unknown> = {
        name: rule.name, priority: rule.priority, match_type: rule.match_type,
        pattern: rulePatternForApi(rule), tool_pattern: rule.tool_pattern, enabled: rule.enabled,
        engagement_id: rule.global ? null : selected.id, global: rule.global,
      };
      if (rule.auto_decision === "require_approval") base.effect = "require_approval";
      else base.auto_decision = rule.auto_decision;
      if (rule.id) await api(`/api/approval-rules/${rule.id}`, jsonInit("PATCH", base));
      else await api("/api/approval-rules", jsonInit("POST", base));
      setRule(EMPTY_RULE);
      setTick(t => t + 1);
    } catch (e) { setError(errMessage(e)); }
    finally { setRuleBusy(false); }
  };

  const removeRule = async (id: string) => {
    if (!confirm("Delete this approval rule?")) return;
    try { await api(`/api/approval-rules/${id}`, { method: "DELETE" }); setTick(t => t + 1); }
    catch (e) { setError(errMessage(e)); }
  };

  const testRule = async () => {
    if (!selected) return;
    setError(""); setTestResult(null);
    try {
      let input: unknown = {};
      try { input = JSON.parse(sampleInput || "{}"); } catch { throw new Error("sample input is not valid JSON"); }
      const candidate: Record<string, unknown> = {
        name: rule.name || "candidate", priority: rule.priority, match_type: rule.match_type,
        pattern: rulePatternForApi(rule), tool_pattern: rule.tool_pattern, enabled: true,
      };
      if (rule.auto_decision === "require_approval") candidate.effect = "require_approval";
      else candidate.auto_decision = rule.auto_decision;
      const out = await api<Record<string, unknown>>("/api/approval-rules/test", jsonInit("POST", {
        engagement_id: selected.id, tool_name: sampleTool, input, rules: [candidate],
      }));
      setTestResult(out);
    } catch (e) { setError(errMessage(e)); }
  };

  const draftRule = async () => {
    if (!aiRuleDesc.trim()) return;
    setAiRuleBusy(true); setError(""); setAiRuleNotice("");
    try {
      const out = await api<{ text: string; error?: string; draft?: Record<string, unknown> }>("/api/helper", jsonInit("POST", { engagement_id: selected?.id, message: aiRuleDesc, kind: "approval" }));
      const d = out.draft || {};
      if (Object.keys(d).length) {
        setRule({ ...EMPTY_RULE, name: String(d.name || "AI draft rule"), priority: Number(d.priority) || 100,
          match_type: String(d.match_type || "string"), pattern: String(d.pattern || ""),
          tool_pattern: String(d.tool_pattern || "*"),
          auto_decision: d.effect === "deny" ? "deny" : d.effect === "auto_approve" ? "approve" : "require_approval" });
      }
      setAiRuleNotice(out.error || out.text || "AI draft filled the form. Review, test, then save; nothing is active until you save.");
    } catch (e) { setError(errMessage(e)); }
    finally { setAiRuleBusy(false); }
  };
  if (!selected) return <EmptyState title="Select an engagement" hint="Approvals and rules are scoped to the engagement in the top bar." />;

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Approvals" description={<>Human-in-the-loop queue + full history + rule management for <strong>{selected.name}</strong>.</>}
        actions={<Button variant="ghost" onClick={() => setTick(t => t + 1)}>Refresh</Button>} />
      {error ? <ErrorBox message={error} /> : null}
      <Tabs active={tab} onChange={setTab} tabs={[
        { id: "pending", label: "Pending", count: pending.data?.items.length },
        { id: "history", label: "History", count: history.data?.items.length },
        ...(isAdmin ? [{ id: "rules", label: "Rules", count: rules.data?.items.length }] : []),
      ]} />

      {tab === "pending" ? (
        <Card>
          {pending.loading ? <Loading /> : null}
          {pending.error ? <ErrorBox message={pending.error} /> : null}
          {!pending.loading && (pending.data?.items || []).length === 0 ? <EmptyState title="No pending approvals" hint="A gated tool call pauses here until a human decides." /> : null}
          {(pending.data?.items || []).map(a => (
            <div key={a.id} className="approval" style={{ border: "1px solid var(--line)", borderRadius: 11, padding: 13, marginBottom: 10, background: "var(--panel-2)" }}>
              <div className="row">
                <span className="toolcall-name">{a.tool_name}</span>
                <StatusPill status={a.decision} />
                <span className="muted small">{a.agent_role} · rule: {a.rule_matched || "default human"} · {a.expires_at ? `expires ${fmtTime(a.expires_at)}` : ""}</span>
                <div className="spacer" />
                {canDecide ? <><Button onClick={() => decide(a.id, "approve")}>Approve</Button><Button variant="danger" onClick={() => decide(a.id, "deny")}>Deny</Button></> : <Pill tone="muted">read-only</Pill>}
              </div>
              <div className="muted small" style={{ marginTop: 6 }}>{a.target || "(no network target)"} · task: {truncate(a.task_goal, 100)}</div>
              <details style={{ marginTop: 6 }}><summary className="muted small">tool input</summary><JsonBlock value={a.tool_input} maxHeight={260} /></details>
            </div>
          ))}
        </Card>
      ) : null}

      {tab === "history" ? (
        <Card>
          <div className="row">
            <select value={decisionFilter} onChange={e => setDecisionFilter(e.target.value)}><option value="">all deciders</option>{DECIDERS.map(d => <option key={d} value={d}>{d}</option>)}</select>
            <select value={statusFilter} onChange={e => setStatusFilter(e.target.value)}><option value="">all decisions</option>{STATUSES.map(s => <option key={s} value={s}>{s}</option>)}</select>
            <div className="spacer" /><span className="muted small">{filteredHistory.length} shown</span>
          </div>
          {history.loading ? <Loading /> : null}
          {history.error ? <ErrorBox message={history.error} /> : null}
          {filteredHistory.length === 0 ? <EmptyState title="No history" /> : (
            <div className="table-wrap"><table>
              <thead><tr><th>Decision</th><th>By</th><th>Tool</th><th>Target</th><th>Rule</th><th>Reason</th><th>At</th></tr></thead>
              <tbody>{filteredHistory.map(a => (
                <tr key={a.id}>
                  <td><StatusPill status={a.decision} /></td>
                  <td>{a.decided_by || "—"}{a.decided_by_user ? <div className="muted small">{a.decided_by_user}</div> : null}</td>
                  <td className="mono small">{a.tool_name}</td>
                  <td className="mono small" style={{ maxWidth: 300, overflowWrap: "anywhere" }}>{a.target}</td>
                  <td className="small">{a.rule_matched || "—"}</td>
                  <td className="muted small">{truncate(a.reason || "", 80)}</td>
                  <td className="muted small">{fmtTime(a.decided_at || a.created_at)}</td>
                </tr>
              ))}</tbody>
            </table></div>
          )}
        </Card>
      ) : null}

      {tab === "rules" && isAdmin ? (
        <div className="grid grid-2">
          <Card>
            <h2>{rule.id ? "Edit rule" : "New rule"}</h2>
            <div className="notice"><strong>AI draft approval rule:</strong> describe the behavior; review/test/save explicitly. Nothing is auto-saved.
              <div className="row" style={{ marginTop: 8 }}><input value={aiRuleDesc} onChange={e => setAiRuleDesc(e.target.value)} placeholder="e.g. require human approval for ffuf fuzzing" style={{ flex: 1 }} /><Button type="button" variant="ghost" onClick={draftRule} disabled={aiRuleBusy || !aiRuleDesc.trim()}>{aiRuleBusy ? "Drafting…" : "AI draft rule"}</Button></div>
              {aiRuleNotice ? <div className="help">{aiRuleNotice}</div> : null}
            </div>
            <div className="form-grid">
              <Field label="Name"><input value={rule.name} onChange={e => setRule({ ...rule, name: e.target.value })} /></Field>
              <Field label="Priority (lower first)"><input type="number" value={rule.priority} onChange={e => setRule({ ...rule, priority: Number(e.target.value) })} /></Field>
              <Field label="Match type"><select value={rule.match_type} onChange={e => setRule({ ...rule, match_type: e.target.value })}>{["string", "regex", "argv_prefix"].map(m => <option key={m} value={m}>{m}</option>)}</select></Field>
              <Field label="Tool glob"><input value={rule.tool_pattern} onChange={e => setRule({ ...rule, tool_pattern: e.target.value })} placeholder="* / hackbot_*" /></Field>
              <Field label="Decision"><select value={rule.auto_decision} onChange={e => setRule({ ...rule, auto_decision: e.target.value })}><option value="require_approval">require human</option><option value="approve">auto approve</option><option value="deny">deny</option></select></Field>
              <div className="field"><span>Scope</span><label className="checkline"><input type="checkbox" checked={rule.global} onChange={e => setRule({ ...rule, global: e.target.checked })} /> Global (all engagements)</label><label className="checkline"><input type="checkbox" checked={rule.enabled} onChange={e => setRule({ ...rule, enabled: e.target.checked })} /> Enabled</label></div>
            </div>
            <Field label="Pattern" hint={rule.match_type === "argv_prefix" ? "JSON array (e.g. [\"nmap\",\"host\"]) or space-separated. Flags ignored; no pipes/subshells." : "String or RE2 regex."}>
              <textarea rows={4} value={rule.pattern} onChange={e => setRule({ ...rule, pattern: e.target.value })} spellCheck={false} />
            </Field>
            <div className="row" style={{ marginTop: 10 }}>
              <Button onClick={saveRule} disabled={ruleBusy || !rule.name}>{ruleBusy ? "Saving…" : rule.id ? "Update rule" : "Create rule"}</Button>
              {rule.id ? <Button variant="ghost" onClick={() => setRule(EMPTY_RULE)}>Cancel</Button> : null}
            </div>
            <div style={{ borderTop: "1px solid var(--line)", marginTop: 16, paddingTop: 14 }}>
              <h2>Test before saving</h2>
              <Field label="Sample tool"><input value={sampleTool} onChange={e => setSampleTool(e.target.value)} /></Field>
              <Field label="Sample tool input (JSON)"><textarea rows={4} value={sampleInput} onChange={e => setSampleInput(e.target.value)} spellCheck={false} /></Field>
              <div className="row" style={{ marginTop: 8 }}><Button variant="ghost" onClick={testRule}>Run rule test</Button></div>
              {testResult ? (
                <div className="stack" style={{ marginTop: 10 }}>
                  <div className="row"><Pill tone={testResult.decision === "deny" ? "bad" : testResult.decision === "auto_approve" ? "ok" : "warn"}>{String(testResult.decision)}</Pill><span className="muted small">matched: {String(testResult.rule || "none")}</span></div>
                  <JsonBlock value={testResult} maxHeight={300} />
                </div>
              ) : null}
            </div>
          </Card>
          <Card>
            <h2>Rule set</h2>
            {rules.loading ? <Loading /> : null}
            {rules.error ? <ErrorBox message={rules.error} /> : null}
            {!rules.loading && !rules.error && (rules.data?.items || []).length === 0 ? <EmptyState title="No rules" hint="No match means a human decision." /> : null}
            {(rules.data?.items || []).map(r => (
              <div key={r.id} className="order-item" style={{ marginBottom: 7 }}>
                <div className="order-name">
                  <strong>{r.name}</strong>{!r.engagement_id ? <span className="muted small"> · global</span> : null}
                  <div className="muted mono small">{r.match_type}: {Array.isArray(r.pattern_jsonb) ? JSON.stringify(r.pattern_jsonb) : r.pattern} · {r.tool_pattern} · p{r.priority}</div>
                </div>
                <Pill tone={r.auto_decision === "approve" ? "ok" : r.auto_decision === "deny" ? "bad" : "warn"}>{r.auto_decision || "require human"}</Pill>
                <Button variant="ghost" className="btn-sm" onClick={() => beginEdit(r)}>edit</Button>
                <Button variant="ghost" className="btn-sm" onClick={() => removeRule(r.id)}>delete</Button>
              </div>
            ))}
          </Card>
        </div>
      ) : null}
    </div>
  );
}
