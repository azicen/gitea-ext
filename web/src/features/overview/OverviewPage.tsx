import {apiRequest} from "../../api/client";
import {listRulings} from "../../api/ruling";
import {listDispatches,fetchSlots} from "../../api/dispatch";
import type {DagGraph} from "../dag/types";
import {formatTier,formatRole,Run,useLoad,type PageProps} from "../shared";

function SlotPanel({jump}:Pick<PageProps,"jump">) {
  const slots=useLoad("slots",fetchSlots);
  return <section>
    <div className="section-head"><h3>可用智能体</h3><button onClick={()=>jump("runners")}>管理运行器</button></div>
    {slots.notice}
    {slots.data?.length===0 && <p className="muted">暂无已注册智能体，启动 gitea-ext-runner 后将自动注册</p>}
    {!!slots.data?.length && <div className="slot-overview">
      {slots.data.map(slot=><div className="slot-overview-row" key={slot.name}>
        <strong className="slot-overview-name">{slot.name}{slot.gitea_username && slot.gitea_username!==slot.name && ` @${slot.gitea_username}`}</strong>
        <span className="slot-overview-roles">{slot.roles.map(role=><span className="chip" key={role}>{formatRole(role)}</span>)}
          <small>难度：{slot.tiers.map(formatTier).join("/")}</small>
        </span>
        <span className="muted">在线 Runner {slot.online_runners} · 空闲 {slot.free} · 占用 {slot.occupied}/{slot.max_concurrency}</span>
        <span className="muted">默认模型 {slot.default_model||"—"} · 强度 {slot.default_effort||"—"}</span>
        <span className="slot-overview-status"><span className={"chip "+(slot.enabled?"succeeded":"offline")}>{slot.enabled?"已启用":"已暂停"}</span></span>
      </div>)}
    </div>}
  </section>;
}

const columns={doing:"进行中",ready:"可执行",blocked:"阻塞"};
export function OverviewPage({owner,repo,query,jump}:PageProps & {query:URLSearchParams}) {
  const params=new URLSearchParams({owner,repo,scope:query.get("scope")==="project" && Number(query.get("project"))>0?"project":"repo"});
  const project=query.get("project");
  if(project)params.set("project",project);
  const graph=useLoad(String(params),()=>apiRequest<DagGraph>("api/v1/dag?"+params));
  const rulings=useLoad([owner,repo],()=>listRulings({owner,repo}));
  const runs=useLoad([owner,repo],()=>listDispatches({owner,repo}));
  const pending=rulings.data?.filter(r=>r.category==="needs_user" && r.status==="pending");
  const nodes=graph.data?.nodes?.filter(n=>!n.external)??[];
  const groups=new Map<string,{id?:number;done:number;total:number}>();
  for(const node of nodes){
    const key=node.milestone||"未分配";
    const group=groups.get(key)??{done:0,total:0};
    if(!group.id && node.milestone_id)group.id=node.milestone_id;
    group.total++;
    if(node.status==="done")group.done++;
    groups.set(key,group);
  }
  const publicBase=graph.data?.public_url?.replace(/\/$/,"")||"";
  const s=graph.data?.summary;
  const stats={"总任务":s?.total,"已完成":s?.done,"进行中":s?.doing,"可执行":s?.ready,"阻塞":s?.blocked,"待我拍板":pending?.length};
  return <>
    <div className="stats">{Object.entries(stats).map(([name,value])=>
      <section key={name}>{name}<strong>{value??"—"}</strong></section>)}</div>
    {graph.notice}
    <div className="pair">
      <section><h3>待我拍板</h3>{rulings.notice}
        {pending?.length===0 && "暂无待拍板裁决"}
        {pending?.map(r=><div className="line" key={r.id}>{r.code} · {r.title}
          <button onClick={()=>jump("rulings",{ruling:r.id})}>去拍板</button></div>)}
      </section>
      <section><h3>里程碑（REQ）</h3>
        {!groups.size && "暂无进度"}
        {[...groups].map(([name,g])=>{
          const href=g.id && publicBase?`${publicBase}/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/milestone/${g.id}`:"";
          return <div key={name}>{href?<a href={href} target="_blank" rel="noopener noreferrer">{name} ↗</a>:name} · {g.done}/{g.total} · {Math.round(100*g.done/g.total)}%
            <progress value={g.done} max={g.total}/></div>;
        })}
      </section>
    </div>
    <h3>任务快览</h3>
    <div className="columns">{(Object.keys(columns) as (keyof typeof columns)[]).map(key=>{
      const tasks=nodes.filter(n=>n.status===key);
      return <section key={key}><h3 style={{color:"var(--"+key+")"}}>{columns[key]} · {tasks.length}</h3>
        {tasks.map(n=><div className="line" key={n.number}>
          <a href={n.html_url} target="_blank" rel="noopener noreferrer">#{n.number} {n.title}</a>
          <button onClick={()=>jump("dag",{focus:n.number})}>定位</button></div>)}
      </section>;
    })}</div>
    <section><h3>最近派发档案</h3>{runs.notice}
      {runs.data?.length===0 && "暂无派发"}
      {runs.data?.slice(0,5).map(run=><div className="line" key={run.id}><Run run={run}/></div>)}
      <button onClick={()=>jump("dispatches")}>查看全部派发</button>
    </section>
    <SlotPanel jump={jump}/>
  </>;
}
