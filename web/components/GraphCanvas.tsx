"use client";

import dynamic from "next/dynamic";

const GraphCanvas = dynamic(() => import("./GraphView"), {
  ssr: false,
  loading: () => <div className="graph-wrap loading">Loading graph…</div>,
});
export default GraphCanvas;
