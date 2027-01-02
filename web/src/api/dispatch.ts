import {apiRequest,list,write,type Repository} from "./client";

export type DispatchStatus = "queued" | "running" | "succeeded" | "failed" | "blocked" | "cancelled";
export type DispatchRun = Repository & {
  id:number; run_key:string; title:string; agent_name:string; model_name:string;
  rework_round:number; preferred_agent:string; exclude_agent:string;
  review_verdict:""|"approved"|"changes_requested"; merge_sha:string;
  harness:string; tier?:string; role:string; effort:string; runner_id:string; branch:string; pr_number:number; pr_url:string; stage:string; lease_expires_at:string|null;
  status:DispatchStatus; prompt_md:string; output_md:string; duration_ms:number;
  issue_numbers:number[]; started_at:string; finished_at:string|null;
  created_at:string; updated_at:string;
};
type Create = Repository & {title:string} & Partial<Omit<DispatchRun,"id"|"created_at"|"updated_at">>;
type Patch = Partial<Pick<DispatchRun,"status"|"output_md"|"duration_ms"|"finished_at"|"model_name"|"effort"|"runner_id"|"branch"|"pr_number"|"pr_url"|"stage"|"rework_round"|"preferred_agent"|"exclude_agent"|"review_verdict"|"merge_sha">>;
const path="api/v1/dispatches";
export const listDispatches=(filters:Repository & {issue?:number;agent?:string;status?:DispatchStatus})=>
  list<DispatchRun>(path,filters);
export const cancelDispatch=(id:number)=>write<DispatchRun>(path+"/"+id+"/cancel",{});
export const getDispatch=(id:number)=>apiRequest<DispatchRun>(path+"/"+id);
export const createDispatch=(payload:Create)=>write<DispatchRun>(path,payload);
export const updateDispatch=(id:number,patch:Patch)=>write<DispatchRun>(path+"/"+id,patch,"PATCH");

export type GiteaUser = {username:string; full_name:string; type?:string};
export const fetchGiteaUsers=(owner?:string,repo?:string)=>list<GiteaUser>("api/v1/gitea/users",{owner,repo}).catch(()=>[]);

export type Agent = {
  harness:string; created_at:string;
  name:string; gitea_username:string; roles:string[]; tiers:string[]; max_concurrency:number; enabled:boolean;
  model:string; effort:string; priority:number;
  occupied:number; free:number; online_runners:number; updated_at:string;
};
export type RunnerHarness = {name:string; adapter:string; max_concurrency:number; available_models?:string[]; available_efforts?:string[]; model_efforts?:Record<string,string[]>};
export type HarnessInfo = Omit<RunnerHarness,"max_concurrency"> & {online_runners:number; total_capacity:number; occupied:number; free:number};
export const fetchHarnesses=()=>list<HarnessInfo>("api/v1/harnesses",{});
export const deleteAgent=(name:string)=>apiRequest<void>("api/v1/agents/"+encodeURIComponent(name),{method:"DELETE"});
export type AgentRunner = {
  runner_id:string; online:boolean; last_heartbeat_at:string; harnesses:RunnerHarness[]; created_at:string; updated_at:string;
};
export const fetchRunners=()=>list<AgentRunner>("api/v1/runners",{});
export const fetchAgents=()=>list<Agent>("api/v1/agents",{});
export type AccountTokenSummary={username:string;updated_at:string};
const tokenPath="api/v1/account-tokens";
export const fetchAccountTokens=()=>list<AccountTokenSummary>(tokenPath,{});
export const saveAccountToken=(username:string,token:string)=>
  write<{item:AccountTokenSummary}>(tokenPath+"/"+encodeURIComponent(username),{token},"PUT");
export const deleteAccountToken=(username:string)=>
  apiRequest<void>(tokenPath+"/"+encodeURIComponent(username),{method:"DELETE"});
export const saveAgent=(name:string,patch:Partial<Pick<Agent,
  "harness"|"gitea_username"|"tiers"|"roles"|"max_concurrency"|"enabled"|"model"|"effort"|"priority">>)=>
  write<Agent>("api/v1/agents/"+encodeURIComponent(name),patch,"PUT");
