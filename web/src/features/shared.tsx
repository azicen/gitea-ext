import {useEffect,useState,type ReactNode} from "react";
import type {Repository} from "../api/client";
import type {DispatchRun} from "../api/dispatch";

export type Jump = (tab:string, params?:{issue?:number;ruling?:number;focus?:number})=>void;
export type PageProps = Repository & {jump:Jump; issue:string; ruling:number; refresh:()=>void};

export function Failure({error}:{error:unknown}) {
  return <p role="alert">请求失败：{String(error)}。请确认仓库名称、登录状态和访问权限。 <a target="_top"
    href={"/user/login?redirect_to="+encodeURIComponent(location.pathname+location.search)}>前往 Gitea 登录</a></p>;
}

// Key each result by its complete query so a slow response cannot replace a newer selection.
export function useLoad<T>(query:unknown, load:()=>Promise<T>) {
  const key=JSON.stringify(query);
  const [result,set]=useState<{key:string;data?:T;error?:unknown}>();
  useEffect(()=>{
    let active=true;
    load().then(data=>{if(active)set({key,data})},error=>{if(active)set({key,error})});
    return ()=>{active=false};
  },[key]);
  const current=result?.key===key?result:undefined;
  return {data:current?.data, notice:current ? current.error ? <Failure error={current.error}/> : null : <p>加载中…</p>};
}

export function Issues({numbers}:{numbers:number[]}) {
  return <>{numbers?.map(n=><span className="chip" key={n}>#{n}</span>)}</>;
}

const dispatchStatusLabels:Record<string,string>={
  queued:"排队中",
  running:"运行中",
  succeeded:"已成功",
  failed:"已失败",
  blocked:"已阻塞",
  cancelled:"已中止",
};

export function CloseIcon() {
  return <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round"><path d="M4 4l8 8M12 4l-8 8"/></svg>;
}

export function Pagination({page,total,pageSize,onChange}:{page:number;total:number;pageSize:number;onChange:(next:number)=>void}) {
  const pages=Math.max(1,Math.ceil(total/pageSize));
  if(total<=pageSize)return null;
  const cur=Math.min(Math.max(1,page),pages);
  return <div className="pager">
    <button type="button" disabled={cur<=1} onClick={()=>onChange(cur-1)}>上一页</button>
    <span className="muted">第 {cur} / {pages} 页 · 共 {total} 条</span>
    <button type="button" disabled={cur>=pages} onClick={()=>onChange(cur+1)}>下一页</button>
  </div>;
}

export function Run({run:r}:{run:DispatchRun}) {
  return <div><strong>{r.run_key} {r.title}</strong> <span className={"chip "+r.status}>{dispatchStatusLabels[r.status]??r.status}</span>
    <div>{r.agent_name || "待分配"} / {r.model_name || "—"} · {r.duration_ms>=1000?r.duration_ms/1000+" 秒":r.duration_ms+" 毫秒"} <Issues numbers={r.issue_numbers}/></div>
  </div>;
}

export function Action({children,submit}:{children:ReactNode;submit:(field:(name:string)=>string,button:string)=>Promise<unknown>}) {
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState<unknown>();
  return <form onSubmit={async e=>{
    e.preventDefault();
    const form=e.currentTarget;
    const data=new FormData(form);
    const button=(e.nativeEvent as SubmitEvent).submitter as HTMLButtonElement|null;
    setBusy(true);
    setError(undefined);
    try {
      await submit(name=>String(data.get(name)??"").trim(),button?.value??"");
      form.reset();
    } catch(err){setError(err)} finally{setBusy(false)}
  }}><fieldset disabled={busy}>{children}</fieldset>{!!error && <Failure error={error}/>}</form>;
}

export function Fields({issue}:{issue:string}) {
  return <><label>标题<input required name="title"/></label>
    <label>关联 Issue<input name="issues" defaultValue={issue} placeholder="8, 10" /></label></>;
}
export function numbers(value:string) {
  if(!value)return [];
  const values=value.split(/[,，]/).map(Number);
  if(values.some(n=>!Number.isSafeInteger(n)||n<1))throw new Error("请用逗号分隔正整数");
  return [...new Set(values)];
}

const labelNames = new Map([
  ["tier/simple", "难度 / 简单"],
  ["tier/medium", "难度 / 中等"],
  ["tier/hard", "难度 / 困难"],
  ["status/done", "状态 / 已完成"],
  ["status/doing", "状态 / 进行中"],
  ["status/ready", "状态 / 可执行"],
  ["status/blocked", "状态 / 阻塞"],
  ["status/todo", "状态 / 待办"],
  ["status:doing", "状态 / 进行中"],
  ["status:blocked", "状态 / 阻塞"],
]);

export function formatLabel(name: string): string {
  return labelNames.get(name.trim().toLowerCase()) ?? name;
}

const roleNames = new Map([
  ["executor", "执行者"],
  ["arbiter", "裁决者"],
  ["reviewer", "审查者"],
  ["planner", "规划者"],
]);

const tierNames = new Map([["simple","简单"],["medium","中等"],["hard","困难"]]);

export function formatTier(tier: string): string {
  return tierNames.get(tier) ?? tier;
}

export function formatRole(role: string): string {
  return roleNames.get(role.trim().toLowerCase()) ?? role;
}
