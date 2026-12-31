import { useEffect, useRef, useState, type FormEvent } from "react";
import { ApiError, base, fetchAdminRepos, saveRepoConfig, reconcileRepoLabels, type Repo, type Settings } from "../../api/admin";
import "./admin.css";

export const sources = { db: "数据库", topic: "主题", default: "默认" };
export const switches = [["enabled", "总开关"], ["enable_dag", "活动网络图"], ["enable_rulings", "裁决中心"], ["enable_dispatches", "派发档案"], ["enable_label_guard", "标签守护"]] as const;
const defaults = { enabled: true, enable_dag: true, enable_label_guard: true, enable_dispatches: false, enable_rulings: false };

export function AdminPage() {
  const [items, setItems] = useState<Repo[]>([]);
  const [topic, setTopic] = useState<string>();
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const [needsLogin, setNeedsLogin] = useState(false);
  const [notice, setNotice] = useState({ text: "", error: false });
  const running = useRef(false);

  async function run(action: () => Promise<void>) {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setNotice({ text: "", error: false });
    try {
      await action();
    } catch (error) {
      if (error instanceof ApiError && (error.status === 401 || error.status === 403)) {
        setNeedsLogin(true);
        return;
      }
      setNotice({ text: error instanceof Error ? error.message : "请求失败", error: true });
    } finally {
      running.current = false;
      setBusy(false);
    }
  }

  function refresh() {
    void run(async () => {
      const data = await fetchAdminRepos();
      setItems(data.items);
      setTopic(data.topic);
    });
  }
  useEffect(refresh, []);

  function save(owner: string, repo: string, config: Settings, form?: HTMLFormElement) {
    void run(async () => {
      const { item, reconcile_error } = await saveRepoConfig(owner, repo, config);
      setItems(old => [...old.filter(r => r.full_name.toLowerCase() !== item.full_name), item]
        .sort((a, b) => a.full_name.localeCompare(b.full_name)));
      if (form) {
        form.reset();
        setQuery("");
      }
      setNotice({ text: item.full_name + " 已保存" + (reconcile_error ? "，" + reconcile_error : ""), error: !!reconcile_error });
    });
  }

  function add(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    const [owner, repo] = ["owner", "repo"].map(k => String(data.get(k)).trim());
    if ([owner, repo].some(v => !v || /^\.\.?$|[\\/]/.test(v))) {
      setNotice({ text: "请分别填写有效的所有者和仓库名", error: true });
      return;
    }
    const existing = items.find(r => r.full_name.toLowerCase() === (owner + "/" + repo).toLowerCase());
    save(owner, repo, { ...(existing?.config ?? defaults), enabled: true, enable_dag: true }, form);
  }

  function repair(row: Repo) {
    void run(async () => {
      const result = await reconcileRepoLabels(row.owner, row.repo);
      setNotice({ text: row.full_name + " · 新建 " + result.created + " 个标签，修复 " + result.updated + " 个标签", error: false });
    });
  }

  const filtered = items.filter(r => r.full_name.toLowerCase().includes(query.trim().toLowerCase()));
  if (needsLogin) {
    return <main className="admin-page">
      <section role="alert">
        <h1>需要以 Gitea 站点管理员身份登录后才能访问仓库管理</h1>
        <a href={"/user/login?redirect_to=" + encodeURIComponent(location.pathname + location.search)}>前往 Gitea 登录</a>
      </section>
    </main>;
  }

  return <main className="admin-page">
    <section>
      <header>
        <div><h1>活动网络图 · 仓库管理</h1>回退主题 <code>{topic ?? "…"}</code>{topic === "" && "未设置，默认启用"}</div>
        <button disabled={busy} onClick={refresh}>刷新</button>
      </header>
      {notice.text && <p role="status" className={notice.error ? "warning" : ""}>{notice.text}</p>}
      <form onSubmit={add}>
        <strong>手动添加仓库</strong>
        <input required name="owner" aria-label="所有者" placeholder="alice" /> /
        <input required name="repo" aria-label="仓库名" placeholder="demo" />
        <button disabled={busy}>添加并启用</button>
      </form>
      <header>
        <strong>仓库列表 · {filtered.length}</strong>
        <input type="search" aria-label="搜索仓库" placeholder="搜索所有者或仓库名" value={query} onChange={e => setQuery(e.target.value)} />
      </header>
      <small>更改后自动保存。</small>
      {filtered.map(row => <article key={row.full_name}>
        <div>
          <strong>{row.full_name}</strong>
          <span>{row.source === "topic" && !row.enabled ? "未启用" : sources[row.source]}</span>
          <a target="_blank" rel="noopener noreferrer" href={base + "?" + new URLSearchParams({ owner: row.owner, repo: row.repo })}>打开活动网络图 ↗</a>
        </div>
        {switches.map(([key, label]) => <label key={key}>
          <input type="checkbox" role="switch" disabled={busy} checked={row.config[key]}
            onChange={e => save(row.owner, row.repo, { ...row.config, [key]: e.target.checked,
              ...(key === "enabled" && !row.enabled && row.source === "topic" ? { enable_dag: true, enable_label_guard: true } : {}) })} />
          {label}
        </label>)}
        <button disabled={busy || !row.enabled || !row.config.enable_label_guard} onClick={() => repair(row)}>立即修复标签</button>
      </article>)}
      {!filtered.length && <p>{busy ? "正在加载…" : "未找到仓库，可在上方手动添加。"}</p>}
    </section>
  </main>;
}
