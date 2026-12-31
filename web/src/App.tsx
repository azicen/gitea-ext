import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import {
  Background,
  ConnectionMode,
  Controls,
  MarkerType,
  MiniMap,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  type Edge,
  type NodeMouseHandler,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";

import { IssueDagNode, type FlowNodeData, type IssueFlowNode } from "./DagNode";
import { ContextMenu, type MenuPosition } from "./ContextMenu";
import { layoutDag, NODE_WIDTH, NODE_HEIGHT } from "./layout";
import type { DagGraph, DagNodeData, NodeStatus } from "./types";

const nodeTypes = { issueNode: IssueDagNode };

function collectRelated(selectedNum: number, nodes: DagNodeData[]): Set<number> {
  const byNum = new Map<number, DagNodeData>();
  for (const n of nodes) byNum.set(n.number, n);

  const related = new Set<number>([selectedNum]);

  // Walk upstream (depends_on)
  const upStack = [selectedNum];
  while (upStack.length > 0) {
    const cur = upStack.pop()!;
    const node = byNum.get(cur);
    if (!node) continue;
    for (const dep of node.depends_on) {
      if (!related.has(dep)) {
        related.add(dep);
        upStack.push(dep);
      }
    }
  }

  // Walk downstream (blocks)
  const downStack = [selectedNum];
  while (downStack.length > 0) {
    const cur = downStack.pop()!;
    const node = byNum.get(cur);
    if (!node) continue;
    for (const nxt of node.blocks) {
      if (!related.has(nxt)) {
        related.add(nxt);
        downStack.push(nxt);
      }
    }
  }

  return related;
}

function readInitialParams() {
  const sp = new URLSearchParams(window.location.search);
  return {
    owner: sp.get("owner")?.trim() || "",
    repo: sp.get("repo")?.trim() || "",
    project: sp.get("project")?.trim() || "",
  };
}

export function App() {
  return <ReactFlowProvider><DagCanvas /></ReactFlowProvider>;
}

function DagCanvas() {
  const { setCenter, getZoom, fitView } = useReactFlow<IssueFlowNode>();
  const [menu, setMenu] = useState<MenuPosition | null>(null);
  const closeMenu = useCallback(() => setMenu(null), []);
  const [pendingFocus, setPendingFocus] = useState<number | null>(null);
  const [toast, setToast] = useState<{ message: string } | null>(null);

  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(() => setToast(null), 2000);
    return () => window.clearTimeout(timer);
  }, [toast]);

  const initial = useMemo(readInitialParams, []);
  const [owner, setOwner] = useState(initial.owner);
  const [repo, setRepo] = useState(initial.repo);
  const [project, setProject] = useState(initial.project);

  const [draftOwner, setDraftOwner] = useState(initial.owner);
  const [draftRepo, setDraftRepo] = useState(initial.repo);
  const [draftProject, setDraftProject] = useState(initial.project);

  const [graph, setGraph] = useState<DagGraph | null>(null);
  const connectionStart = useRef<{ nodeId: string; handleType: "source" | "target" | null } | null>(null);
  const didConnect = useRef(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [milestoneFilter, setMilestoneFilter] = useState("");
  const [statusFilter, setStatusFilter] = useState<NodeStatus | "">("");
  const [selectedNum, setSelectedNum] = useState<number | null>(null);
  const [theme, setTheme] = useState<"light" | "dark">(() =>
    window.matchMedia?.("(prefers-color-scheme: dark)").matches ? "dark" : "light"
  );

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
  }, [theme]);

  const fetchGraph = useCallback(
    async (o: string, r: string, p: string, refresh = false) => {
      if (!o || !r) return;
      setLoading(true);
      setError(null);
      try {
        const sp = new URLSearchParams({ owner: o, repo: r });
        if (p) sp.set("project", p);
        if (refresh) sp.set("refresh", "1");
        const res = await fetch(`./api/v1/dag?${sp.toString()}`, {
          credentials: "same-origin",
        });
        const data = await res.json();
        if (!res.ok) {
          throw new Error(data?.error || `HTTP ${res.status}`);
        }
        setMenu(null);
        setGraph(data as DagGraph);
        setSelectedNum(null);
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      } finally {
        setLoading(false);
      }
    },
    []
  );

  useEffect(() => {
    if (owner && repo) {
      void fetchGraph(owner, repo, project, false);
    }
  }, [owner, repo, project, fetchGraph]);

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    const o = draftOwner.trim();
    const r = draftRepo.trim();
    const p = draftProject.trim();
    if (!o || !r) return;

    const sp = new URLSearchParams(window.location.search);
    sp.set("owner", o);
    sp.set("repo", r);
    if (p) sp.set("project", p);
    else sp.delete("project");
    window.history.replaceState(null, "", `?${sp.toString()}`);

    setOwner(o);
    setRepo(r);
    setProject(p);
  };

  const openIssue = useCallback((url: string) => {
    if (!url) return;
    window.open(url, "_blank", "noopener,noreferrer");
  }, []);

  const { flowNodes, flowEdges } = useMemo(() => {
    if (!graph) return { flowNodes: [] as IssueFlowNode[], flowEdges: [] as Edge[] };

    const visibleIssues = graph.nodes.filter((n) => {
      if (milestoneFilter && n.milestone !== milestoneFilter) return false;
      if (statusFilter && n.status !== statusFilter) return false;
      return true;
    });
    const visibleSet = new Set(visibleIssues.map((n) => n.number));
    const relatedSet =
      selectedNum !== null && visibleSet.has(selectedNum)
        ? collectRelated(selectedNum, graph.nodes)
        : null;

    const rawNodes: IssueFlowNode[] = visibleIssues.map((issue) => ({
      id: String(issue.number),
      type: "issueNode",
      position: { x: 0, y: 0 },
      width: NODE_WIDTH,
      height: NODE_HEIGHT,
      data: {
        issue,
        dimmed: relatedSet !== null && !relatedSet.has(issue.number),
        highlighted: selectedNum === issue.number,
        onOpen: openIssue,
      },
    }));

    const rawEdges: Edge[] = graph.edges
      .filter((e) => visibleSet.has(e.source) && visibleSet.has(e.target))
      .map((e) => {
        const isActive =
          relatedSet !== null && relatedSet.has(e.source) && relatedSet.has(e.target);
        const color = isActive ? "var(--edge-active)" : "var(--edge)";
        return {
          id: e.id,
          source: String(e.source),
          target: String(e.target),
          type: "smoothstep",
          animated: isActive,
          style: {
            stroke: color,
            strokeWidth: isActive ? 2.4 : 1.5,
            opacity: relatedSet !== null && !isActive ? 0.2 : 1,
          },
          markerEnd: {
            type: MarkerType.ArrowClosed,
            color,
            width: 16,
            height: 16,
          },
        };
      });

    const laid = layoutDag(rawNodes, rawEdges, "LR");
    return { flowNodes: laid.nodes, flowEdges: laid.edges };
  }, [graph, milestoneFilter, statusFilter, selectedNum, openIssue]);

  const focusIssue = (issue: DagNodeData) => {
    if (milestoneFilter && milestoneFilter !== issue.milestone) setMilestoneFilter("");
    if (statusFilter && statusFilter !== issue.status) setStatusFilter("");
    setSelectedNum(issue.number);
    setPendingFocus(issue.number);
  };

  // Resolve the position after any filter changes have triggered a new layout.
  useEffect(() => {
    if (pendingFocus === null) return;
    const node = flowNodes.find((n) => n.data.issue.number === pendingFocus);
    setPendingFocus(null);
    if (!node) return;
    const { x, y } = node.position;
    void setCenter(x + NODE_WIDTH / 2, y + NODE_HEIGHT / 2, {
      zoom: Math.max(getZoom(), 0.9), duration: 350,
    });
  }, [pendingFocus, flowNodes, getZoom, setCenter]);

  const fitCanvas = () => void fitView({ padding: 0.18, duration: 300 });

  const showMenu = (event: Pick<MouseEvent, "preventDefault" | "clientX" | "clientY">, issue?: DagNodeData) => {
    event.preventDefault();
    setMenu({ x: event.clientX, y: event.clientY, issue });
  };

  const onNodeClick: NodeMouseHandler<IssueFlowNode> = (_evt, node) => {
    const num = node.data.issue.number;
    setSelectedNum((prev) => (prev === num ? null : num));
  };

  const onNodeDoubleClick: NodeMouseHandler<IssueFlowNode> = (_evt, node) => {
    openIssue(node.data.issue.html_url);
  };

  const pct =
    graph && graph.summary.total > 0
      ? Math.round((graph.summary.done / graph.summary.total) * 100)
      : 0;

  return (
    <div className="app">
      <header className="toolbar">
        <div className="toolbar-group">
          <form className="repo-form" onSubmit={handleSubmit}>
            <input
              className="repo-input"
              placeholder="owner"
              value={draftOwner}
              onChange={(e) => setDraftOwner(e.target.value)}
            />
            <span>/</span>
            <input
              className="repo-input"
              placeholder="repo"
              value={draftRepo}
              onChange={(e) => setDraftRepo(e.target.value)}
            />
            <input
              className="repo-input repo-input-sm"
              placeholder="看板ID"
              value={draftProject}
              onChange={(e) => setDraftProject(e.target.value)}
            />
            <button type="submit" className="btn btn-primary">
              加载
            </button>
          </form>
        </div>

        <div className="toolbar-group">
          <select
            className="select"
            value={milestoneFilter}
            onChange={(e) => setMilestoneFilter(e.target.value)}
          >
            <option value="">全部里程碑</option>
            {(graph?.milestones ?? []).map((ms) => (
              <option key={ms} value={ms}>
                {ms}
              </option>
            ))}
          </select>

          <button
            type="button"
            className={`btn ${statusFilter === "ready" ? "btn-active" : ""}`}
            onClick={() =>
              setStatusFilter((prev) => (prev === "ready" ? "" : "ready"))
            }
          >
            仅看 Ready
          </button>

          <button
            type="button"
            className="btn"
            disabled={!owner || !repo || loading}
            onClick={() => void fetchGraph(owner, repo, project, true)}
          >
            {loading ? "加载中..." : "刷新"}
          </button>

          <button
            type="button"
            className="btn"
            title="切换浅色/深色主题"
            onClick={() => setTheme((t) => (t === "light" ? "dark" : "light"))}
          >
            {theme === "light" ? "深色" : "浅色"}
          </button>
        </div>
      </header>

      {graph && (
        <div className="stats-bar">
          <span
            className={`stat-pill ${statusFilter === "" ? "is-selected" : ""}`}
            onClick={() => setStatusFilter("")}
          >
            总计 <strong>{graph.summary.total}</strong>
          </span>
          {(
            [
              ["done", "已完成", graph.summary.done],
              ["doing", "进行中", graph.summary.doing],
              ["ready", "可执行", graph.summary.ready],
              ["blocked", "阻塞", graph.summary.blocked],
              ["todo", "待办", graph.summary.todo],
            ] as const
          ).map(([key, label, count]) => (
            <span
              key={key}
              className={`stat-pill ${statusFilter === key ? "is-selected" : ""}`}
              onClick={() =>
                setStatusFilter((prev) => (prev === key ? "" : key))
              }
            >
              <span className={`dot dot-${key}`} />
              {label} <strong>{count}</strong>
            </span>
          ))}

          <div className="progress-wrap">
            <div className="progress-track">
              <div className="progress-fill" style={{ width: `${pct}%` }} />
            </div>
            <span>
              {graph.summary.done}/{graph.summary.total} ({pct}%)
            </span>
          </div>
        </div>
      )}

      {error && <div className="banner banner-error">加载失败：{error}</div>}
      {graph?.has_cycle && (
        <div className="banner banner-warn">
          检测到循环依赖节点：{graph.cycle_nodes?.map((n) => `#${n}`).join(", ")}
        </div>
      )}

      <main className="canvas-wrap">
        {!owner || !repo ? (
          <div className="empty-state">
            <div>请输入 Gitea 仓库的 owner / repo（可选填写 Project 看板 ID）</div>
            <div>或通过 URL 参数访问：?owner=alice&amp;repo=demo&amp;project=1</div>
          </div>
        ) : flowNodes.length === 0 && !loading ? (
          <div className="empty-state" onContextMenu={(event) => showMenu(event)}>
            <div>当前筛选条件下没有可显示的 Issue 节点。</div>
          </div>
        ) : (
          <ReactFlow
            connectionMode={ConnectionMode.Loose}
            onConnectStart={(_evt, { nodeId, handleType }) => {
              connectionStart.current = nodeId ? { nodeId, handleType } : null;
              didConnect.current = false;
            }}
            onConnect={() => { didConnect.current = true; }}
            onConnectEnd={(event, connectionState) => {
              const start = connectionStart.current;
              const connected = didConnect.current;
              connectionStart.current = null;
              didConnect.current = false;
              if (!start?.handleType || connected || connectionState?.isValid) return;
              const touch = "changedTouches" in event && event.changedTouches[0];
              const target = touch ? document.elementFromPoint(touch.clientX, touch.clientY) : event.target;
              if (!(target instanceof Element) || target.closest(".react-flow__node, .react-flow__handle")) return;
              if (!graph?.public_url) {
                setToast({ message: "缺少 Gitea 地址，无法打开新建页" });
                return;
              }
              const issueNum = Number(start.nodeId);
              if (!Number.isSafeInteger(issueNum) || issueNum <= 0) return;
              const base = graph.public_url.replace(/\/$/, "");
              const path = `${base}/${encodeURIComponent(graph.owner)}/${encodeURIComponent(graph.repo)}/issues/new`;
              const downstream = start.handleType === "source";
              const query = new URLSearchParams();
              query.set(downstream ? "ext_blocked_by" : "ext_blocking", String(issueNum));
              if (graph.project > 0) query.set("ext_project", String(graph.project));
              window.open(`${path}?${query}`, "_blank", "noopener,noreferrer");
              setToast({ message: downstream
                ? `已打开新建下游任务页（保存后自动绑定前置 #${issueNum}）`
                : `已打开新建前置任务页（保存后将自动阻塞 #${issueNum}）` });
            }}
            nodes={flowNodes}
            edges={flowEdges}
            nodeTypes={nodeTypes}
            fitView
            fitViewOptions={{ padding: 0.18 }}
            minZoom={0.2}
            maxZoom={1.6}
            onNodeClick={onNodeClick}
            onNodeDoubleClick={onNodeDoubleClick}
            onNodeContextMenu={(event, node) => showMenu(event, node.data.issue)}
            onPaneContextMenu={(event) => showMenu(event)}
            onMoveStart={closeMenu}
            onPaneClick={() => {
              closeMenu();
              setSelectedNum(null);
            }}
            proOptions={{ hideAttribution: true }}
          >
            <Background gap={18} size={1} color="var(--border)" />
            <Controls showInteractive={false} />
            <MiniMap
              pannable
              zoomable
              nodeStrokeWidth={2}
              nodeColor={(n) => {
                const s = (n.data as FlowNodeData)?.issue?.status;
                if (s === "done") return "#1a7f37";
                if (s === "doing") return "#0969da";
                if (s === "ready") return "#0d9488";
                if (s === "blocked") return "#cf222e";
                return "#8c959f";
              }}
              maskColor="rgba(128, 128, 128, 0.18)"
            />
          </ReactFlow>
        )}
      </main>
      {menu && (
        <ContextMenu
          position={menu}
          graph={graph}
          close={closeMenu}
          openIssue={openIssue}
          focusIssue={focusIssue}
          fitCanvas={fitCanvas}
          filterMilestone={(name) => {
            setMilestoneFilter(name);
            requestAnimationFrame(fitCanvas);
          }}
          reset={() => {
            setSelectedNum(null);
            setMilestoneFilter("");
            setStatusFilter("");
            requestAnimationFrame(fitCanvas);
          }}
          refresh={() => void fetchGraph(owner, repo, project, true)}
          notify={(message) => setToast({ message })}
        />
      )}
      {toast && <div className="dag-toast" role="status">{toast.message}</div>}
    </div>
  );
}
