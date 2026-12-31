(function () {
  "use strict";

  const EXT_BASE = "/_ext/dag/";
  const VIEW_PARAM = "view";
  const VIEW_VALUE = "dag";
  const BTN_ID = "gitea-ext-dag-toggle";
  const FRAME_WRAP_ID = "gitea-ext-dag-container";

  // Match /{owner}/{repo}/projects/{id} or /{owner}/{repo}/issues or /{owner}/{repo}/projects
  const match = window.location.pathname.match(
    /^\/([^/]+)\/([^/]+)\/(projects(?:\/(\d+))?|issues(?:\/(new|\d+))?)\/?$/
  );
  if (!match) return;

  const owner = decodeURIComponent(match[1]);
  const repo = decodeURIComponent(match[2]);
  const projectId = match[4] || "";

  // Skip reserved top-level Gitea paths
  const reserved = new Set(["api", "assets", "user", "org", "admin", "explore", "milestones", "notifications"]);
  if (reserved.has(owner.toLowerCase())) return;

  function parsePositiveInt(value) {
    if (!["string", "number"].includes(typeof value) || !/^\d+$/.test(value)) return null;
    const n = Number(value);
    return Number.isSafeInteger(n) && n > 0 ? n : null;
  }

  function pendingKey(owner, repo) {
    return `gitea-ext:pending-rel:${owner.toLowerCase()}/${repo.toLowerCase()}`;
  }

  function readCsrfToken() {
    return window.config?.csrfToken ||
      document.querySelector('meta[name="_csrf"]')?.content ||
      document.querySelector('input[name="_csrf"]')?.value;
  }

  function showBanner(message, variant, extraButton) {
    const id = "gitea-ext-relation-banner";
    document.getElementById(id)?.remove();
    const banner = document.createElement("div");
    banner.id = id;
    banner.setAttribute("role", variant === "error" ? "alert" : "status");
    const colors = {
      info: "var(--color-info-bg, #ddf4ff)",
      success: "var(--color-green-light, #dafbe1)",
      error: "var(--color-red-light, #ffebe9)",
    };
    banner.style.cssText = `display:flex;align-items:center;justify-content:space-between;gap:12px;
      padding:10px 14px;margin-bottom:12px;border-radius:6px;background:${colors[variant]};
      color:var(--color-text, #24292f)`;
    banner.textContent = message;
    if (extraButton) banner.append(extraButton);
    (document.querySelector("form.new.issue") || findMainContentContainer() || document.body).prepend(banner);
    return banner;
  }

  function prepareRelation(key) {
    const params = new URLSearchParams(window.location.search);
    const blockedBy = parsePositiveInt(params.get("ext_blocked_by"));
    const blocking = parsePositiveInt(params.get("ext_blocking"));
    const project = parsePositiveInt(params.get("ext_project"));
    if (!blockedBy && !blocking) return;
    sessionStorage.setItem(key, JSON.stringify({ blockedBy, blocking, project, createdAt: Date.now() }));

    const relations = [];
    if (blockedBy) relations.push(`前置依赖 #${blockedBy}`);
    if (blocking) relations.push(`将阻塞 #${blocking}`);
    const cancel = document.createElement("button");
    cancel.type = "button";
    cancel.className = "ui mini button";
    cancel.textContent = "取消绑定";
    const banner = showBanner(
      `保存后将自动绑定：${relations.join("、")}（由 DAG 拉线创建）` +
        (project ? ` 来源看板 #${project}` : ""),
      "info", cancel
    );
    cancel.addEventListener("click", () => {
      sessionStorage.removeItem(key);
      banner.remove();
      for (const name of ["ext_blocked_by", "ext_blocking", "ext_project"]) params.delete(name);
      const search = params.toString();
      window.history.replaceState(window.history.state, "", location.pathname + (search ? "?" + search : "") + location.hash);
    });
  }

  async function bindRelation(key, newIndex) {
    const raw = sessionStorage.getItem(key);
    if (raw === null) return;
    sessionStorage.removeItem(key);
    let pending;
    try {
      pending = JSON.parse(raw);
    } catch {
      return;
    }
    if (!Number.isSafeInteger(pending?.createdAt)) return;
    const age = Date.now() - pending.createdAt;
    if (age < 0 || age > 15 * 60 * 1000) return;
    const blockedBy = parsePositiveInt(pending.blockedBy);
    const blocking = parsePositiveInt(pending.blocking);
    const pairs = [];
    if (blockedBy && blockedBy !== newIndex) pairs.push([newIndex, blockedBy]);
    if (blocking && blocking !== newIndex) pairs.push([blocking, newIndex]);
    if (!pairs.length) return;

    const headers = { "Content-Type": "application/json" };
    const token = readCsrfToken();
    if (token) headers["X-Csrf-Token"] = token;
    const base = `/api/v1/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/issues`;
    for (const [issue, index] of pairs) {
      const response = await fetch(`${base}/${issue}/dependencies`, {
        method: "POST", credentials: "same-origin", headers,
        body: JSON.stringify({ owner, repo, index }),
      });
      if (!response.ok) throw new Error(`#${issue} 添加前置 #${index} 失败（HTTP ${response.status}）`);
    }
    showBanner("已自动绑定依赖关系，正在刷新…", "success");
    window.setTimeout(() => window.location.reload(), 600);
  }

  async function initRelation() {
    const key = pendingKey(owner, repo);
    try {
      if (match[5] === "new") return prepareRelation(key);
      const newIndex = parsePositiveInt(match[5]);
      if (newIndex) await bindRelation(key, newIndex);
    } catch (error) {
      showBanner(`自动绑定依赖失败：${error.message || "请检查网络和浏览器存储设置"}`, "error");
    }
  }

  function buildDagUrl() {
    const sp = new URLSearchParams({ owner, repo });
    if (projectId) sp.set("project", projectId);
    return `${EXT_BASE}?${sp.toString()}`;
  }

  function isDagView() {
    const sp = new URLSearchParams(window.location.search);
    return sp.get(VIEW_VALUE === "dag" ? VIEW_PARAM : "") === VIEW_VALUE;
  }

  function findMainContentContainer() {
    return (
      document.querySelector(".page-content.repository") ||
      document.querySelector("main")
    );
  }

  function shouldPreserveChild(el) {
    if (!el) return false;
    if (el.id === FRAME_WRAP_ID) return true;
    if (el.classList && el.classList.contains("secondary-nav")) return true;
    if (el.tagName === "DIALOG") return true;
    return false;
  }

  function findButtonHost() {
    return (
      document.querySelector(".page-content.repository .ui.menu") ||
      document.querySelector(".repo-header .secondary.menu") ||
      document.querySelector(".secondary-nav .ui.secondary.pointing.menu")
    );
  }

  function renderView() {
    const host = findMainContentContainer();
    if (!host) return;

    const btn = document.getElementById(BTN_ID);
    const active = isDagView();
    if (btn) {
      btn.classList.toggle("active", active);
      btn.textContent = active ? "返回原视图" : "依赖图";
    }

    let wrap = document.getElementById(FRAME_WRAP_ID);
    if (!active) {
      if (wrap) wrap.style.display = "none";
      for (const child of host.children) {
        if (child.id !== FRAME_WRAP_ID && child.dataset.giteaExtHidden === "1") {
          child.style.display = child.dataset.giteaExtPrevDisplay || "";
          delete child.dataset.giteaExtHidden;
          delete child.dataset.giteaExtPrevDisplay;
        }
      }
      return;
    }

    // Hide original Gitea main body children while preserving .secondary-nav & dialogs.
    for (const child of host.children) {
      if (shouldPreserveChild(child)) continue;
      if (child.dataset.giteaExtHidden !== "1") {
        child.dataset.giteaExtPrevDisplay = child.style.display || "";
        child.dataset.giteaExtHidden = "1";
      }
      child.style.display = "none";
    }

    if (!wrap) {
      wrap = document.createElement("div");
      wrap.id = FRAME_WRAP_ID;
      wrap.style.width = "100%";
      wrap.style.padding = "0 16px 16px";
      wrap.style.boxSizing = "border-box";

      const box = document.createElement("div");
      box.style.width = "100%";
      box.style.height = "calc(100vh - 190px)";
      box.style.minHeight = "560px";
      box.style.border = "1px solid var(--color-secondary, #d0d7de)";
      box.style.borderRadius = "6px";
      box.style.overflow = "hidden";

      const iframe = document.createElement("iframe");
      iframe.src = buildDagUrl();
      iframe.style.width = "100%";
      iframe.style.height = "100%";
      iframe.style.border = "0";
      iframe.setAttribute("title", "DAG 依赖图");
      box.appendChild(iframe);
      wrap.appendChild(box);
      host.appendChild(wrap);
    } else {
      wrap.style.display = "block";
    }
  }

  function injectButton() {
    if (document.getElementById(BTN_ID)) return;
    const nav = findButtonHost();
    if (!nav) return;

    const btn = document.createElement("a");
    btn.id = BTN_ID;
    btn.className = "item";
    btn.href = (() => {
      const sp = new URLSearchParams(window.location.search);
      sp.set(VIEW_PARAM, VIEW_VALUE);
      return `${window.location.pathname}?${sp.toString()}`;
    })();
    btn.textContent = isDagView() ? "返回原视图" : "依赖图";
    if (isDagView()) btn.classList.add("active");

    btn.addEventListener("click", function (e) {
      e.preventDefault();
      const sp = new URLSearchParams(window.location.search);
      if (isDagView()) {
        sp.delete(VIEW_PARAM);
      } else {
        sp.set(VIEW_PARAM, VIEW_VALUE);
      }
      const next = sp.toString()
        ? `${window.location.pathname}?${sp.toString()}`
        : window.location.pathname;
      window.history.pushState(null, "", next);
      renderView();
    });

    nav.appendChild(btn);
  }

  function init() {
    if (match[5]) return initRelation();
    injectButton();
    renderView();
  }

  if (!match[5]) window.addEventListener("popstate", renderView);
  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
