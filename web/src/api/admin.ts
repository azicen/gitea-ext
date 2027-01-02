import { apiBase, apiRequest } from "./client";
export { ApiError } from "./client";
export type Settings = {
  paused?: boolean;
  repo_id?: number;
  enabled: boolean;
  enable_dag: boolean;
  enable_rulings: boolean;
  enable_dispatches: boolean;
  enable_label_guard: boolean;
  auto_merge: boolean;
  max_rework_rounds: number;
  merge_style: "squash" | "merge" | "rebase";
};
export type Repo = {
  repo_id?: number;
  owner: string;
  repo: string;
  full_name: string;
  enabled: boolean;
  config: Settings;
};
type Result = { enabled: boolean; skipped: boolean; created: number; updated: number; synced: number };

export const base = apiBase();
const path = (owner: string, repo: string) => "/" + [owner, repo].map(encodeURIComponent).join("/");

function request<T>(suffix="", options?:RequestInit) {
  return apiRequest<T>("api/v1/admin/repos"+suffix, options);
}

export const fetchRepoStatus = (owner:string,repo:string) =>
  apiRequest<Pick<Repo,"repo_id"|"owner"|"repo"|"enabled"|"config">>(
    "api/v1/repo-status?" + new URLSearchParams({owner,repo}));

export const fetchAdminRepos = () => request<{ items: Repo[] }>();
export const saveRepoConfig = (owner: string, repo: string, config: Settings) =>
  request<{ item: Repo; reconcile: Result; reconcile_error?: string }>(path(owner, repo), {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({paused:config.paused, enabled:config.enabled, enable_dag:config.enable_dag,
      enable_rulings:config.enable_rulings, enable_dispatches:config.enable_dispatches,
      enable_label_guard:config.enable_label_guard, auto_merge:config.auto_merge,
      max_rework_rounds:config.max_rework_rounds, merge_style:config.merge_style}),
  });
export const reconcileRepoLabels = (owner: string, repo: string) =>
  request<Result>(path(owner, repo) + "/reconcile", { method: "POST" });
