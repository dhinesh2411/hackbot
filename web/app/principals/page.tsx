"use client";
import React, { useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi } from "@/lib/hooks";
import type { ListResponse, Principal, PrincipalLoginEvent, PrincipalSession } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, fmtTime } from "@/components/ui";

const EXAMPLE = JSON.stringify([
  { action: "navigate", url: "https://app.example.com/login" },
  { action: "fill", selector: "input[name=username]", value: "{{username}}" },
  { action: "fill", selector: "input[name=password]", value: "{{password}}" },
  { action: "click", selector: "button[type=submit]" },
], null, 2);

type FormState = {
  name: string; role_label: string;
  username: string; password: string; totp_secret: string;
  auth_method: string; login_strategy: string; login_url: string;
  success_selector: string; success_url_contains: string; failure_selector: string;
  auto_login: boolean; session_ttl_seconds: string;
  username_field: string; password_field: string; token_json_path: string;
  token_storage_key: string; headers: string; login_macro: string;
};
const EMPTY: FormState = {
  name: "", role_label: "", username: "", password: "", totp_secret: "",
  auth_method: "form", login_strategy: "browser", login_url: "",
  success_selector: "", success_url_contains: "", failure_selector: "",
  auto_login: true, session_ttl_seconds: "3600",
  username_field: "username", password_field: "password", token_json_path: "",
  token_storage_key: "", headers: "", login_macro: EXAMPLE,
};
const CLEAR_EMPTY = { username: false, password: false, totp_secret: false, headers: false, token_storage_key: false };
type ClearState = typeof CLEAR_EMPTY;

function SessionPill({ session, loading }: { session?: PrincipalSession | null; loading: boolean }) {
  if (loading) return <Pill tone="muted">session…</Pill>;
  if (!session) return <Pill tone="muted">no session</Pill>;
  return <Pill tone={session.status === "active" ? "ok" : "warn"}>{session.status}</Pill>;
}

function LoginHistoryPanel({ principal, onClose }: { principal: Principal; onClose: () => void }) {
  const events = useApi<{ items: PrincipalLoginEvent[] }>(`/api/principals/${principal.id}/login-events?limit=20`);
  return (
    <div className="notice" style={{ marginTop: 8 }}>
      <div className="row"><strong>Login history — {principal.name}</strong><div className="spacer" /><Button variant="ghost" className="btn-sm" onClick={onClose}>close</Button></div>
      {events.loading ? <Loading label="Loading events…" /> : null}
      {events.error ? <ErrorBox message={events.error} /> : null}
      {!events.loading && !events.error && (events.data?.items || []).length === 0 ? <div className="muted small">No login attempts recorded.</div> : null}
      {(events.data?.items || []).length ? (
        <div className="table-wrap" style={{ marginTop: 8 }}>
          <table>
            <thead><tr><th>When</th><th>Strategy</th><th>Result</th><th>Reason</th><th>Task</th></tr></thead>
            <tbody>
              {(events.data?.items || []).map((ev, i) => (
                <tr key={i}><td className="muted small">{fmtTime(ev.created_at)}</td><td>{ev.strategy || "—"}</td>
                  <td><Pill tone={ev.result === "success" ? "ok" : ev.result === "blocked" ? "warn" : "bad"}>{ev.result}</Pill></td>
                  <td className="muted small">{ev.reason || "—"}</td><td className="mono small">{ev.task_id || "—"}</td></tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
    </div>
  );
}

function PrincipalRow({
  p, canWrite, busy, refreshTick, showHistory, onEdit, onDelete, onLogin, onHistory,
}: {
  p: Principal; canWrite: boolean; busy: boolean; refreshTick: number; showHistory: boolean;
  onEdit: (p: Principal) => void; onDelete: (p: Principal) => void;
  onLogin: (p: Principal) => void; onHistory: (p: Principal) => void;
}) {
  const sess = useApi<{ session?: PrincipalSession }>(`/api/principals/${p.id}/session`, [refreshTick]);
  const session = sess.data?.session || null;
  return (
    <div className="skill-card">
      <div className="row">
        <strong>{p.name}</strong>
        <Pill tone="info">{p.role_label || "no role"}</Pill>
        <Pill tone="muted">{p.auth_method}/{p.login_strategy || "browser"}</Pill>
        {p.has_password ? <Pill tone="ok">password</Pill> : null}
        {p.has_totp ? <Pill tone="ok">totp</Pill> : null}
        {p.auto_login ? <Pill tone="info">auto-login</Pill> : <Pill tone="muted">manual login</Pill>}
        <div className="spacer" />
        <SessionPill session={session} loading={sess.loading} />
        {canWrite ? <Button variant="ghost" className="btn-sm" onClick={() => onLogin(p)} disabled={busy}>login</Button> : null}
        <Button variant="ghost" className="btn-sm" onClick={() => onHistory(p)}>history</Button>
        {canWrite ? <><Button variant="ghost" className="btn-sm" onClick={() => onEdit(p)}>edit</Button>
          <Button variant="ghost" className="btn-sm" onClick={() => onDelete(p)}>delete</Button></> : null}
      </div>
      <div className="muted small">
        {p.header_names?.length ? `headers: ${p.header_names.join(", ")}` : "no static headers"} · macro steps: {p.login_macro_steps ?? p.login_macro?.length ?? 0}
        {session ? ` · expires ${fmtTime(session.expires_at)} · logins ${session.login_count}` : ""}
      </div>
      {showHistory ? <LoginHistoryPanel principal={p} onClose={() => onHistory(p)} /> : null}
    </div>
  );
}

export default function PrincipalsPage() {
  const { role } = useAuth();
  const { selected } = useEngagement();
  const canWrite = role === "admin" || role === "offense";
  const list = useApi<ListResponse<Principal>>(selected ? `/api/engagements/${selected.id}/principals` : null);
  const tasks = useApi<ListResponse<{ id: string }>>(selected ? `/api/tasks?engagement_id=${selected.id}&limit=1` : null);
  const [form, setForm] = useState<FormState>(EMPTY);
  const [clear, setClear] = useState<ClearState>(CLEAR_EMPTY);
  const [editing, setEditing] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [historyFor, setHistoryFor] = useState("");
  const [refreshTick, setRefreshTick] = useState(0);
  const [loginResults, setLoginResults] = useState<Record<string, string>>({});
  const taskId = tasks.data?.items?.[0]?.id || "";

  if (!selected) return <EmptyState title="Select an engagement" hint="Principals are engagement-scoped identities." />;
  const set = <K extends keyof FormState>(k: K, v: FormState[K]) => setForm(f => ({ ...f, [k]: v }));
  const bump = () => { setRefreshTick(n => n + 1); list.refresh(); };
  const reset = () => { setEditing(""); setForm(EMPTY); setClear(CLEAR_EMPTY); setError(""); };
  const edit = (p: Principal) => {
    setEditing(p.id);
    setForm({
      ...EMPTY,
      name: p.name, role_label: p.role_label, auth_method: p.auth_method || "form",
      login_strategy: p.login_strategy || "browser", login_url: p.login_url || "",
      success_selector: p.success_selector || "", success_url_contains: p.success_url_contains || "",
      failure_selector: p.failure_selector || "", auto_login: p.auto_login !== false,
      session_ttl_seconds: String(p.session_ttl_seconds || 3600),
      username_field: p.username_field || "username", password_field: p.password_field || "password",
      token_json_path: p.token_json_path || "", token_storage_key: p.token_storage_key || "",
      login_macro: JSON.stringify(p.login_macro || [], null, 2),
    });
    setClear(CLEAR_EMPTY); setError(""); setNotice("");
  };

  const save = async () => {
    setBusy(true); setError(""); setNotice("");
    try {
      const steps = form.login_macro.trim() ? JSON.parse(form.login_macro) : [];
      if (!Array.isArray(steps)) throw new Error("login macro must be a JSON array");
      const body: Record<string, unknown> = {
        name: form.name, role_label: form.role_label, auth_method: form.auth_method || "form",
        login_macro: steps, login_strategy: form.login_strategy, login_url: form.login_url,
        success_selector: form.success_selector, success_url_contains: form.success_url_contains,
        failure_selector: form.failure_selector, auto_login: form.auto_login,
        session_ttl_seconds: Number(form.session_ttl_seconds) || 3600,
        username_field: form.username_field, password_field: form.password_field,
        token_json_path: form.token_json_path,
      };
      if (form.username || clear.username) body.username = form.username;
      if (form.password || clear.password) body.password = form.password;
      if (form.totp_secret || clear.totp_secret) body.totp_secret = form.totp_secret;
      if (form.token_storage_key || clear.token_storage_key) body.token_storage_key = form.token_storage_key;
      if (form.headers.trim()) body.headers = JSON.parse(form.headers);
      else if (clear.headers) body.clear_headers = true;
      if (editing) await api(`/api/principals/${editing}`, jsonInit("PATCH", body));
      else await api(`/api/engagements/${selected.id}/principals`, jsonInit("POST", body));
      bump(); setNotice(editing ? "Principal updated." : "Principal created."); reset();
    } catch (e) { setError(errMessage(e)); } finally { setBusy(false); }
  };

  const testLogin = async () => {
    if (!editing) { setNotice("Save the principal before testing."); return; }
    setBusy(true); setError(""); setNotice("");
    try {
      const out = await api<{ ok: boolean; session?: PrincipalSession }>(`/api/principals/${editing}/test-login`, jsonInit("POST", taskId ? { task_id: taskId } : {}));
      setNotice(out.ok ? `Login succeeded · status ${out.session?.status || "active"} · expires ${fmtTime(out.session?.expires_at)}` : "Login failed");
      bump();
    } catch (e) { setError(errMessage(e)); } finally { setBusy(false); }
  };

  const loginOne = async (p: Principal) => {
    setBusy(true); setError("");
    try {
      const out = await api<{ ok: boolean; session?: PrincipalSession }>(`/api/principals/${p.id}/login`, jsonInit("POST", taskId ? { task_id: taskId } : {}));
      setLoginResults(r => ({ ...r, [p.id]: out.ok ? `ok · ${out.session?.status || "active"}` : "failed" }));
      bump();
    } catch (e) { setLoginResults(r => ({ ...r, [p.id]: errMessage(e) })); }
    finally { setBusy(false); }
  };
  const loginAll = async () => {
    if (!canWrite) return;
    setBusy(true); setError(""); setLoginResults({});
    try {
      for (const p of list.data?.items || []) await loginOne(p);
    } finally { setBusy(false); }
  };
  const remove = async (p: Principal) => {
    if (!confirm(`Delete principal ${p.name}?`)) return;
    try { await api(`/api/principals/${p.id}`, { method: "DELETE" }); bump(); } catch (e) { setError(errMessage(e)); }
  };

  return <div className="stack" style={{ gap: 18 }}>
    <PageHeader title="Principals" description={<span>Engagement-scoped identities with server-side login, encrypted credentials and sessions. Macros use <span className="mono">{"{{username}}"}</span>, <span className="mono">{"{{password}}"}</span> and <span className="mono">{"{{totp}}"}</span>; never paste literal credentials.</span>}
      actions={canWrite ? <Button onClick={loginAll} disabled={busy || !(list.data?.items || []).length}>Login all</Button> : null} />
    {error ? <ErrorBox message={error} /> : null}{notice ? <div className="notice">{notice}</div> : null}
    {Object.keys(loginResults).length ? <div className="notice">{Object.entries(loginResults).map(([id, msg]) => <div key={id} className="small"><span className="mono">{id.slice(0, 8)}</span> {msg}</div>)}</div> : null}
    <div className="grid grid-2">
      {canWrite ? <Card><h2>{editing ? "Edit principal" : "New principal"}</h2><div className="stack">
        <Field label="Name"><input value={form.name} onChange={e => set("name", e.target.value)} placeholder="regular_user" /></Field>
        <Field label="Role label"><input value={form.role_label} onChange={e => set("role_label", e.target.value)} placeholder="user / admin" /></Field>
        <div className="grid grid-2">
          <Field label={`Username${editing ? " (blank = keep)" : ""}`}><input value={form.username} onChange={e => set("username", e.target.value)} autoComplete="off" /></Field>
          <Field label={`Password${editing ? " (blank = keep)" : ""}`}><input type="password" value={form.password} onChange={e => set("password", e.target.value)} autoComplete="new-password" /></Field>
        </div>
        <div className="row" style={{ gap: 8 }}><Button variant="ghost" className="btn-sm" onClick={() => { setClear(c => ({ ...c, username: true })); set("username", ""); }}>clear username</Button>
          <Button variant="ghost" className="btn-sm" onClick={() => { setClear(c => ({ ...c, password: true })); set("password", ""); }}>clear password</Button>
          <Button variant="ghost" className="btn-sm" onClick={() => { setClear(c => ({ ...c, totp_secret: true })); set("totp_secret", ""); }}>clear TOTP</Button></div>
        <Field label={`TOTP secret${editing ? " (blank = keep)" : ""}`} hint="Base32 secret; used only for {{totp}}/totp steps."><input type="password" value={form.totp_secret} onChange={e => set("totp_secret", e.target.value)} autoComplete="off" /></Field>
        <div className="grid grid-2">
          <Field label="Login strategy"><select value={form.login_strategy} onChange={e => set("login_strategy", e.target.value)}>
            {["browser", "http_form", "http_json", "basic", "bearer", "cookie"].map(s => <option key={s} value={s}>{s}</option>)}
          </select></Field>
          <Field label="Session TTL (seconds)"><input type="number" min={60} max={86400} value={form.session_ttl_seconds} onChange={e => set("session_ttl_seconds", e.target.value)} /></Field>
        </div>
        <Field label="Login URL"><input value={form.login_url} onChange={e => set("login_url", e.target.value)} placeholder="https://app.example.com/login" /></Field>
        <div className="grid grid-2">
          <Field label="Success selector"><input value={form.success_selector} onChange={e => set("success_selector", e.target.value)} placeholder="#dashboard" /></Field>
          <Field label="Success URL contains"><input value={form.success_url_contains} onChange={e => set("success_url_contains", e.target.value)} placeholder="/dashboard" /></Field>
        </div>
        <Field label="Failure selector"><input value={form.failure_selector} onChange={e => set("failure_selector", e.target.value)} placeholder=".error" /></Field>
        <div className="grid grid-2">
          <Field label="Username field"><input value={form.username_field} onChange={e => set("username_field", e.target.value)} /></Field>
          <Field label="Password field"><input value={form.password_field} onChange={e => set("password_field", e.target.value)} /></Field>
        </div>
        <div className="grid grid-2">
          <Field label="Token JSON path"><input value={form.token_json_path} onChange={e => set("token_json_path", e.target.value)} placeholder="data.token" /></Field>
          <Field label="Token storage key"><input value={form.token_storage_key} onChange={e => set("token_storage_key", e.target.value)} placeholder="access_token" /></Field>
        </div>
        <label className="checkline"><input type="checkbox" checked={form.auto_login} onChange={e => set("auto_login", e.target.checked)} /> auto-login on expiry</label>
        <Field label={`Static headers JSON (write-only)${editing ? " — blank = keep" : ""}`} hint="Values are encrypted and never returned."><textarea rows={3} value={form.headers} onChange={e => set("headers", e.target.value)} spellCheck={false} placeholder='{"Authorization":"Bearer …"}' /></Field>
        <div className="row"><Button variant="ghost" className="btn-sm" onClick={() => { setClear(c => ({ ...c, headers: true })); set("headers", ""); }}>clear headers</Button></div>
        <Field label="Login macro (JSON steps)" hint="Use placeholders, not literal credentials."><textarea rows={12} value={form.login_macro} onChange={e => set("login_macro", e.target.value)} spellCheck={false} /></Field>
        <div className="row"><Button onClick={save} disabled={busy || !form.name.trim()}>{editing ? "Save" : "Create"}</Button>
          {editing ? <Button variant="ghost" onClick={testLogin} disabled={busy}>Test login</Button> : null}
          {editing ? <Button variant="ghost" onClick={reset}>Cancel</Button> : null}</div>
        <p className="help">Credentials are encrypted server-side and never returned by the API. Test login stores only session metadata.</p>
      </div></Card> : <Card><h2>Read-only role</h2><p className="muted">DFIR/blue can inspect session status and login history; credential values and macro values are hidden.</p></Card>}
      <Card><h2>Principals</h2>
        {list.loading ? <Loading /> : null}{list.error ? <ErrorBox message={list.error} /> : null}
        {!list.loading && !list.error && (list.data?.items || []).length === 0 ? <EmptyState title="No principals" hint="Create two identities for cross-principal testing." /> : null}
        <div className="stack">{(list.data?.items || []).map(p => <PrincipalRow key={p.id} p={p} canWrite={canWrite} busy={busy} refreshTick={refreshTick}
          showHistory={historyFor === p.id} onEdit={edit} onDelete={remove} onLogin={loginOne}
          onHistory={(x) => setHistoryFor(h => h === x.id ? "" : x.id)} />)}</div>
      </Card>
    </div>
  </div>;
}
