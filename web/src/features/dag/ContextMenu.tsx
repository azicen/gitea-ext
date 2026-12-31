import { useEffect, useLayoutEffect, useRef } from "react";
import type { DagGraph, DagNodeData } from "./types";

export interface MenuPosition {
  x: number;
  y: number;
  issue?: DagNodeData;
}

interface Props {
  position: MenuPosition;
  graph: DagGraph | null;
  close: () => void;
  openIssue: (url: string) => void;
  navigateToIssue: (issue: DagNodeData) => void;
  showRelated: (issue: DagNodeData) => void;
  focusIssue: (issue: DagNodeData) => void;
  fitCanvas: () => void;
  filterMilestone: (name: string) => void;
  reset: () => void;
  refresh: () => void;
  notify: (message: string) => void;
}

async function copyLink(issue: DagNodeData, notify: Props["notify"]) {
  try {
    await navigator.clipboard.writeText(issue.html_url);
  } catch {
    window.prompt("无法自动复制，请手动复制链接", issue.html_url);
    return;
  }
  notify(`已复制 #${issue.number} 链接`);
}

export function ContextMenu({
  position, graph, close, showRelated, openIssue, navigateToIssue, focusIssue, fitCanvas,
  filterMilestone, reset, refresh, notify,
}: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const { issue } = position;

  useLayoutEffect(() => {
    const menu = ref.current!;
    const { width, height } = menu.getBoundingClientRect();
    menu.style.left = Math.max(8, Math.min(position.x, innerWidth - width - 8)) + "px";
    menu.style.top = Math.max(8, Math.min(position.y, innerHeight - height - 8)) + "px";
    menu.scrollTop = 0;
    menu.querySelector("button")?.focus({ preventScroll: true });
  }, [position]);

  useEffect(() => {
    const outside = (event: Event) => {
      if (!ref.current?.contains(event.target as Node)) close();
    };
    const keydown = (event: KeyboardEvent) => {
      if (event.key === "Escape") close();
      if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return;
      event.preventDefault();
      const items = Array.from(ref.current!.querySelectorAll<HTMLButtonElement>("button:enabled"));
      const index = items.findIndex((item) => item === document.activeElement);
      const step = event.key === "ArrowUp" ? -1 : 1;
      items[(index + step + items.length) % items.length]?.focus();
    };
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("focusin", outside);
    document.addEventListener("keydown", keydown);
    window.addEventListener("resize", close);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      document.removeEventListener("focusin", outside);
      document.removeEventListener("keydown", keydown);
      window.removeEventListener("resize", close);
    };
  }, [close]);

  const item = (label: string, action?: () => void) => (
    <button key={label} type="button" role="menuitem" title={label} disabled={!action}
      onClick={() => {
        close();
        action?.();
      }}>
      {label}
    </button>
  );

  const byNumber = new Map(graph?.nodes.map((node) => [node.number, node]));
  const links = (title: string, arrow: string, numbers: number[]) =>
    numbers.length > 0 && (
      <div role="group" aria-label={title}>
        <div className="dag-menu-heading">{title}</div>
        {numbers.map((num) => {
          const target = byNumber.get(num);
          return item(`${arrow} #${num} ${target?.title ?? "不在当前图中"}`,
            target ? () => focusIssue(target) : undefined);
        })}
      </div>
    );

  return (
    <div ref={ref} className="dag-menu" role="menu" aria-label={issue ? "节点操作" : "画布操作"}
      onContextMenu={(event) => event.preventDefault()}>
      {issue ? (
        <>
          {item(`打开 Issue (#${issue.number})`, () => openIssue(issue.html_url))}
          {graph && graph.project > 0 && graph.public_url && item("打开所属看板", () => {
            const base = graph.public_url.replace(/\/$/, "");
            window.open(`${base}/${encodeURIComponent(graph.owner)}/${encodeURIComponent(graph.repo)}/projects/${graph.project}`, "_blank", "noopener,noreferrer");
          })}
          <hr />
          {issue.external && item("跳转到所属活动网络图并高亮", () => navigateToIssue(issue))}
          {item("查看关联裁决与派发", () => showRelated(issue))}
          {item("定位并高亮上下游链路", () => focusIssue(issue))}
          {links("前置依赖", "←", issue.depends_on)}
          {links("下游任务", "→", issue.blocks)}
          <hr />
          {issue.milestone && item(`仅看里程碑：${issue.milestone}`, () => filterMilestone(issue.milestone))}
          {item("复制 Issue 链接", () => void copyLink(issue, notify))}
        </>
      ) : (
        <>
          {item("适应画布 (Fit View)", fitCanvas)}
          {item("清除高亮与筛选", reset)}
          <hr />
          {item("刷新数据", refresh)}
        </>
      )}
    </div>
  );
}
