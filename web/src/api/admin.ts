export type Settings = {
  enabled: boolean;
  enable_dag: boolean;
  enable_rulings: boolean;
  enable_dispatches: boolean;
  enable_label_guard: boolean;
};
export type Repo = {
  owner: string;
  repo: string;
  full_name: string;
  enabled: boolean;
  source: "db" | "topic" | "default";
  config: Settings;
};
type Result = { enabled: boolean; skipped: boolean; created: number; updated: number };

export const base = location.pathname.replace(/\/admin\/?$/, "").replace(/\/$/, "") + "/";
const endpoint = base + "api/v1/admin/repos";
const path = (owner: string, repo: string) => "/" + [owner, repo].map(encodeURIComponent).join("/");

async function request<T>(suffix = "", options?: RequestInit): Promise<T> {
  const response = await fetch(endpoint + suffix, options);
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || "请求失败 " + response.status);
  return data;
}

export const fetchAdminRepos = () => request<{ topic: string; items: Repo[] }>();
export const saveRepoConfig = (owner: string, repo: string, config: Settings) =>
  request<{ item: Repo; reconcile: Result; reconcile_error?: string }>(path(owner, repo), {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(config),
  });
export const reconcileRepoLabels = (owner: string, repo: string) =>
  request<Result>(path(owner, repo) + "/reconcile", { method: "POST" });
