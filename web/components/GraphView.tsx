"use client";

import React, { useMemo } from "react";
import {
  ReactFlow, Background, Controls, MiniMap, Handle, Position,
  type Node, type Edge, type NodeProps,
} from "@xyflow/react";
import dagre from "dagre";

export interface GraphSpecNode {
  id: string; label: string; sublabel?: string; kind?: string;
  tested?: boolean; selected?: boolean;
}
export interface GraphSpecEdge { source: string; target: string; label?: string; kind?: string }

interface HackbotData extends Record<string, unknown> {
  label: string; sublabel?: string; kind?: string; tested?: boolean;
}

function HackbotNode({ data }: NodeProps) {
  const d = data as HackbotData;
  return (
    <div className={"graph-node " + (d.kind || "asset") + (d.tested === false ? " untested" : "") + (d.tested === true ? " tested" : "")}>
      <Handle type="target" position={Position.Left} />
      <div className="graph-node-kind">{(d.kind || "asset").toUpperCase()}</div>
      <div className="graph-node-label">{d.label}</div>
      {d.sublabel ? <div className="graph-node-sub">{d.sublabel}</div> : null}
      <Handle type="source" position={Position.Right} />
    </div>
  );
}
const nodeTypes = { hackbot: HackbotNode };

export default function GraphView({
  nodes: specNodes, edges: specEdges, onSelect, height = 540, rankdir = "LR", selectedId,
}: {
  nodes: GraphSpecNode[]; edges: GraphSpecEdge[];
  onSelect?: (id: string) => void; height?: number; rankdir?: "LR" | "TB";
  selectedId?: string;
}) {
  const { nodes, edges } = useMemo(() => {
    const g = new dagre.graphlib.Graph();
    g.setGraph({ rankdir, nodesep: 40, ranksep: 90, marginx: 20, marginy: 20 });
    g.setDefaultEdgeLabel(() => ({}));
    const w = 220, h = 68;
    for (const n of specNodes) g.setNode(n.id, { width: w, height: h });
    for (const e of specEdges) if (g.hasNode(e.source) && g.hasNode(e.target)) g.setEdge(e.source, e.target);
    dagre.layout(g);
    const nodes: Node[] = specNodes.map((n) => {
      const p = g.node(n.id) || { x: 0, y: 0 };
      return {
        id: n.id, type: "hackbot", position: { x: p.x - w / 2, y: p.y - h / 2 },
        data: { label: n.label, sublabel: n.sublabel, kind: n.kind, tested: n.tested },
        selected: n.id === selectedId,
        style: { width: w },
      };
    });
    const edges: Edge[] = specEdges
      .filter(e => g.hasNode(e.source) && g.hasNode(e.target))
      .map((e, i) => ({
        id: `${e.source}-${e.target}-${i}`,
        source: e.source, target: e.target,
        label: e.label, animated: e.kind === "spawns" || e.kind === "yields",
        style: { stroke: "var(--graph-edge)" },
        labelStyle: { fill: "var(--graph-edge-label)", fontSize: 10 },
      }));
    return { nodes, edges };
  }, [specNodes, specEdges, rankdir, selectedId]);

  return (
    <div className="graph-wrap" style={{ height }}>
      <ReactFlow nodes={nodes} edges={edges} nodeTypes={nodeTypes}
        fitView fitViewOptions={{ padding: 0.2 }} minZoom={0.2} maxZoom={2}
        onNodeClick={(_, node) => onSelect?.(node.id)}
        proOptions={{ hideAttribution: true }} nodesDraggable>
        <Background color="var(--graph-edge)" gap={24} />
        <Controls showInteractive={false} />
        <MiniMap pannable zoomable nodeColor={(n) => {
          const d = n.data as HackbotData;
          return d.tested === false ? "var(--graph-node-untested)" : "var(--graph-node-tested)";
        }} maskColor="var(--graph-mask)" />
      </ReactFlow>
    </div>
  );
}
