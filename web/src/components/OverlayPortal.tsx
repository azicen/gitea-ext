import { useEffect, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";

function getParentDocument(): Document | null {
  try {
    if (window.parent && window.parent !== window && window.parent.document?.body) {
      return window.parent.document;
    }
  } catch {
    return null;
  }
  return null;
}

let cachedCss: string | null = null;

function collectInlineCss(): string {
  if (cachedCss !== null) return cachedCss;
  const chunks: string[] = [
    ':host{all:initial;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;color:var(--text,#1f2328);}',
  ];
  for (const sheet of Array.from(document.styleSheets)) {
    try {
      for (const rule of Array.from(sheet.cssRules)) {
        chunks.push(rule.cssText);
      }
    } catch {
      // Ignore cross-origin stylesheets if any.
    }
  }
  cachedCss = chunks.join("\n");
  return cachedCss;
}

export function OverlayPortal({ children }: { children: ReactNode }) {
  const [mountNode, setMountNode] = useState<HTMLElement | null>(null);

  useEffect(() => {
    const parentDoc = getParentDocument();
    if (!parentDoc) {
      setMountNode(document.body);
      return;
    }

    const host = parentDoc.createElement("div");
    host.dataset.giteaExtOverlay = "1";
    const theme = document.documentElement.getAttribute("data-theme");
    if (theme) host.setAttribute("data-theme", theme);
    host.style.cssText =
      "position:fixed;inset:0;z-index:2147483640;pointer-events:auto;";

    const shadow = host.attachShadow({ mode: "open" });
    const style = parentDoc.createElement("style");
    style.textContent = collectInlineCss();
    shadow.appendChild(style);

    const root = parentDoc.createElement("div");
    root.className = "ws";
    shadow.appendChild(root);

    parentDoc.body.appendChild(host);
    setMountNode(root);

    return () => {
      host.remove();
      setMountNode(null);
    };
  }, []);

  if (!mountNode) return null;
  if (mountNode === document.body) {
    return createPortal(<div className="ws">{children}</div>, mountNode);
  }
  return createPortal(children, mountNode);
}
