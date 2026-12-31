import { apiBase, apiRequest } from "./client";
export { ApiError } from "./client";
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

export const base = apiBase();
const path = (owner: string, repo: string) => "/" + [owner, repo].map(encodeURIComponent).join("/");

function request<T>(suffix="", options?:RequestInit) {
  return apiRequest<T>("api/v1/admin/repos"+suffix, options);
}

export const fetchRepoStatus = (owner:string,repo:string,refresh=false) =>
  apiRequest<Pick<Repo,"enabled"|"source"|"config"> & {topic:string}>(
    "api/v1/repo-status?" + new URLSearchParams({owner,repo,...(refresh?{refresh:"1"}:{})}));

export const fetchAdminRepos = () => request<{ topic: string; items: Repo[] }>();
export const saveRepoConfig = (owner: string, repo: string, config: Settings) =>
  request<{ item: Repo; reconcile: Result; reconcile_error?: string }>(path(owner, repo), {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({enabled:config.enabled, enable_dag:config.enable_dag,
      enable_rulings:config.enable_rulings, enable_dispatches:config.enable_dispatches,
      enable_label_guard:config.enable_label_guard}),
  });
export const reconcileRepoLabels = (owner: string, repo: string) =>
  request<Result>(path(owner, repo) + "/reconcile", { method: "POST" });
