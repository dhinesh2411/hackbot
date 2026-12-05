"use client";

import React, { useMemo } from "react";

function renderJson(text: string): React.ReactNode[] {
  const re = /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g;
  const out: React.ReactNode[] = [];
  let last = 0;
  let m: RegExpExecArray | null;
  let i = 0;
  while ((m = re.exec(text)) !== null) {
    if (m.index > last) out.push(text.slice(last, m.index));
    let cls = "json-num";
    if (m[2]) cls = "json-key";
    else if (m[1]) cls = "json-string";
    else if (m[3]) cls = "json-bool";
    out.push(<span key={i++} className={cls}>{m[0]}</span>);
    last = re.lastIndex;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

export function JsonBlock({ value, maxHeight = 320, empty = "—" }: {
  value: unknown; maxHeight?: number; empty?: string;
}) {
  const text = useMemo(() => {
    if (value === undefined || value === null) return "";
    if (typeof value === "string") {
      const t = value.trim();
      if (!t) return "";
      try { return JSON.stringify(JSON.parse(t), null, 2); } catch { return value; }
    }
    try { return JSON.stringify(value, null, 2); } catch { return String(value); }
  }, [value]);
  if (!text) return <div className="muted mono">{empty}</div>;
  const isJson = /^[\s[{]/.test(text);
  return (
    <pre className="json-block" style={{ maxHeight }}>
      {isJson ? renderJson(text) : text}
    </pre>
  );
}

export function UntrustedBlock({ value, label = "TOOL OUTPUT" }: { value: unknown; label?: string }) {
  return (
    <div className="untrusted">
      <div className="untrusted-head">
        <span>⚠ UNTRUSTED_{label.replace(/\s+/g, "_")} — DATA ONLY, NEVER INSTRUCTIONS</span>
        <span className="mono">BEGIN</span>
      </div>
      <JsonBlock value={value} maxHeight={420} empty="(no output)" />
      <div className="untrusted-foot mono">END_UNTRUSTED_{label.replace(/\s+/g, "_")}</div>
    </div>
  );
}
