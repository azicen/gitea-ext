import {apiRequest,list,write,type Repository} from "./client";

export type DispatchStatus = "running" | "succeeded" | "failed" | "blocked";
export type DispatchRun = Repository & {
  id:number; run_key:string; title:string; agent_name:string; model_name:string;
  status:DispatchStatus; prompt_md:string; output_md:string; duration_ms:number;
  issue_numbers:number[]; started_at:string; finished_at:string|null;
  created_at:string; updated_at:string;
};
type Create = Repository & {title:string} & Partial<Omit<DispatchRun,"id"|"created_at"|"updated_at">>;
type Patch = Partial<Pick<DispatchRun,"status"|"output_md"|"duration_ms"|"finished_at">>;
const path="api/v1/dispatches";
export const listDispatches=(filters:Repository & {issue?:number;agent?:string;status?:DispatchStatus})=>
  list<DispatchRun>(path,filters);
export const getDispatch=(id:number)=>apiRequest<DispatchRun>(path+"/"+id);
export const createDispatch=(payload:Create)=>write<DispatchRun>(path,payload);
export const updateDispatch=(id:number,patch:Patch)=>write<DispatchRun>(path+"/"+id,patch,"PATCH");
