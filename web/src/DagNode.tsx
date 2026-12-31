import { Handle, Position, type NodeProps, type Node } from "@xyflow/react";
import type { DagNodeData, NodeStatus } from "./types";

export interface FlowNodeData extends Record<string, unknown> {
  issue: DagNodeData;
  dimmed: boolean;
  highlighted: boolean;
  onOpen: (url: string) => void;
}

export type IssueFlowNode = Node<FlowNodeData, "issueNode">;

const STATUS_META: Record<NodeStatus, { label: string }> = {
  done: { label: "已完成" },
  doing: { label: "进行中" },
  ready: { label: "可执行" },
  blocked: { label: "阻塞" },
  todo: { label: "待办" },
};

export function IssueDagNode({ data }: NodeProps<IssueFlowNode>) {
  const { issue, dimmed, highlighted, onOpen } = data;
  const meta = STATUS_META[issue.status];
  const cls = [
    "dag-node",
    `status-${issue.status}`,
    dimmed ? "is-dimmed" : "",
    highlighted ? "is-highlighted" : "",
    issue.external ? "is-external" : "",
    issue.in_cycle ? "is-cycle" : "",
  ]
    .filter(Boolean)
    .join(" ");

  return (
    <div className={cls} title={issue.title}>
      <Handle type="target" position={Position.Left} className="dag-handle" title="拖到空白处新建前置任务" />
      <div className="dag-node-header">
        <span className="dag-node-num">#{issue.number}</span>
        <span className={`dag-badge badge-${issue.status}`}>{meta.label}</span>
        <button
          type="button"
          className="dag-open-btn"
          title="在 Gitea 中打开 Issue"
          onClick={(e) => {
            e.stopPropagation();
            onOpen(issue.html_url);
          }}
        >
          ↗
        </button>
      </div>
      <div className="dag-node-title">{issue.title}</div>
      <div className="dag-node-meta">
        {issue.external && <span className="dag-chip external-label" title={issue.project_title}>
          外部{issue.project_title && ` · ${issue.project_title}`}
        </span>}
        {issue.milestone ? (
          <span className="dag-chip" title={issue.milestone}>
            {issue.milestone}
          </span>
        ) : (
          <span className="dag-chip dag-chip-muted">无里程碑</span>
        )}
        {issue.column && (
          <span className="dag-chip dag-chip-col" title={`看板列: ${issue.column}`}>
            {issue.column}
          </span>
        )}
      </div>
      <Handle type="source" position={Position.Right} className="dag-handle" title="拖到空白处新建下游任务" />
    </div>
  );
}
