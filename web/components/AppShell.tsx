"use client";

import React, { useState } from "react";
import { usePathname } from "next/navigation";
import { useAuth } from "@/lib/auth";
import { useTheme } from "@/lib/theme";
import { useEngagement } from "@/lib/engagement";
import { errMessage } from "@/lib/api";
import { Loading } from "./ui";
import HelperPanel from "./HelperPanel";

const NAV = [
  { href: "/engagements", label: "Engagements", roles: ["admin", "offense", "dfir", "blue", "patch"] },
  { href: "/campaigns", label: "Campaigns", roles: ["admin", "offense", "dfir"] },
  { href: "/red-team", label: "Red Team", roles: ["admin", "offense", "dfir"] },
  { href: "/red-team/arsenal", label: "Arsenal", roles: ["admin", "offense", "dfir"] },
  { href: "/tasks", label: "Tasks", roles: ["admin", "offense", "dfir"] },
  { href: "/findings", label: "Findings", roles: ["admin", "offense", "dfir", "blue", "patch"] },
  { href: "/assets", label: "Assets", roles: ["admin", "offense", "dfir", "blue"] },
  { href: "/traffic", label: "Traffic", roles: ["admin", "offense", "dfir", "blue"] },
  { href: "/approvals", label: "Approvals", roles: ["admin", "offense", "dfir"] },
  { href: "/agents", label: "Agents", roles: ["admin", "offense", "dfir"] },
  { href: "/llm-profiles", label: "LLM Profiles", roles: ["admin", "offense", "dfir"] },
  { href: "/toolset", label: "Toolset", roles: ["admin", "offense", "dfir"] },
  { href: "/skills", label: "Skills", roles: ["admin", "offense", "dfir"] },
  { href: "/principals", label: "Principals", roles: ["admin", "offense", "dfir"] },
  { href: "/coverage-matrix", label: "Coverage Matrix", roles: ["admin", "offense", "dfir"] },
  { href: "/mcp-servers", label: "MCP Servers", roles: ["admin", "offense", "dfir"] },
  { href: "/logs", label: "Logs", roles: ["admin", "offense", "dfir"] },
  { href: "/health", label: "Health", roles: ["admin", "offense", "dfir"] },
  { href: "/users", label: "Users", roles: ["admin", "dfir"] },
  { href: "/audit", label: "Audit", roles: ["admin", "dfir"] },
];

function Login() {
  const { login } = useAuth();
  const [username, setUsername] = useState("admin");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setError("");
    try { await login(username, password); }
    catch (e) { setError(errMessage(e)); }
    finally { setBusy(false); }
  };
  return (
    <div className="login-page">
      <div className="login-card">
        <div className="brand-mark">H</div>
        <h1>Hackbot</h1>
        <p className="muted">Authorized security orchestration console</p>
        <form onSubmit={submit}>
          <label>Username<input value={username} onChange={e => setUsername(e.target.value)} autoComplete="username" /></label>
          <label>Password<input type="password" value={password} onChange={e => setPassword(e.target.value)} autoComplete="current-password" autoFocus /></label>
          {error ? <div className="error-box" role="alert">{error}</div> : null}
          <button className="btn btn-primary" disabled={busy} type="submit">{busy ? "Signing in…" : "Sign in"}</button>
        </form>
        <p className="login-note muted">DB-backed role login (offense/DFIR/blue/patch/admin). API keys and scope rules stay server-side.</p>
      </div>
    </div>
  );
}

export default function AppShell({ children }: { children: React.ReactNode }) {
  const { token, role, ready, logout } = useAuth();
  const { theme, toggle } = useTheme();
  const { engagements, selectedId, select, loading } = useEngagement();
  const pathname = usePathname();

  if (!ready) return <div className="boot"><Loading label="Starting Hackbot…" /></div>;
  if (!token) return <Login />;

  return (
    <div className="shell">
      <header className="topbar">
        <div className="topbar-row">
          <a className="brand" href="/engagements"><span className="brand-mark small">H</span> Hackbot</a>
          <div className="context">
            <span className="context-label">ENGAGEMENT</span>
            <select value={selectedId} onChange={e => select(e.target.value)} disabled={loading || engagements.length === 0}>
              {engagements.length === 0 ? <option value="">No engagements</option> : null}
              {engagements.map(e => <option key={e.id} value={e.id}>{e.name}</option>)}
            </select>
            <a className="context-new" href="/engagements">manage</a>
          </div>
          <div className="topbar-spacer" />
          <span className="pill pill-muted" title="Signed-in role">{role || "…"}</span>
          <button className="btn btn-ghost" onClick={toggle} title="Toggle light/dark theme" aria-label="Toggle light/dark theme">{theme === "dark" ? "☀ Light" : "☾ Dark"}</button>
          <button className="btn btn-ghost" onClick={logout}>Sign out</button>
        </div>
        <nav className="nav" aria-label="Main navigation">
          {(() => {
            const visible = NAV.filter(item => item.roles.includes(role));
            const matches = visible.filter(item => pathname === item.href || pathname.startsWith(item.href + "/"));
            const best = matches.sort((a, b) => b.href.length - a.href.length)[0]?.href;
            return visible.map(item => {
              const active = item.href === best;
              return <a key={item.href} href={item.href} className={"nav-link" + (active ? " active" : "")} aria-current={active ? "page" : undefined}>{item.label}</a>;
            });
          })()}
        </nav>
      </header>
      <main className="page">{children}</main>
      <footer className="footer">
        <span>Hackbot · authorized targets only</span>
        <span className="mono">{selectedId ? selectedId.slice(0, 8) : "no engagement"}</span>
      </footer>
      <HelperPanel />
    </div>
  );
}
