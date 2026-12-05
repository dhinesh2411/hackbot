"use client";

import React from "react";

export function Card({ children, className = "" }: { children: React.ReactNode; className?: string }) {
  return <section className={"card " + className}>{children}</section>;
}

export function PageHeader({ title, description, actions }: {
  title: string; description?: React.ReactNode; actions?: React.ReactNode;
}) {
  return (
    <header className="page-head">
      <div>
        <h1>{title}</h1>
        {description ? <p className="muted">{description}</p> : null}
      </div>
      {actions ? <div className="actions">{actions}</div> : null}
    </header>
  );
}

export function Loading({ label = "Loading…" }: { label?: string }) {
  return <div className="loading"><span className="spinner" /> {label}</div>;
}

export function ErrorBox({ message }: { message: string }) {
  if (!message) return null;
  return <div className="error-box" role="alert">{message}</div>;
}

export function EmptyState({ title, hint, action }: {
  title: string; hint?: string; action?: React.ReactNode;
}) {
  return (
    <div className="empty">
      <div className="empty-mark">◇</div>
      <h3>{title}</h3>
      {hint ? <p className="muted">{hint}</p> : null}
      {action ? <div style={{ marginTop: 14 }}>{action}</div> : null}
    </div>
  );
}

const TONES: Record<string, string> = {
  ok: "ok", allowed: "ok", completed: "ok", approved: "ok", verified: "ok", tested: "ok",
  running: "info", planning: "info", queued: "muted", info: "info", human: "info",
  pending: "warn", pending_approval: "warn", awaiting_approval: "warn", paused: "warn",
  stalled: "bad",
  unverified: "warn", rule: "warn",
  bad: "bad", failed: "bad", denied: "bad", expired: "bad", scope_blocked: "bad",
  critical: "critical", high: "high", medium: "medium", low: "low",
  fixed: "ok", wont_fix: "muted", cancelled: "bad", system: "muted",
};

export function toneFor(value: string): string {
  return TONES[(value || "").toLowerCase()] || "muted";
}
export function Pill({ children, tone }: { children: React.ReactNode; tone?: string }) {
  return <span className={"pill pill-" + (tone || toneFor(String(children)))}>{children}</span>;
}
export function StatusPill({ status }: { status: string }) {
  return <Pill>{status}</Pill>;
}

export function Button({ children, variant = "primary", ...props }: React.ButtonHTMLAttributes<HTMLButtonElement> & { variant?: string }) {
  return <button {...props} className={"btn btn-" + variant + (props.className ? " " + props.className : "")}>{children}</button>;
}

export function Field({ label, children, hint }: { label: string; children: React.ReactNode; hint?: string }) {
  return (
    <label className="field">
      <span>{label}</span>
      {children}
      {hint ? <small className="muted">{hint}</small> : null}
    </label>
  );
}

export function Progress({ value, max, tone = "" }: { value: number; max: number; tone?: string }) {
  const pct = max > 0 ? Math.min(100, (value / max) * 100) : 0;
  return (
    <div className="progress" title={`${value} / ${max}`}>
      <div className={"progress-bar " + tone} style={{ width: pct + "%" }} />
    </div>
  );
}

export function Tabs({ tabs, active, onChange }: {
  tabs: { id: string; label: string; count?: number }[];
  active: string;
  onChange: (id: string) => void;
}) {
  return (
    <div className="tabs" role="tablist">
      {tabs.map(t => (
        <button key={t.id} role="tab" aria-selected={active === t.id}
          className={"tab" + (active === t.id ? " active" : "")} onClick={() => onChange(t.id)}>
          {t.label}{typeof t.count === "number" ? <span className="tab-count">{t.count}</span> : null}
        </button>
      ))}
    </div>
  );
}

export function Stat({ label, value, sub }: { label: string; value: React.ReactNode; sub?: React.ReactNode }) {
  return <div className="stat"><span className="stat-label">{label}</span><div className="stat-value">{value}</div>{sub ? <div className="stat-sub muted">{sub}</div> : null}</div>;
}

export function fmtTime(v?: string | null): string {
  if (!v) return "—";
  const d = new Date(v);
  return isNaN(d.getTime()) ? v : d.toLocaleString();
}
export function fmtShort(v?: string | null): string {
  if (!v) return "—";
  const d = new Date(v);
  return isNaN(d.getTime()) ? v : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}
export function timeAgo(v?: string | null): string {
  if (!v) return "—";
  const s = Math.floor((Date.now() - new Date(v).getTime()) / 1000);
  if (s < 60) return `${s}s ago`;
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}
export function truncate(s: string, n = 120): string {
  return s.length > n ? s.slice(0, n) + "…" : s;
}
export function scopeSummary(scope: Record<string, unknown> | undefined): string {
  if (!scope) return "no scope";
  const parts: string[] = [];
  const arr = (k: string) => Array.isArray(scope[k]) ? (scope[k] as unknown[]).length : 0;
  if (arr("allowed_domains")) parts.push(`${arr("allowed_domains")} domains`);
  if (arr("allowed_cidrs")) parts.push(`${arr("allowed_cidrs")} CIDRs`);
  if (arr("allowed_ports")) parts.push(`${arr("allowed_ports")} ports`);
  if (arr("denied_domains") || arr("denied_cidrs")) parts.push("denies");
  return parts.length ? parts.join(" · ") : "no allow rules";
}
