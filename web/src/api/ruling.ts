import {apiRequest,list,write,type Repository} from "./client";

export type RulingCategory = "auto_ruled" | "needs_user" | "adopted";
export type RulingStatus = "pending" | "resolved";
export type Amendment = {
  override_tier:""|"simple"|"medium"|"hard"; override_agent:string;
  id:number; ruling_id:number; author:string; body_md:string; created_at:string;
};
export type Ruling = Repository & {
  override_tier:""|"simple"|"medium"|"hard"; override_agent:string;
  id:number; seq:number; code:string; title:string; category:RulingCategory;
  status:RulingStatus; arbiter:string; body_md:string; user_decision_md:string;
  issue_numbers:number[]; amendment_count:number; amendments:Amendment[];
  created_at:string; resolved_at:string|null;
};
const path="api/v1/rulings";
type Create = Repository & Pick<Ruling,"title"|"category"|"body_md"> & Partial<Pick<Ruling,"arbiter"|"issue_numbers"|"override_agent"|"override_tier">>;
export const listRulings=(filters:Repository & {status?:RulingStatus; category?:RulingCategory; issue?:number}) =>
  list<Ruling>(path,filters);
export const getRuling=(id:number)=>apiRequest<Ruling>(path+"/"+id);
export const createRuling=(payload:Create)=>write<Ruling>(path,payload);
export const decideRuling=(id:number,data:{decision_md:string;override_tier?:Ruling["override_tier"];override_agent?:string;category?:RulingCategory})=>
  write<Ruling>(path+"/"+id+"/decide",data);
export const addRulingAmendment=(id:number,data:{author?:string;body_md:string})=>
  write<Amendment>(path+"/"+id+"/amendments",data);
