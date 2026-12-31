import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import type { DagNodeData } from "./types";

export type PortalFlowNode = Node<{
  issue: DagNodeData;
  direction: "up" | "down";
  onJump: (target: DagNodeData) => void;
}, "portalNode">;

export function PortalNode({ data }: NodeProps<PortalFlowNode>) {
  const { issue, direction, onJump } = data;
  const up = direction === "up";
  const count = up ? issue.hidden_upstream : issue.hidden_downstream;
  const board = issue.project_title ? `看板「${issue.project_title}」` : "全仓库";
  const more = count ? ` · 还有 ${count} 个${up ? "上游" : "下游"}` : "";
  return (
    <div className="portal-node">
      <Handle type={up ? "source" : "target"} position={up ? Position.Right : Position.Left} isConnectable={false} />
      <button className="nodrag" title={board + more} onClick={(e) => {
        e.stopPropagation();
        onJump(issue);
      }}>
        {up ? "←" : "→"} <span>{board}</span>{more} ↗
      </button>
    </div>
  );
}
