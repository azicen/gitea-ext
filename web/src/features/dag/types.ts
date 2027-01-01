export type NodeStatus = "done" | "doing" | "ready" | "blocked" | "todo";

export interface ProjectRef { id: number; title: string }

export interface DagNodeData {
  project_id?: number;
  project_title?: string;
  external?: boolean;
  hidden_upstream?: number;
  hidden_downstream?: number;
  id: number;
  number: number;
  title: string;
  state: string;
  status: NodeStatus;
  html_url: string;
  milestone: string;
  milestone_id?: number;
  column: string;
  labels: string[];
  depends_on: number[];
  blocks: number[];
  in_cycle?: boolean;
  updated_at?: string;
}

export interface DagEdgeData {
  id: string;
  source: number;
  target: number;
}

export interface DagSummary {
  total: number;
  done: number;
  doing: number;
  ready: number;
  blocked: number;
  todo: number;
}

export interface DagGraph {
  owner: string;
  repo: string;
  project: number;
  scope: "repo" | "project";
  external_count: number;
  projects: ProjectRef[];
  public_url: string;
  generated_at: string;
  has_cycle: boolean;
  cycle_nodes?: number[];
  summary: DagSummary;
  milestones: string[];
  nodes: DagNodeData[];
  edges: DagEdgeData[];
}
