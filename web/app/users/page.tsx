"use client";

import React, { useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useApi } from "@/lib/hooks";
import type { ListResponse, User } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, fmtTime } from "@/components/ui";

const ROLES = ["offense", "dfir", "blue", "patch", "admin"];

export default function UsersPage() {
  const { role } = useAuth();
  const canWrite = role === "admin";
  const users = useApi<ListResponse<User>>(role === "admin" || role === "dfir" ? "/api/users" : null);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [newRole, setNewRole] = useState("offense");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);

  if (role !== "admin" && role !== "dfir") return <EmptyState title="Admin only" hint="User management is restricted to admin; DFIR has read-only access." />;

  const create = async (e: React.FormEvent) => {
    e.preventDefault(); setBusy(true); setError("");
    try {
      await api("/api/users", jsonInit("POST", { username, password, role: newRole }));
      setUsername(""); setPassword(""); users.refresh(); setTick(t => t + 1);
    } catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };
  const update = async (id: string, body: Record<string, unknown>) => {
    setError("");
    try { await api(`/api/users/${id}`, jsonInit("PATCH", body)); users.refresh(); }
    catch (e) { setError(errMessage(e)); }
  };
  const remove = async (id: string, name: string) => {
    if (!confirm(`Delete user ${name}?`)) return;
    setError("");
    try { await api(`/api/users/${id}`, { method: "DELETE" }); users.refresh(); }
    catch (e) { setError(errMessage(e)); }
  };

  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Users & roles" description="Server-enforced roles: offense, dfir, blue, patch, admin. Passwords are bcrypt-hashed; audit rows record every write." />
      <div className="grid grid-2">
        {canWrite ? <Card>
          <h2>Create user</h2>
          <form className="stack" onSubmit={create}>
            <Field label="Username"><input value={username} onChange={e => setUsername(e.target.value)} required /></Field>
            <Field label="Password (min 8)"><input type="password" value={password} onChange={e => setPassword(e.target.value)} required minLength={8} autoComplete="new-password" /></Field>
            <Field label="Role"><select value={newRole} onChange={e => setNewRole(e.target.value)}>{ROLES.map(r => <option key={r} value={r}>{r}</option>)}</select></Field>
            <Button type="submit" disabled={busy}>{busy ? "Creating…" : "Create user"}</Button>
            {error ? <ErrorBox message={error} /> : null}
          </form>
        </Card> : null}
        <Card>
          <h2>Role matrix</h2>
          <div className="small" style={{ lineHeight: 1.8 }}>
            <div><Pill tone="info">offense</Pill> full offensive read/write; no user admin.</div>
            <div><Pill tone="muted">dfir</Pill> read-only everything; incident notes + timeline export.</div>
            <div><Pill tone="info">blue</Pill> sanitized findings/coverage; detected tri-state.</div>
            <div><Pill tone="warn">patch</Pill> finding status/assigned_to + retest; no tasks/approvals/LLM.</div>
            <div><Pill tone="ok">admin</Pill> everything, including users, LLM profiles, rules, audit.</div>
          </div>
        </Card>
      </div>
      <Card>
        <h2>Users</h2>
        {users.loading ? <Loading /> : null}
        {users.error ? <ErrorBox message={users.error} /> : null}
        {!users.loading && (users.data?.items || []).length === 0 ? <EmptyState title="No users" /> : null}
        {(users.data?.items || []).length ? (
          <div className="table-wrap"><table>
            <thead><tr><th>Username</th><th>Role</th><th>Enabled</th><th>Updated</th><th>Actions</th></tr></thead>
            <tbody>{(users.data?.items || []).map(u => (
              <tr key={u.id}>
                <td><strong>{u.username}</strong><div className="muted mono small">{u.id.slice(0, 8)}</div></td>
                <td>{canWrite ? <select value={u.role} onChange={e => update(u.id, { role: e.target.value })}>{ROLES.map(r => <option key={r} value={r}>{r}</option>)}</select> : <Pill tone="info">{u.role}</Pill>}</td>
                <td>{canWrite ? <input type="checkbox" checked={u.enabled} onChange={e => update(u.id, { enabled: e.target.checked })} /> : (u.enabled ? "yes" : "no")}</td>
                <td className="muted small">{fmtTime(u.updated_at)}</td>
                <td>{canWrite ? <Button variant="ghost" className="btn-sm" onClick={() => remove(u.id, u.username)}>delete</Button> : null}</td>
              </tr>
            ))}</tbody>
          </table></div>
        ) : null}
        <p className="help">The bootstrap admin is recreated/refreshed from HACKBOT_AUTH_USERNAME/password at boot. The last enabled admin cannot be demoted or deleted.</p>
      </Card>
    </div>
  );
}
