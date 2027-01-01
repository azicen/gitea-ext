import {apiRequest} from "../../api/client";
import {listRulings} from "../../api/ruling";
import {useState} from "react";
import {listDispatches,fetchSlots,saveSlot} from "../../api/dispatch";
import type {DagGraph} from "../dag/types";
import {formatRole,Run,useLoad,type PageProps} from "../shared";

function SlotPanel({jump}:Pick<PageProps,"jump">) {
  const [revision,refresh]=useState(0);
  const [saving,setSaving]=useState(false);
  const [error,setError]=useState("");
  const slots=useLoad(revision,fetchSlots);
  async function toggle(name:string,enabled:boolean) {
    setSaving(true);
    setError("");
    try {
      await saveSlot(name,{enabled});
      refresh(n=>n+1);
    } catch(e) {
      setError("保存失败，请确认管理员权限。"+String(e));
    } finally {
      setSaving(false);
    }
  }
  return <section>
    <div className="bar"><h3>Agent 槽位</h3><button onClick={()=>jump("runners")}>管理运行器</button></div>
    {slots.notice}
    {error && <p role="alert">{error}</p>}
    {slots.data?.length===0 && "暂无已注册槽位，启动 gitea-ext-runner 后将自动注册"}
    {slots.data?.map(slot=><div className="line" key={slot.name}>
      <strong>{slot.name}{slot.gitea_username && slot.gitea_username!==slot.name && ' @'+slot.gitea_username}</strong>
      {slot.roles.map(role=><span className="chip" key={role}>{formatRole(role)}</span>)}
      <span>在线 Runner {slot.online_runners} · 空闲 {slot.free} · 占用 {slot.occupied}/{slot.max_concurrency}</span>
      <span>默认模型 {slot.default_model||"—"} · 强度 {slot.default_effort||"—"}</span>
      <label className="switch-inline"><input type="checkbox" role="switch" checked={slot.enabled} disabled={saving}
        aria-label={"启用 "+slot.name} onChange={e=>toggle(slot.name,e.target.checked)}/><span>启用</span></label>
    </div>)}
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
    <SlotPanel jump={jump}/>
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
  </>;
}
