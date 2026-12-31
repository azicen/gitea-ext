import dagre from "@dagrejs/dagre";
import type { Edge, Node } from "@xyflow/react";

export const PORTAL_WIDTH = 210;
export const PORTAL_HEIGHT = 48;
export const NODE_WIDTH = 250;
export const NODE_HEIGHT = 96;

export function layoutDag<N extends Node>(
  nodes: N[],
  edges: Edge[],
  direction: "LR" | "TB" = "LR"
): { nodes: N[]; edges: Edge[] } {
  const g = new dagre.graphlib.Graph();
  g.setDefaultEdgeLabel(() => ({}));
  g.setGraph({
    rankdir: direction,
    nodesep: 42,
    ranksep: 88,
    marginx: 32,
    marginy: 32,
  });

  for (const node of nodes) {
    g.setNode(node.id, { width: node.width ?? NODE_WIDTH, height: node.height ?? NODE_HEIGHT });
  }
  for (const edge of edges) {
    g.setEdge(edge.source, edge.target);
  }

  dagre.layout(g);

  const layoutedNodes = nodes.map((node) => {
    const pos = g.node(node.id);
    return {
      ...node,
      position: {
        x: pos.x - pos.width / 2,
        y: pos.y - pos.height / 2,
      },
    };
  });

  return { nodes: layoutedNodes, edges };
}
