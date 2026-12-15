"use client";

import React, { useRef, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import type { Evidence, EvidenceAnnotation } from "@/lib/types";
import { Button, ErrorBox } from "./ui";

const COLORS: Array<{ id: string; label: string }> = [
  { id: "red", label: "Red" },
  { id: "amber", label: "Amber" },
  { id: "cyan", label: "Cyan" },
  { id: "green", label: "Green" },
  { id: "blue", label: "Blue" },
];

export default function ScreenshotAnnotator({
  evidenceId, src, initial, canEdit, onSaved,
}: {
  evidenceId: string;
  src: string;
  initial?: EvidenceAnnotation[];
  canEdit: boolean;
  onSaved?: (ev: Evidence) => void;
}) {
  const [anns, setAnns] = useState<EvidenceAnnotation[]>(initial || []);
  const [label, setLabel] = useState("");
  const [color, setColor] = useState("red");
  const [start, setStart] = useState<{ x: number; y: number } | null>(null);
  const [temp, setTemp] = useState<EvidenceAnnotation | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const imgRef = useRef<HTMLImageElement>(null);

  const point = (e: React.PointerEvent) => {
    const r = imgRef.current?.getBoundingClientRect();
    if (!r) return { x: 0, y: 0 };
    return {
      x: Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)),
      y: Math.min(1, Math.max(0, (e.clientY - r.top) / r.height)),
    };
  };

  const down = (e: React.PointerEvent) => {
    if (!canEdit) return;
    const p = point(e);
    setStart(p);
    setTemp({ x: p.x, y: p.y, w: 0, h: 0, label: label.trim() || String(anns.length + 1), color });
    setNotice("");
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
  };
  const move = (e: React.PointerEvent) => {
    if (!start) return;
    const p = point(e);
    setTemp({
      x: Math.min(start.x, p.x), y: Math.min(start.y, p.y),
      w: Math.abs(p.x - start.x), h: Math.abs(p.y - start.y),
      label: temp?.label || label.trim() || String(anns.length + 1), color,
    });
  };
  const up = () => {
    if (!start) return;
    if (temp && temp.w > 0.015 && temp.h > 0.015) {
      setAnns(a => [...a, temp]);
      setLabel("");
    }
    setStart(null); setTemp(null);
  };

  const save = async () => {
    setSaving(true); setError(""); setNotice("");
    try {
      const ev = await api<Evidence>(`/api/evidence/${evidenceId}/annotations`, jsonInit("PATCH", { annotations: anns }));
      setAnns(ev.annotations || []);
      setNotice(`Saved ${anns.length} annotation(s). The HTML/PDF report will include them.`);
      onSaved?.(ev);
    } catch (e) { setError(errMessage(e)); }
    finally { setSaving(false); }
  };

  const box = temp || null;
  return (
    <div className="stack" style={{ gap: 8 }}>
      <div className="row" style={{ gap: 8, flexWrap: "wrap" }}>
        <span className="pill pill-info">SCREENSHOT</span>
        {canEdit ? (
          <>
            <input value={label} onChange={e => setLabel(e.target.value)} placeholder="Annotation label (optional)" style={{ width: 240 }} />
            <select value={color} onChange={e => setColor(e.target.value)} aria-label="Annotation color">
              {COLORS.map(c => <option key={c.id} value={c.id}>{c.label}</option>)}
            </select>
            <Button variant="ghost" className="btn-sm" onClick={() => { setAnns([]); setNotice(""); }} disabled={saving || anns.length === 0}>Clear</Button>
            <Button className="btn-sm" onClick={save} disabled={saving}>{saving ? "Saving…" : "Save annotations"}</Button>
            <span className="muted small">Drag a box on the screenshot to annotate the proof.</span>
          </>
        ) : <span className="muted small">Read-only screenshot</span>}
      </div>
      {notice ? <div className="notice">{notice}</div> : null}
      {error ? <ErrorBox message={error} /> : null}
      <div className="shot-annotator">
        <img ref={imgRef} src={src} alt="PoC screenshot" draggable={false} />
        {canEdit ? <div className="shot-draw" onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up} /> : null}
        <div className="shot-anns">
          {[...anns, ...(box ? [box] : [])].map((a, i) => (
            <div key={i} className={`ann-box ann-${a.color || "red"}`}
              style={{ left: `${a.x * 100}%`, top: `${a.y * 100}%`, width: `${a.w * 100}%`, height: `${a.h * 100}%` }}>
              <span>{a.label || i + 1}</span>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
