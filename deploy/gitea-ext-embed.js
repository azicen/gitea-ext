(function () {
  "use strict";

  const EXT_BASE = new URL(".", document.currentScript.src).pathname;
  const BTN_ID = "gitea-ext-dag-toggle";
  const FRAME_WRAP_ID = "gitea-ext-dag-container";

  // Match /{owner}/{repo}/projects/{id} or /{owner}/{repo}/issues or /{owner}/{repo}/projects
  const match = window.location.pathname.match(
    /^\/([^/]+)\/([^/]+)\/(projects(?:\/(\d+))?|issues(?:\/(new|\d+))?)\/?$/
  );
  const path = match || window.location.pathname.match(/^\/([^/]+)\/([^/]+)(?:\/|$)/);
  if (!path) return;

  const owner = decodeURIComponent(path[1]);
  const repo = decodeURIComponent(path[2]);
  const projectId = match?.[4] || "";

  // Skip reserved top-level Gitea paths
  const reserved = new Set(["avatars", "repo", "issues", "pulls", "_ext", "swagger", "robots.txt", "favicon.ico", "api", "assets", "user", "org", "admin", "explore", "milestones", "notifications"]);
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
      box-sizing:border-box;width:100%;max-width:100%;margin:12px 0;flex-wrap:wrap;overflow-wrap:anywhere;
      padding:10px 14px;border-radius:6px;background:${colors[variant]};
      color:var(--color-text, #24292f)`;
    banner.textContent = message;
    if (extraButton) banner.append(extraButton);
    (document.querySelector(".page-content.repository.new.issue > .ui.container") ||
      document.querySelector("form.new.issue") || findMainContentContainer() || document.body).prepend(banner);
    return banner;
  }

  function selectSidebarOption(inputName, matchFn) {
    function attempt() {
      const input = document.querySelector(`.issue-sidebar-combo input.combo-value[name="${inputName}"]`);
      const combo = input?.closest(".issue-sidebar-combo");
      if (!combo) return false;
      const item = Array.from(combo.querySelectorAll('.menu .item, [role="option"]')).find(matchFn);
      if (!item) return false;
      const value = item.getAttribute("data-value") || item.getAttribute("data-id");
      const selected = () => value && input.value.split(",").some((id) => id.trim() === value);
      if (selected() || item.matches('.active, [aria-selected="true"]')) return true;
      item.click();
      if (value && !selected()) {
        input.value = value;
        input.dispatchEvent(new Event("change", { bubbles: true }));
      }
      return true;
    }
    if (!attempt()) setTimeout(() => {
      if (!attempt()) setTimeout(attempt, 350);
    }, 150);
  }

  function prepareRelation(key) {
    const params = new URLSearchParams(window.location.search);
    const blockedBy = parsePositiveInt(params.get("ext_blocked_by"));
    const blocking = parsePositiveInt(params.get("ext_blocking"));
    const project = parsePositiveInt(params.get("ext_project"));
    const milestone = params.get("ext_milestone")?.trim();
    if (project) selectSidebarOption("project_ids", (item) =>
      item.getAttribute("data-value") === String(project) || item.getAttribute("data-id") === String(project));
    if (milestone) selectSidebarOption("milestone_id", (item) => (item.textContent || "").trim() === milestone);
    if (!blockedBy && !blocking) return;
    sessionStorage.setItem(key, JSON.stringify({ blockedBy, blocking, project, createdAt: Date.now() }));

    const relations = [];
    if (blockedBy) relations.push(`前置依赖 #${blockedBy}`);
    if (blocking) relations.push(`将阻塞 #${blocking}`);
    const cancel = document.createElement("button");
    cancel.type = "button";
    cancel.style.cssText = "flex-shrink:0;white-space:nowrap;";
    cancel.className = "ui mini button";
    cancel.textContent = "取消绑定";
    const banner = showBanner(
      `保存后将自动绑定：${relations.join("、")}（由 DAG 拉线创建）` +
        (project ? `｜项目 #${project}` : "") + (milestone ? `｜里程碑 ${milestone}` : ""),
      "info", cancel
    );
    cancel.addEventListener("click", () => {
      sessionStorage.removeItem(key);
      banner.remove();
      for (const name of ["ext_blocked_by", "ext_blocking"]) params.delete(name);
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
    for (const [issue, index] of pairs) {
      const response = await fetch(`${EXT_BASE}api/v1/dependencies`, {
        method: "POST", credentials: "same-origin", headers,
        body: JSON.stringify({ owner, repo, issue, depends_on: index }),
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

  const base = `/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`;

  function currentScope() {
    const scope = new URLSearchParams(window.location.search).get("scope");
    return scope === "repo" || scope === "project" ? scope : projectId ? "project" : "repo";
  }

  let currentLayoutMode = "viewport";

  function setViewportLock(locked) {
    function setLockedStyle(element, property, value) {
      if (!element) return;
      const key = "giteaExtViewport" + property[0].toUpperCase() + property.slice(1);
      if (locked) {
        if (element.dataset[key] === undefined) element.dataset[key] = element.style[property];
        element.style[property] = value;
      } else if (element.dataset[key] !== undefined) {
        element.style[property] = element.dataset[key];
        delete element.dataset[key];
      }
    }

    const footer = document.querySelector(".page-footer, body > footer, footer");
    const host = findMainContentContainer();
    setLockedStyle(footer, "display", "none");
    setLockedStyle(host, "paddingBottom", "0px");
    setLockedStyle(host, "marginBottom", "0px");
    setLockedStyle(document.documentElement, "overflowY", "hidden");
    setLockedStyle(document.body, "overflowY", "hidden");
  }

  function applyFrameLayout(mode, height) {
    currentLayoutMode = mode;
    const wrap = document.getElementById(FRAME_WRAP_ID);
    const box = wrap?.firstElementChild;
    if (!wrap || !box) return;
    wrap.classList.add("ui", "container");
    wrap.style.width = "";
    if (mode === "auto") {
      setViewportLock(false);
      wrap.style.padding = "0 0 20px";
      box.style.minHeight = "460px";
      box.style.height = Math.max(460, Math.ceil(Number(height) || 460) + 4) + "px";
    } else {
      setViewportLock(true);
      wrap.style.padding = "0";
      if (window.scrollY > 0) window.scrollTo(0, 0);
      const top = Math.round(box.getBoundingClientRect().top);
      box.style.minHeight = "360px";
      box.style.height = Math.max(360, window.innerHeight - top - 12) + "px";
    }
  }

  window.addEventListener("resize", () => {
    if (isDagView() && currentLayoutMode === "viewport") applyFrameLayout("viewport");
  });

  window.addEventListener("message", (event) => {
    if (event.origin !== window.location.origin) return;
    const frame = document.querySelector(`#${FRAME_WRAP_ID} iframe`);
    if (!frame || event.source !== frame.contentWindow || !isDagView()) return;
    const data = event.data;
    if (data?.type === "gitea-ext:page" && validPage(data.tab)) {
      const url = new URL(location.href);
      url.pathname = dispatchPath(data.tab);
      for (const key of ["issue", "ruling", "focus"]) {
        const value = parsePositiveInt(data[key]);
        if (value) url.searchParams.set(key, String(value));
        else url.searchParams.delete(key);
      }
      if (currentTab() !== data.tab) {
        history.pushState(history.state, "", url);
        applyFrameLayout(data.tab === "dag" ? "viewport" : "auto", 560);
      } else if (url.href !== location.href) {
        history.replaceState(history.state, "", url);
      }
      return;
    }
    if (data?.type === "gitea-ext:resize") {
      applyFrameLayout(data.mode === "auto" ? "auto" : "viewport", data.height);
      return;
    }
    if (data?.type !== "gitea-ext:navigate") return;
    if (data.owner !== owner || data.repo !== repo) return;
    const focus = parsePositiveInt(data.focus);
    if (!focus) return;
    const project = data.scope === "project" && parsePositiveInt(data.project);
    const query = new URLSearchParams({ focus });
    if (project) {
      query.set("scope", "project");
      query.set("project", project);
    }
    window.location.assign(`${dispatchPath("dag")}?${query}`);
  });

  function validPage(tab) {
    return /^(overview|dag|rulings|dispatches|runners)$/.test(tab);
  }

  function buildDagUrl() {
    const cur = new URLSearchParams(window.location.search);
    const sp = new URLSearchParams({ owner, repo });
    sp.set("embed", "1");
    const project = parsePositiveInt(cur.get("project"));
    if (project) sp.set("scope", currentScope());
    const page = currentTab();
    for (const key of ["issue", "ruling"]) {
      if (cur.has(key)) sp.set(key, cur.get(key));
    }
    const focus = parsePositiveInt(cur.get("focus"));
    if (focus) sp.set("focus", String(focus));
    if (project) sp.set("project", String(project));
    return `${EXT_BASE}${page}?${sp.toString()}`;
  }

  function dispatchMatch() {
    return location.pathname.match(/^\/([^/]+)\/([^/]+)\/dispatch(?:\/([^/]+))?\/?$/);
  }

  function isDagView() {
    return !!dispatchMatch();
  }

  function currentTab() {
    const tab = dispatchMatch()?.[3];
    return validPage(tab) ? tab : "overview";
  }

  function dispatchPath(tab) {
    return base + "/dispatch" + (tab === "overview" ? "" : "/" + tab);
  }

  window.addEventListener("popstate", () => {
    const frame = document.querySelector(`#${FRAME_WRAP_ID} iframe`);
    if (!frame || !isDagView()) return;
    applyFrameLayout(currentTab() === "dag" ? "viewport" : "auto", 560);
    frame.contentWindow.location.replace(buildDagUrl());
  });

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

  function renderView(active = isDagView()) {
    if (!active) setViewportLock(false);
    const host = findMainContentContainer();
    if (!host) return;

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
      wrap.style.boxSizing = "border-box";

      const box = document.createElement("div");
      box.style.width = "100%";
      box.style.border = "0";
      box.style.borderRadius = "0";
      box.style.overflow = "hidden";

      const iframe = document.createElement("iframe");
      iframe.src = buildDagUrl();
      iframe.style.width = "100%";
      iframe.style.height = "100%";
      iframe.style.border = "0";
      iframe.style.background = "transparent";
      iframe.setAttribute("allowtransparency", "true");
      iframe.setAttribute("scrolling", "no");
      iframe.setAttribute("title", "调度台");
      box.appendChild(iframe);
      wrap.appendChild(box);
      host.appendChild(wrap);
      applyFrameLayout(currentTab() === "dag" ? "viewport" : "auto", 560);
    } else {
      const frame = wrap.querySelector("iframe");
      if (frame.contentWindow.location.href !== new URL(buildDagUrl(), location.href).href) frame.src = buildDagUrl();
      wrap.style.display = "block";
    }
  }

  function makeButton(scope) {
    const link = document.createElement("a");
    link.id = scope === "repo" ? BTN_ID : BTN_ID + "-project";
    link.className = scope === "repo" ? "item" : "ui primary compact button";
    link.style.cssText = "display:inline-flex;align-items:center;gap:6px" +
      (scope === "project" ? ";font-weight:600" : "");
    if (scope === "repo" && isDagView()) link.classList.add("active");
    link.href = scope === "repo" ? dispatchPath("overview")
      : `${dispatchPath("dag")}?scope=project&project=${projectId}`;
    link.innerHTML = '<svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="1" y="6" width="4" height="4" rx="1"/><path d="M5 8h3M11 3H8v10h3"/><rect x="11" y="1" width="4" height="4" rx="1"/><rect x="11" y="11" width="4" height="4" rx="1"/></svg>';
    link.append(scope === "repo" ? "调度台" : "本看板网络图");
    return link;
  }

  function injectButton(dagEnabled) {
    const nav = document.querySelector(".secondary-nav");
    if (nav && isDagView()) {
      for (const active of nav.querySelectorAll("a.item.active")) {
        if (active.id !== BTN_ID) active.classList.remove("active");
      }
    }
    if (nav && !document.getElementById(BTN_ID)) {
      const links = Array.from(nav.querySelectorAll("a[href]"));
      const find = name => links.find(a => new URL(a.href).pathname.replace(/\/$/, "").endsWith("/" + name));
      const anchor = find("wiki") || find("projects") || find("issues") || links[0];
      const button = makeButton("repo");
      if (anchor) anchor.after(button);
      else (nav.querySelector(".menu") || nav).prepend(button);
    }
    if (!dagEnabled || !projectId || document.getElementById(BTN_ID + "-project")) return;
    const host = findMainContentContainer();
    if (!host) return;
    const control = host.querySelector('a[href*="/workflows"], #project-edit, [href="#project-edit"], [data-target="#project-edit"]')
      || Array.from(host.querySelectorAll("button, a.button, .menu .item")).find(el =>
        !el.closest(".secondary-nav, dialog") && /^(工作流|全屏|编辑|Workflows?|Fullscreen|Edit)$/i.test(el.textContent.trim()));
    const toolbar = host.querySelector(".projects-view .ui.compact.menu")
      || control?.closest(".menu, .buttons, .toolbar")
      || host.querySelector(".projects-view .ui.buttons, .project-header .buttons");
    const button = makeButton("project");
    if (toolbar && !toolbar.closest(".secondary-nav, dialog")) toolbar.prepend(button);
    else if (control && !control.closest(".secondary-nav, dialog")) control.before(button);
    else {
      const title = host.querySelector(".projects-view h1, .projects-view h2, .project-header, h1, h2");
      if (title) title.after(button);
      else (host.querySelector(".projects-view") || host).prepend(button);
    }
  }

  const STATUS_LABELS = new Map([
    ["done", "已完成"],
    ["doing", "进行中"],
    ["ready", "可执行"],
    ["blocked", "阻塞"],
    ["todo", "待办"],
  ]);

  const scopes = new Map([
    ["status", { title: "状态", labels: STATUS_LABELS }],
    ["tier", { title: "难度", labels: new Map([["simple", "简单"], ["medium", "中等"], ["hard", "困难"]]) }],
  ]);

  function translateScopedLabels(root) {
    const selector = ".scope-parent, .ui.label .gt-ellipsis";
    const candidates = new Set(root.querySelectorAll(selector));
    const parent = root.closest(selector);
    if (parent) candidates.add(parent);
    for (const el of candidates) {
      if (el.dataset.giteaExtTranslated || el.closest("input, textarea, select, [contenteditable=true]")) continue;
      if (el.matches(".scope-parent")) {
        const left = el.querySelector(".scope-left");
        const right = el.querySelector(".scope-right");
        if (!left || !right || left.childElementCount || right.childElementCount) continue;
        const scope = scopes.get(left.textContent.trim().toLowerCase());
        const value = scope?.labels.get(right.textContent.trim().toLowerCase());
        if (!value) continue;
        left.textContent = scope.title;
        right.textContent = value;
      } else {
        if (el.closest(".scope-parent") || el.childElementCount) continue;
        const name = el.textContent.trim().toLowerCase();
        const match = name.match(/^(\w+)\s*[:/]\s*(\w+)$/);
        if (!match) continue;
        const scope = scopes.get(match[1]);
        const value = scope?.labels.get(match[2]);
        if (!value) continue;
        el.textContent = scope.title + " / " + value;
      }
      el.dataset.giteaExtTranslated = "1";
    }
  }

  const labelsObserver = new MutationObserver(records => {
    for (const record of records) {
      for (const node of record.addedNodes) {
        if (node.nodeType === Node.ELEMENT_NODE) translateScopedLabels(node);
      }
    }
  });

  function showSettings(config) {
    if (!/^\/([^/]+)\/([^/]+)\/settings\/?$/.test(location.pathname)) return;
    const id = "gitea-ext-repo-settings";
    if (document.getElementById(id)) return;
    const main = document.querySelector(".user-main-content.twelve.wide.column")
      || document.querySelector(".user-main-content");
    const basic = main?.querySelector("h4.ui.top.attached.header")?.nextElementSibling;
    if (!basic?.matches("div.ui.attached.segment")) return;

    const fields = [
      ["enabled", "启用调度台"],
      ["enable_dag", "活动网络图"],
      ["enable_rulings", "裁决中心"],
      ["enable_dispatches", "派发档案"],
      ["enable_label_guard", "标签守护"],
    ];
    const autoFields = [
      ["paused", "暂停自动派发"],
      ["auto_merge", "自动合并"],
      ["require_ci", "需要 CI 通过（先跑完 CI 再启动审查者）"],
    ];
    const card = document.createElement("div");
    card.id = id;
    card.style.margin = "14px 0";
    card.innerHTML = `
      <h4 class="ui top attached header">调度台设置</h4>
      <div class="ui attached segment">
        <form class="ui form">
          ${fields.map(([name, label]) => `
            <div class="field"><div class="ui checkbox">
              <input type="checkbox" id="ext-${name}" name="${name}">
              <label for="ext-${name}">${label}</label>
            </div></div>`).join("")}
          <div class="ui divider"></div>
          ${autoFields.map(([name, label]) => `
            <div class="field"><div class="ui checkbox">
              <input type="checkbox" id="ext-${name}" name="${name}">
              <label for="ext-${name}">${label}</label>
            </div></div>`).join("")}
          <div class="two fields" style="max-width:460px">
            <div class="field">
              <label for="ext-max_rework_rounds">最大返工轮数</label>
              <input type="number" id="ext-max_rework_rounds" name="max_rework_rounds" min="1" max="10" required>
            </div>
            <div class="field">
              <label for="ext-merge_style">合并方式</label>
              <select id="ext-merge_style" name="merge_style" class="ui dropdown">
                <option value="squash">Squash 合并</option>
                <option value="merge">普通合并</option>
                <option value="rebase">Rebase 合并</option>
              </select>
            </div>
          </div>
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;margin-top:12px">
            <button type="submit" class="ui primary button">保存调度台设置</button>
            <button type="button" class="ui button">立即修复标签</button>
            <a style="margin-left:auto" href="${EXT_BASE}admin">全局仓库管理 ↗</a>
          </div>
          <div role="status" style="margin-top:8px"></div>
        </form>
      </div>`;
    const form = card.querySelector("form");
    const message = card.querySelector('[role="status"]');
    const boxes = Array.from(form.querySelectorAll('input[type="checkbox"]'));
    for (const box of boxes) box.checked = config[box.name] === true;
    const roundsInput = form.querySelector('input[name="max_rework_rounds"]');
    const mergeSelect = form.querySelector('select[name="merge_style"]');
    roundsInput.value = String(config.max_rework_rounds || 3);
    mergeSelect.value = config.merge_style || "squash";
    const [master, ...children] = boxes.slice(0, fields.length);
    master.addEventListener("change", () => {
      if (master.checked && children.every(box => !box.checked)) {
        for (const box of children) box.checked = true;
      }
    });

    async function submit(repair) {
      const url = EXT_BASE + "api/v1/admin/repos" + base;
      const settings = {
        ...Object.fromEntries(boxes.map(box => [box.name, box.checked])),
        max_rework_rounds: Math.min(10, Math.max(1, Number(roundsInput.value) || 3)),
        merge_style: mergeSelect.value || "squash",
      };
      for (const control of form.elements) control.disabled = true;
      message.textContent = repair ? "正在修复…" : "正在保存…";
      try {
        const response = await fetch(url + (repair ? "/reconcile" : ""), {
          credentials: "same-origin",
          method: repair ? "POST" : "PUT",
          headers: { "Content-Type": "application/json" },
          body: repair ? undefined : JSON.stringify(settings),
        });
        if (response.status === 401 || response.status === 403) {
          message.textContent = "需要 Gitea 站点管理员权限才能修改调度台设置";
          return;
        }
        if (!response.ok) throw new Error();
        const result = await response.json();
        if (repair) {
          message.textContent = `标签修复完成，新建 ${result.created} 个，更新 ${result.updated} 个，同步工单 ${result.synced ?? 0} 条`;
        } else {
          message.textContent = result.reconcile_error ? "保存成功，标签修复失败" : "保存成功";
          await syncRepo();
        }
      } catch {
        message.textContent = repair ? "标签修复失败" : "保存失败";
      } finally {
        for (const control of form.elements) control.disabled = false;
      }
    }
    form.addEventListener("submit", event => {
      event.preventDefault();
      submit(false);
    });
    form.querySelector('button[type="button"]').addEventListener("click", () => submit(true));
    basic.after(card);
  }

  let generation = 0;
  async function syncRepo() {
    const request = ++generation;
    let status;
    try {
      const url = `${EXT_BASE}api/v1/repo-status?owner=${encodeURIComponent(owner)}&repo=${encodeURIComponent(repo)}`;
      const response = await fetch(url, {
        credentials: "same-origin", cache: "no-store"
      });
      if (response.ok) {
        status = await response.json();
      }
    } catch {
      // Leave the original page usable when the extension is unavailable.
    }
    if (request !== generation) return;
    labelsObserver.disconnect();
    if (status?.config) showSettings(status.config);
    if (status?.enabled !== true) {
      renderView(false);
      for (const id of [BTN_ID, BTN_ID + "-project", FRAME_WRAP_ID]) {
        document.getElementById(id)?.remove();
      }
      return;
    }
    translateScopedLabels(document.body);
    labelsObserver.observe(document.body, { childList: true, subtree: true });
    const dagEnabled = status.config?.enable_dag === true;
    injectButton(dagEnabled);
    if (!dagEnabled && currentScope() === "project") return;
    if (!match && !isDagView()) return;
    if (match?.[5]) return dagEnabled && initRelation();
    renderView();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", syncRepo);
  } else {
    syncRepo();
  }
})();
