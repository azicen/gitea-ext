import { apiRequest } from "../../api/client";
import { Failure, type Jump } from "../shared";
import { IssueDrawer } from "./IssueDrawer";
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
import { PortalNode, type PortalFlowNode } from "./PortalNode";
import { layoutDag, PORTAL_WIDTH, PORTAL_HEIGHT, NODE_WIDTH, NODE_HEIGHT } from "./layout";
import type { DagGraph, DagNodeData, NodeStatus } from "./types";

type FlowNode = IssueFlowNode | PortalFlowNode;
const nodeTypes = { portalNode: PortalNode, issueNode: IssueDagNode };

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

function sameOriginParent() {
  try { return window.parent.location.origin === window.location.origin; }
  catch { return false; }
}

function readInitialParams() {
  const sp = new URLSearchParams(window.location.search);
  const focus = Number(sp.get("focus"));
  return {
    scope: sp.get("scope") === "project" && Number(sp.get("project")) > 0 ? "project" as const : "repo" as const,
    focus: Number.isSafeInteger(focus) && focus > 0 && /^\d+$/.test(sp.get("focus") ?? "") ? focus : null,
    owner: sp.get("owner")?.trim() || "",
    repo: sp.get("repo")?.trim() || "",
    project: sp.get("project")?.trim() || "",
  };
}

type DagProps = { focusIssue?: number; onJumpTab: Jump; onLocation: () => void };
export function DagView(props: DagProps) {
  return <ReactFlowProvider><DagCanvas {...props} /></ReactFlowProvider>;
}

function DagCanvas({focusIssue: requested, onJumpTab, onLocation}: DagProps) {
  const [drawer,setDrawer] = useState<DagNodeData|null>(null);
  const { setCenter, getZoom, fitView } = useReactFlow<FlowNode>();
  const [menu, setMenu] = useState<MenuPosition | null>(null);
  const closeMenu = useCallback(() => setMenu(null), []);

  const [toast, setToast] = useState<{ message: string } | null>(null);

  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(() => setToast(null), 2000);
    return () => window.clearTimeout(timer);
  }, [toast]);

  const initial = useMemo(readInitialParams, []);
  const isEmbedded = useMemo(() => {
    try {
      if (window.parent !== window) return true;
    } catch {
      return true;
    }
    return new URLSearchParams(window.location.search).get("embed") === "1";
  }, []);
  const [pendingFocus, setPendingFocus] = useState(requested ?? initial.focus);
  useEffect(() => {
    if (requested) setPendingFocus(requested);
  }, [requested]);
  const [scope, setScope] = useState(initial.scope);
  const [sidebarOpen, setSidebarOpen] = useState(() => !window.matchMedia("(max-width: 800px)").matches);
  const [showExternal, setShowExternal] = useState(true);
  const sequence = useRef(0);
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
      const request = ++sequence.current;
      if (!refresh) setGraph(null);
      setLoading(true);
      setError(null);
      try {
        const sp = new URLSearchParams({ owner: o, repo: r, scope });
        if (p) sp.set("project", p);
        if (refresh) sp.set("refresh", "1");
        const data = await apiRequest<DagGraph>("api/v1/dag?" + sp);
        if (request !== sequence.current) return;
        setMenu(null);
        setDrawer(null);
        setGraph(data);
        setSelectedNum(null);
      } catch (err) {
        if (request !== sequence.current) return;
        setError(err instanceof Error ? err.message : String(err));
      } finally {
        if (request === sequence.current) setLoading(false);
      }
    },
    [scope]
  );

  useEffect(() => {
    if (owner && repo) {
      void fetchGraph(owner, repo, project, false);
    }
  }, [owner, repo, project, fetchGraph]);

  const restoreLocation = useCallback(() => {
    const next = readInitialParams();
    setOwner(next.owner);
    setDraftOwner(next.owner);
    setRepo(next.repo);
    setDraftRepo(next.repo);
    setProject(next.project);
    setDraftProject(next.project);
    setScope(next.scope);
    setPendingFocus(next.focus);
    setSelectedNum(null);
    setMilestoneFilter("");
    setStatusFilter("");
    setShowExternal(true);
  }, []);

  useEffect(() => {
    window.addEventListener("popstate", restoreLocation);
    return () => window.removeEventListener("popstate", restoreLocation);
  }, [restoreLocation]);

  const navigateToIssue = useCallback((target: DagNodeData) => {
    const project = target.project_id || 0;
    const scope = project > 0 ? "project" : "repo";
    const focus = target.number;
    if (window.parent !== window && sameOriginParent()) {
      window.parent.postMessage({ type: "gitea-ext:navigate", owner, repo, project, scope, focus }, window.location.origin);
      return;
    }
    const sp = new URLSearchParams({ owner, repo, scope, focus: String(focus) });
    if (project) sp.set("project", String(project));
    window.history.pushState(null, "", `?${sp}`);
    restoreLocation();
  }, [owner, repo, restoreLocation]);

  const changeScope = (value: DagGraph["scope"]) => {
    const sp = new URLSearchParams(window.location.search);
    sp.set("scope", value);
    sp.delete("focus");
    window.history.pushState(null, "", `?${sp}`);
    restoreLocation();
  };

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
    sp.delete("focus");
    if (!p) sp.set("scope", "repo");
    window.history.replaceState(null, "", `?${sp.toString()}`);
    onLocation();

    restoreLocation();
  };

  const openIssue = useCallback((url: string) => {
    if (!url) return;
    window.open(url, "_blank", "noopener,noreferrer");
  }, []);

  const { flowNodes, flowEdges } = useMemo(() => {
    if (!graph) return { flowNodes: [] as FlowNode[], flowEdges: [] as Edge[] };

    const visibleIssues = graph.nodes.filter((n) => {
      if (n.external && !showExternal) return false;
      if (milestoneFilter && n.milestone !== milestoneFilter) return false;
      if (statusFilter && n.status !== statusFilter) return false;
      return true;
    });
    const visibleSet = new Set(visibleIssues.map((n) => n.number));
    const local = new Set(visibleIssues.filter(n => !n.external).map(n => n.number));
    const relatedSet =
      selectedNum !== null && visibleSet.has(selectedNum)
        ? collectRelated(selectedNum, graph.nodes)
        : null;

    const rawNodes: FlowNode[] = visibleIssues.map((issue) => ({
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
            strokeDasharray: !local.has(e.source) || !local.has(e.target) ? "6 4" : undefined,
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

    if (graph.scope === "project" && showExternal) {
      for (const issue of visibleIssues) {
        if (!issue.external) continue;
        for (const direction of ["up", "down"] as const) {
          const up = direction === "up";
          const neighbors = up ? issue.blocks : issue.depends_on;
          const hidden = up ? issue.hidden_upstream : issue.hidden_downstream;
          if (!neighbors.some(n => local.has(n)) || !(issue.project_id || hidden)) continue;
          const id = `portal-${direction}-${issue.number}`;
          const num = String(issue.number);
          rawNodes.push({
            id, type: "portalNode", position: { x: 0, y: 0 },
            width: PORTAL_WIDTH, height: PORTAL_HEIGHT, selectable: false,
            data: { issue, direction, onJump: navigateToIssue },
          });
          rawEdges.push({
            id: `edge-${id}`, source: up ? id : num, target: up ? num : id,
            type: "smoothstep", style: { stroke: "var(--accent)", strokeDasharray: "6 4" },
          });
        }
      }
    }
    const laid = layoutDag(rawNodes, rawEdges, "LR");
    return { flowNodes: laid.nodes, flowEdges: laid.edges };
  }, [graph, milestoneFilter, statusFilter, selectedNum, openIssue, showExternal, navigateToIssue]);

  const focusIssue = (issue: DagNodeData) => {
    if (issue.external) setShowExternal(true);
    if (milestoneFilter && milestoneFilter !== issue.milestone) setMilestoneFilter("");
    if (statusFilter && statusFilter !== issue.status) setStatusFilter("");
    setSelectedNum(issue.number);
    setPendingFocus(issue.number);
  };

  const fittedGraph = useRef<DagGraph | null>(null);
  useEffect(() => {
    if (!graph || fittedGraph.current === graph || !flowNodes.length) return;
    const frame = requestAnimationFrame(() => {
      fittedGraph.current = graph;
      if (!flowNodes.some(n => n.id === String(pendingFocus))) {
        void fitView({ padding: 0.18 });
      }
    });
    return () => cancelAnimationFrame(frame);
  }, [graph, flowNodes, pendingFocus, fitView]);

  // Resolve the position after any filter changes have triggered a new layout.
  useEffect(() => {
    if (pendingFocus === null || !graph || graph.scope !== scope || (project && graph.project !== Number(project))) return;
    const node = flowNodes.find((n) => n.id === String(pendingFocus));
    if (!node) { setPendingFocus(null); return; }
    const frame = requestAnimationFrame(() => {
      setSelectedNum(pendingFocus);
      setPendingFocus(null);
      const { x, y } = node.position;
      void setCenter(x + NODE_WIDTH / 2, y + NODE_HEIGHT / 2, {
        zoom: Math.max(getZoom(), 0.9), duration: 350,
      });
    });
    return () => cancelAnimationFrame(frame);
  }, [graph, scope, project, pendingFocus, flowNodes, getZoom, setCenter]);

  const fitCanvas = () => void fitView({ padding: 0.18, duration: 300 });

  const showMenu = (event: Pick<MouseEvent, "preventDefault" | "clientX" | "clientY">, issue?: DagNodeData) => {
    event.preventDefault();
    setMenu({ x: event.clientX, y: event.clientY, issue });
  };

  const onNodeClick: NodeMouseHandler<FlowNode> = (_evt, node) => {
    const num = node.data.issue.number;
    setSelectedNum((prev) => (prev === num ? null : num));
  };

  const onNodeDoubleClick: NodeMouseHandler<FlowNode> = (_evt, node) => {
    openIssue(node.data.issue.html_url);
  };

  const pct =
    graph && graph.summary.total > 0
      ? Math.round((graph.summary.done / graph.summary.total) * 100)
      : 0;

  return (
    <div className="app">
      <div className="dag-layout">
        <div className="dag-main">
          {error && <div className="banner banner-error"><Failure error={error}/></div>}
          {graph?.has_cycle && (
            <div className="banner banner-warn">
              检测到循环依赖节点：{graph.cycle_nodes?.map((n) => `#${n}`).join(", ")}
            </div>
          )}

          <main className="canvas">
            {!owner || !repo ? (
              <div className="empty-state">
                <div>请输入仓库的 owner / repo（可选填写 Project 看板 ID）</div>
                <div>或通过 URL 参数访问：?owner=&lt;owner&gt;&amp;repo=&lt;repo&gt;&amp;project=1</div>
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
                    setToast({ message: "缺少仓库地址，无法打开新建页" });
                    return;
                  }
                  const issueNum = Number(start.nodeId);
                  if (!Number.isSafeInteger(issueNum) || issueNum <= 0) return;
                  const base = graph.public_url.replace(/\/$/, "");
                  const path = `${base}/${encodeURIComponent(graph.owner)}/${encodeURIComponent(graph.repo)}/issues/new`;
                  const downstream = start.handleType === "source";
                  const query = new URLSearchParams();
                  query.set(downstream ? "ext_blocked_by" : "ext_blocking", String(issueNum));
                  if (graph.project > 0) {
                    query.set("project", String(graph.project));
                    query.set("ext_project", String(graph.project));
                  }
                  const milestone = graph.nodes.find((issue) => issue.number === issueNum)?.milestone?.trim();
                  if (milestone) query.set("ext_milestone", milestone);
                  window.open(`${path}?${query}`, "_blank", "noopener,noreferrer");
                  setToast({ message: downstream
                    ? `已打开新建下游任务页（保存后自动绑定前置 #${issueNum}）`
                    : `已打开新建前置任务页（保存后将自动阻塞 #${issueNum}）` });
                }}
                nodes={flowNodes}
                edges={flowEdges}
                nodeTypes={nodeTypes}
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
            {!sidebarOpen && (
              <button className="btn dag-expand" onClick={() => setSidebarOpen(true)}>展开面板</button>
            )}
          </main>
        </div>
        {sidebarOpen && (
          <aside className="dag-sidebar">
            <div className="dag-heading">
              <strong>视图控制</strong>
              <button className="btn" onClick={() => setSidebarOpen(false)}>收起</button>
            </div>
            {!isEmbedded && (
              <form className="repo-form" onSubmit={handleSubmit}>
                <input
                  className="repo-input"
                  placeholder="owner"
                  value={draftOwner}
                  onChange={(e) => setDraftOwner(e.target.value)}
                />
                <input
                  className="repo-input"
                  placeholder="repo"
                  value={draftRepo}
                  onChange={(e) => setDraftRepo(e.target.value)}
                />
                <input
                  className="repo-input"
                  placeholder="看板ID"
                  value={draftProject}
                  onChange={(e) => setDraftProject(e.target.value)}
                />
                <button type="submit" className="btn btn-primary">
                  加载
                </button>
              </form>
            )}
            <section>
              <h3>视图范围</h3>
              <div className="scope-switch">
                <button className="btn" aria-pressed={scope === "repo"} onClick={() => changeScope("repo")}>全仓库</button>
                <button className="btn" aria-pressed={scope === "project"} disabled={!(Number(project) > 0)}
                  onClick={() => changeScope("project")}>仅当前看板</button>
              </div>
            </section>
            {graph && (
              <>
                <section>
                  <h3>完成进度</h3>
                  <div className="progress-wrap">
                    <div className="progress-track">
                      <div className="progress-fill" style={{ width: `${pct}%` }} />
                    </div>
                    <span>
                      {graph.summary.done}/{graph.summary.total} ({pct}%)
                    </span>
                  </div>
                </section>
                <section>
                  <h3>状态筛选</h3>
                  {([
                    ["", "总计", graph.summary.total],
                    ["done", "已完成", graph.summary.done],
                    ["doing", "进行中", graph.summary.doing],
                    ["ready", "可执行", graph.summary.ready],
                    ["blocked", "阻塞", graph.summary.blocked],
                    ["todo", "待办", graph.summary.todo],
                  ] as const).map(([key, label, count]) => (
                    <button
                      key={key}
                      className="stat-pill"
                      aria-pressed={statusFilter === key}
                      onClick={() => setStatusFilter(prev => prev === key ? "" : key)}
                    >
                      <span className={`dot dot-${key || "total"}`} />
                      {label} <strong>{count}</strong>
                    </button>
                  ))}
                </section>
              </>
            )}
            <section>
              <h3>筛选条件</h3>
              <select aria-label="里程碑"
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
              {scope === "project" && graph && graph.external_count > 0 && (
                <label>
                  <input type="checkbox" checked={showExternal}
                    onChange={e => setShowExternal(e.target.checked)} />
                  显示外部依赖 ({graph.external_count})
                </label>
              )}
            </section>
            <div className="dag-actions">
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
          </aside>
        )}
      </div>
      {drawer && <IssueDrawer issue={drawer} owner={owner} repo={repo}
        onClose={() => setDrawer(null)} onJumpTab={onJumpTab} />}
      {menu && (
        <ContextMenu
          showRelated={setDrawer}
          position={menu}
          graph={graph}
          close={closeMenu}
          openIssue={openIssue}
          navigateToIssue={navigateToIssue}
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
