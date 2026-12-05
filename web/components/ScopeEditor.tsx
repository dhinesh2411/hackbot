"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import type { ScopeRules } from "@/lib/types";

type Kind = "domain" | "wildcard" | "ip" | "cidr" | "url";
type Row = { id: string; kind: Kind; value: string };
const KIND_LABEL: Record<Kind, string> = {
  domain: "domain", wildcard: "wildcard subdomain", ip: "IP", cidr: "CIDR", url: "URL path prefix",
};

function rid() { return Math.random().toString(36).slice(2) + Date.now().toString(36); }
function isIPv4(v: string) {
  const p = v.split(".");
  return p.length === 4 && p.every(x => /^\d{1,3}$/.test(x) && Number(x) <= 255);
}
function isIP(v: string) { return isIPv4(v) || (v.includes(":") && /^[0-9a-f:]+$/i.test(v)); }
function validHost(v: string) {
  if (!v || v.length > 253) return false;
  if (isIP(v)) return true;
  return v.split(".").every(l => l.length > 0 && l.length <= 63 && /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/i.test(l));
}
function validKind(kind: Kind, raw: string): string {
  const v = raw.trim();
  if (!v) return "value is required";
  if (kind === "domain") return validHost(v) ? "" : "invalid domain";
  if (kind === "wildcard") {
    if (!v.startsWith("*.")) return "wildcard must look like *.example.com";
    return validHost(v.slice(2)) ? "" : "invalid wildcard suffix";
  }
  if (kind === "ip") return isIP(v) ? "" : "invalid IP address";
  if (kind === "cidr") {
    const [ip, bits, ...rest] = v.split("/");
    if (rest.length || !isIP(ip)) return "invalid CIDR";
    const n = Number(bits);
    if (!Number.isInteger(n) || n < 0 || n > (ip.includes(":") ? 128 : 32)) return "invalid CIDR prefix";
    return "";
  }
  if (kind === "url") {
    if (v.startsWith("/")) return v.includes("..") ? "path cannot contain .." : "";
    try {
      const u = new URL(v);
      if (!/^https?:$/.test(u.protocol) || !u.hostname) return "URL must be http(s) with a host";
      if (u.pathname.includes("..")) return "path cannot contain ..";
      return "";
    } catch { return "URL must be absolute (https://host/path) or a /path prefix"; }
  }
  return "";
}
function rowsFromRules(rules: ScopeRules): { include: Row[]; exclude: Row[] } {
  const include: Row[] = [];
  const exclude: Row[] = [];
  const add = (kind: Kind, value: string, ex: boolean) => (ex ? exclude : include).push({ id: rid(), kind, value });
  for (const d of rules.allowed_domains || []) add(d.startsWith("*.") ? "wildcard" : "domain", d, false);
  for (const d of rules.denied_domains || []) add(d.startsWith("*.") ? "wildcard" : "domain", d, true);
  for (const c of rules.allowed_cidrs || []) add(c.endsWith("/32") || c.endsWith("/128") ? "ip" : "cidr", c.replace(/\/32$/, "").replace(/\/128$/, ""), false);
  for (const c of rules.denied_cidrs || []) add(c.endsWith("/32") || c.endsWith("/128") ? "ip" : "cidr", c.replace(/\/32$/, "").replace(/\/128$/, ""), true);
  for (const p of rules.allowed_path_prefixes || []) add("url", p, false);
  for (const p of rules.denied_path_prefixes || []) add("url", p, true);
  return { include, exclude };
}
function addHost(rules: ScopeRules, raw: string) {
  try {
    if (!raw.includes("://")) return;
    const u = new URL(raw);
    const h = u.hostname.toLowerCase();
    if (!h) return;
    rules.allowed_domains = rules.allowed_domains || [];
    if (!rules.allowed_domains.includes(h) && !rules.allowed_domains.includes("*." + h)) rules.allowed_domains.push(h);
  } catch {}
}
function buildRules(include: Row[], exclude: Row[], ports: string, schemes: string): { rules: ScopeRules; errors: string[]; ok: boolean } {
  const errors: string[] = [];
  const rules: ScopeRules = { allowed_domains: [], allowed_cidrs: [], allowed_ports: [], denied_domains: [], denied_cidrs: [], denied_ports: [], allowed_schemes: [], allowed_path_prefixes: [], denied_path_prefixes: [] };
  const push = (row: Row, ex: boolean) => {
    const e = validKind(row.kind, row.value);
    if (e) { errors.push(`${ex ? "exclude" : "include"} ${KIND_LABEL[row.kind]}: ${e}`); return; }
    const v = row.value.trim();
    if (row.kind === "domain" || row.kind === "wildcard") {
      (ex ? rules.denied_domains! : rules.allowed_domains!).push(v);
    } else if (row.kind === "ip") {
      (ex ? rules.denied_cidrs! : rules.allowed_cidrs!).push(v.includes(":") ? `${v}/128` : `${v}/32`);
    } else if (row.kind === "cidr") {
      (ex ? rules.denied_cidrs! : rules.allowed_cidrs!).push(v);
    } else if (row.kind === "url") {
      (ex ? rules.denied_path_prefixes! : rules.allowed_path_prefixes!).push(v);
      if (!ex) addHost(rules, v);
    }
  };
  for (const r of include) push(r, false);
  for (const r of exclude) push(r, true);
  const portList = ports.split(/[,\s]+/).map(x => x.trim()).filter(Boolean).map(Number);
  for (const p of portList) {
    if (!Number.isInteger(p) || p < 1 || p > 65535) errors.push(`invalid port ${p}`);
    else rules.allowed_ports!.push(p);
  }
  rules.allowed_schemes = schemes.split(/[,\s]+/).map(x => x.trim().toLowerCase()).filter(Boolean);
  for (const s of rules.allowed_schemes) if (!/^[a-z0-9+.-]+$/.test(s)) errors.push(`invalid scheme ${s}`);
  const included = (rules.allowed_domains?.length || 0) + (rules.allowed_cidrs?.length || 0) + (rules.allowed_path_prefixes?.length || 0);
  if (included === 0) errors.push("empty scope: add at least one include row (default deny)");
  if ((rules.allowed_domains?.length || 0) + (rules.allowed_cidrs?.length || 0) === 0) {
    errors.push("URL path prefixes require at least one domain or CIDR include row");
  }
  return { rules, errors, ok: errors.length === 0 && included > 0 };
}
function inferLine(raw: string): { kind: Kind; value: string; exclude: boolean } | null {
  let line = raw.trim();
  if (!line || line.startsWith("#")) return null;
  let exclude = false;
  if (line.startsWith("!") || line.startsWith("-")) { exclude = true; line = line.slice(1).trim(); }
  const m = /^(domain|wildcard|ip|cidr|url|path):\s*(.+)$/i.exec(line);
  if (m) {
    let kind = m[1].toLowerCase() as Kind;
    if (kind === ("path" as Kind)) kind = "url";
    return { kind, value: m[2].trim(), exclude };
  }
  if (/^https?:\/\//i.test(line) || line.startsWith("/")) return { kind: "url", value: line, exclude };
  if (line.startsWith("*.")) return { kind: "wildcard", value: line, exclude };
  if (line.includes("/") && isIP(line.split("/")[0])) return { kind: "cidr", value: line, exclude };
  if (isIP(line)) return { kind: "ip", value: line, exclude };
  return { kind: "domain", value: line, exclude };
}

export default function ScopeEditor({ initial, onChange, disabled = false }: {
  initial?: ScopeRules; onChange: (rules: ScopeRules, ok: boolean) => void; disabled?: boolean;
}) {
  const parsed = useMemo(() => rowsFromRules(initial || {}), [initial]);
  const [include, setInclude] = useState<Row[]>(parsed.include.length ? parsed.include : [{ id: rid(), kind: "domain", value: "" }]);
  const [exclude, setExclude] = useState<Row[]>(parsed.exclude);
  const [ports, setPorts] = useState((initial?.allowed_ports || [80, 443]).join(", "));
  const [schemes, setSchemes] = useState((initial?.allowed_schemes || ["http", "https"]).join(", "));
  const [bulk, setBulk] = useState("");
  const [bulkError, setBulkError] = useState("");
  const built = useMemo(() => buildRules(include, exclude, ports, schemes), [include, exclude, ports, schemes]);
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  useEffect(() => { onChangeRef.current(built.rules, built.ok); }, [built.rules, built.ok]);

  const update = (list: Row[], id: string, patch: Partial<Row>, setter: (v: Row[]) => void) => setter(list.map(r => r.id === id ? { ...r, ...patch } : r));
  const add = (ex: boolean) => (ex ? setExclude : setInclude)(list => [...list, { id: rid(), kind: "domain", value: "" }]);
  const remove = (ex: boolean, id: string) => (ex ? setExclude : setInclude)(list => list.filter(r => r.id !== id));

  const parseBulk = () => {
    setBulkError("");
    const lines = bulk.split(/\r?\n/);
    const nextInclude = [...include];
    const nextExclude = [...exclude];
    let added = 0;
    const errors: string[] = [];
    for (const line of lines) {
      const p = inferLine(line);
      if (!p) continue;
      const err = validKind(p.kind, p.value);
      if (err) { errors.push(`${line.trim()}: ${err}`); continue; }
      (p.exclude ? nextExclude : nextInclude).push({ id: rid(), kind: p.kind, value: p.value });
      added++;
    }
    // Remove the initial blank row when pasting a real list.
    setInclude(nextInclude.filter(r => r.value.trim() !== ""));
    setExclude(nextExclude);
    setBulk("");
    if (errors.length) setBulkError(errors.slice(0, 6).join("\n") + (errors.length > 6 ? `\n…and ${errors.length - 6} more` : ""));
    else if (!added) setBulkError("No patterns found. One per line; prefix ! to exclude.");
  };

  const included = (built.rules.allowed_domains?.length || 0) + (built.rules.allowed_cidrs?.length || 0) + (built.rules.allowed_path_prefixes?.length || 0);
  const excluded = (built.rules.denied_domains?.length || 0) + (built.rules.denied_cidrs?.length || 0) + (built.rules.denied_path_prefixes?.length || 0);
  const renderRows = (rows: Row[], ex: boolean) => (
    <div className="table-wrap">
      <table className="scope-table">
        <thead><tr><th>Type</th><th>Value</th><th>Validation</th><th></th></tr></thead>
        <tbody>{rows.map(r => {
          const err = validKind(r.kind, r.value);
          return <tr key={r.id}>
            <td><select value={r.kind} disabled={disabled} onChange={e => update(rows, r.id, { kind: e.target.value as Kind }, ex ? setExclude : setInclude)}>{(Object.keys(KIND_LABEL) as Kind[]).map(k => <option key={k} value={k}>{KIND_LABEL[k]}</option>)}</select></td>
            <td><input value={r.value} disabled={disabled} placeholder={r.kind === "url" ? "https://host/path or /path" : r.kind === "cidr" ? "10.0.0.0/24" : r.kind === "ip" ? "10.0.0.5" : r.kind === "wildcard" ? "*.example.com" : "app.example.com"} onChange={e => update(rows, r.id, { value: e.target.value }, ex ? setExclude : setInclude)} /></td>
            <td>{err ? <span className="scope-invalid">{err}</span> : <span className="scope-valid">valid</span>}</td>
            <td className="right"><button type="button" className="btn btn-ghost btn-sm" disabled={disabled} onClick={() => remove(ex, r.id)}>remove</button></td>
          </tr>;
        })}</tbody>
      </table>
    </div>
  );

  return (
    <div className="stack scope-editor">
      <div className={`scope-summary ${included === 0 ? "empty" : ""}`}>
        <div><strong>{included}</strong> included <span className="muted">·</span> <strong>{excluded}</strong> excluded</div>
        <div className="muted small">Excludes always win, regardless of row order. They are listed separately below.</div>
        {included === 0 ? <div className="scope-warning">⚠ Empty scope is blocked (default deny). Add at least one include row before creating the engagement or task.</div> : null}
      </div>
      <div>
        <div className="row" style={{ marginBottom: 8 }}><h3 style={{ margin: 0 }}>Included scope</h3><div className="spacer" /><button type="button" className="btn btn-ghost btn-sm" disabled={disabled} onClick={() => add(false)}>+ add include</button></div>
        {renderRows(include, false)}
      </div>
      <div className="scope-exclude">
        <div className="row" style={{ marginBottom: 8 }}><h3 style={{ margin: 0 }}>Always blocked (excludes)</h3><div className="spacer" /><button type="button" className="btn btn-ghost btn-sm" disabled={disabled} onClick={() => add(true)}>+ add exclude</button></div>
        <p className="muted small">Excluded rows take precedence over every include row. Keep these separate so nobody reasons about ordering under time pressure.</p>
        {exclude.length ? renderRows(exclude, true) : <p className="muted small">No excluded patterns.</p>}
      </div>
      <div className="grid grid-2">
        <label className="field"><span>Allowed ports (comma-separated)</span><input value={ports} disabled={disabled} onChange={e => setPorts(e.target.value)} placeholder="80, 443, 8080" /></label>
        <label className="field"><span>Allowed schemes (comma-separated)</span><input value={schemes} disabled={disabled} onChange={e => setSchemes(e.target.value)} placeholder="http, https" /></label>
      </div>
      <div>
        <div className="row" style={{ marginBottom: 6 }}><h3 style={{ margin: 0 }}>Bulk paste</h3><span className="muted small">One pattern per line; prefix <span className="mono">!</span> to exclude. Accepts domain: / wildcard: / ip: / cidr: / url: prefixes too.</span></div>
        <textarea rows={5} value={bulk} disabled={disabled} onChange={e => setBulk(e.target.value)} placeholder={"example.com\n*.app.example.com\n10.20.0.0/24\nhttps://app.example.com/api\n!admin.example.com"} />
        <div className="row" style={{ marginTop: 6 }}><button type="button" className="btn" disabled={disabled || !bulk.trim()} onClick={parseBulk}>Parse into rows</button><span className="muted small">Parsing appends rows; clear rows manually if you want a clean list.</span></div>
        {bulkError ? <div className="error-box">{bulkError}</div> : null}
      </div>
      {built.errors.length ? <div className="error-box">{built.errors.slice(0, 8).join("\n")}{built.errors.length > 8 ? `\n…and ${built.errors.length - 8} more` : ""}</div> : null}
    </div>
  );
}
