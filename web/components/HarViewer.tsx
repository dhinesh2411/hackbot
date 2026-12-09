"use client";

import React, { useMemo, useState } from "react";
import { Pill } from "./ui";

type Entry = {
  url?: string;
  method?: string;
  status?: number;
  mime?: string;
  size?: number;
  req?: Record<string, unknown>;
  resp?: Record<string, unknown>;
  raw?: unknown;
};

function headerRows(v: unknown): [string, string][] {
  if (!v || typeof v !== "object") return [];
  return Object.entries(v as Record<string, unknown>).map(([k, val]) => [k, Array.isArray(val) ? val.join(", ") : String(val)]);
}

export default function HarViewer({ payload }: { payload: unknown }) {
  const p = (payload || {}) as { har?: unknown; websockets?: unknown };
  const har = (p.har || {}) as { log?: { entries?: unknown[] }; entries?: unknown[] };
  const rawEntries = (har.log?.entries || har.entries || []) as Record<string, unknown>[];
  const websockets = (Array.isArray(p.websockets) ? p.websockets : []) as { url?: string; frames?: { direction?: string; opcode?: number; payload?: string; at?: string }[] }[];
  const [q, setQ] = useState("");
  const [open, setOpen] = useState<number | null>(null);

  const rows: Entry[] = useMemo(() => rawEntries.map((e) => {
    const h = (e._har || {}) as { request?: Record<string, unknown>; response?: Record<string, unknown> };
    const req = (h.request || (e.request as Record<string, unknown>) || {}) as Record<string, unknown>;
    const resp = (h.response || (e.response as Record<string, unknown>) || {}) as Record<string, unknown>;
    const content = (resp.content || {}) as Record<string, unknown>;
    return {
      url: String(req.url || e.url || ""),
      method: String(req.method || e.method || "?"),
      status: Number(resp.status ?? e.status ?? 0),
      mime: String(content.mimeType || e.mime_type || ""),
      size: Number(content.size ?? e.size ?? 0),
      req,
      resp,
      raw: e,
    };
  }).filter((e) => !q || String(e.url).toLowerCase().includes(q.toLowerCase())), [rawEntries, q]);

  return (
    <div className="stack">
      <div className="row">
        <h3 style={{ margin: 0 }}>HAR</h3>
        <span className="muted small">{rawEntries.length} entries · {websockets.length} websocket(s)</span>
        <div className="spacer" />
        <input placeholder="filter URL" value={q} onChange={(e) => setQ(e.target.value)} style={{ maxWidth: 260 }} />
      </div>
      <div className="table-wrap">
        <table>
          <thead><tr><th>Method</th><th>URL</th><th>Status</th><th>Type</th><th>Size</th></tr></thead>
          <tbody>
            {rows.map((e, i) => (
              <React.Fragment key={i}>
                <tr onClick={() => setOpen(open === i ? null : i)} style={{ cursor: "pointer" }}>
                  <td><span className="pill pill-info">{e.method}</span></td>
                  <td className="mono small" style={{ overflowWrap: "anywhere" }}>{e.url}</td>
                  <td>{e.status ? <Pill tone={e.status < 400 ? "ok" : "bad"}>{e.status}</Pill> : <span className="muted">—</span>}</td>
                  <td className="muted small">{e.mime || "—"}</td>
                  <td className="muted small">{e.size ? `${e.size} B` : "—"}</td>
                </tr>
                {open === i ? (
                  <tr><td colSpan={5}>
                    <div className="grid grid-2" style={{ gap: 12 }}>
                      <div>
                        <div className="muted small">REQUEST headers</div>
                        <div className="kv">{headerRows(e.req?.headers).map(([k, v]) => <div key={k}><span>{k}</span><span className="mono small" style={{ overflowWrap: "anywhere" }}>{v}</span></div>)}</div>
                        {"postData" in (e.req || {}) ? <><div className="muted small">REQUEST body</div><pre className="mono small" style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{String((e.req as Record<string, unknown>).postData || "").slice(0, 8000)}</pre></> : null}
                      </div>
                      <div>
                        <div className="muted small">RESPONSE headers</div>
                        <div className="kv">{headerRows(e.resp?.headers).map(([k, v]) => <div key={k}><span>{k}</span><span className="mono small" style={{ overflowWrap: "anywhere" }}>{v}</span></div>)}</div>
                        <div className="muted small">RESPONSE body</div>
                        <pre className="mono small" style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{String(((e.resp?.content as Record<string, unknown>)?.text) || "").slice(0, 8000)}</pre>
                      </div>
                    </div>
                  </td></tr>
                ) : null}
              </React.Fragment>
            ))}
          </tbody>
        </table>
      </div>
      {rows.length === 0 ? <p className="muted small">No matching HAR entries.</p> : null}

      <h3>WebSockets</h3>
      {websockets.length === 0 ? <p className="muted small">No websocket frames captured.</p> : websockets.map((ws, i) => (
        <div key={i} className="stack" style={{ gap: 4 }}>
          <div className="mono small" style={{ overflowWrap: "anywhere" }}>{ws.url || "(unknown)"} · {(ws.frames || []).length} frame(s)</div>
          <div className="table-wrap">
            <table>
              <thead><tr><th>Dir</th><th>Opcode</th><th>At</th><th>Payload</th></tr></thead>
              <tbody>
                {(ws.frames || []).slice(0, 100).map((f, j) => (
                  <tr key={j}>
                    <td><Pill tone={f.direction === "sent" ? "warn" : "ok"}>{f.direction || "?"}</Pill></td>
                    <td className="mono small">{f.opcode ?? "?"}</td>
                    <td className="muted small">{f.at || ""}</td>
                    <td className="mono small" style={{ overflowWrap: "anywhere" }}>{String(f.payload || "").slice(0, 2000)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ))}
    </div>
  );
}
