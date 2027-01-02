import {useState} from "react";
import {cancelDispatch,listDispatches,getDispatch,createDispatch,updateDispatch,type DispatchRun,type DispatchStatus} from "../../api/dispatch";
import {Action,Fields,Run,formatRole,numbers,useLoad,type PageProps} from "../shared";

const statusLabels:Record<DispatchStatus,string>={
  queued:"排队中",
  running:"运行中",
  succeeded:"已成功",
  failed:"已失败",
  blocked:"已阻塞",
  cancelled:"已中止",
};

function Quality({run:r}:{run:DispatchRun}) {
  const link=/^https?:\/\//i.test(r.pr_url) ? r.pr_url : `/${r.owner}/${r.repo}/pulls/${r.pr_number}`;
  return <div className="dispatch-tags">
    <span className="chip">{formatRole(r.role)}</span>
    {r.pr_number>0 && <a className="chip" href={link} target="_blank" rel="noopener noreferrer" onClick={e=>e.stopPropagation()}>PR #{r.pr_number} ↗</a>}
    {r.review_verdict && <span className={"chip "+(r.review_verdict==="approved"?"succeeded":"blocked")}>审查：{r.review_verdict==="approved"?"已批准":"需修改"}</span>}
    {r.rework_round>0 && <span className="chip">返工第 {r.rework_round} 轮</span>}
    {r.merge_sha && <code className="chip" title={r.merge_sha}>{r.merge_sha.slice(0,8)}</code>}
  </div>;
}

const createStatuses:DispatchStatus[]=["running","queued","succeeded","failed","blocked"];
export function DispatchesPage(p:PageProps) {
  const {owner,repo}=p;
  const [issue,setIssue]=useState(p.issue);
  const [agent,setAgent]=useState("");
  const [status,setStatus]=useState<DispatchStatus|"">("");
  const [selected,select]=useState(0);
  const [creating,toggle]=useState(false);
  const [cancelling,setCancelling]=useState(false);
  const [version,bump]=useState(0);
  const filters={owner,repo,issue:Number(issue)||undefined,agent:agent.trim(),status:status||undefined};
  const rows=useLoad([filters,version],()=>listDispatches(filters));
  const id=rows.data?.find(r=>r.id===selected)?.id ?? rows.data?.[0]?.id;
  const detail=useLoad([id,version],async()=>id?getDispatch(id):null);
  const r=detail.data;

  async function handleCancel(target:DispatchRun) {
    if (cancelling || !window.confirm(`确认中止派发 #${target.id}「${target.title}」？`)) return;
    setCancelling(true);
    try {
      await cancelDispatch(target.id);
      bump(v=>v+1);
    } finally { setCancelling(false); }
  }

  return <>
    <div className="bar">
      <input type="number" min="1" placeholder="按工单号筛选" value={issue} onChange={e=>setIssue(e.target.value)} style={{width:140}}/>
      <input placeholder="按智能体筛选" value={agent} onChange={e=>setAgent(e.target.value)} style={{width:160}}/>
      <select aria-label="状态" value={status} onChange={e=>setStatus(e.target.value as DispatchStatus|"")}>
        <option value="">全部状态</option>
        {(Object.keys(statusLabels) as DispatchStatus[]).map(s=><option key={s} value={s}>{statusLabels[s]}</option>)}
      </select>
      <button className="primary" style={{marginLeft:"auto"}} onClick={()=>toggle(!creating)}>{creating?"取消":"新建派发"}</button>
    </div>
    {creating && <Action submit={async f=>{
      const item=await createDispatch({owner,repo,title:f("title"),run_key:f("run_key"),agent_name:f("agent_name"),
        model_name:f("model_name"),status:f("status") as DispatchStatus,issue_numbers:numbers(f("issues")),
        prompt_md:f("prompt"),output_md:f("output")});
      select(item.id);
      setIssue("");
      setAgent("");
      setStatus("");
      toggle(false);
      bump(v=>v+1);
    }}>
      <Fields issue={issue}/>
      <label>运行编号 run_key<input name="run_key"/></label>
      <label>智能体<input name="agent_name"/></label><label>模型<input name="model_name"/></label>
      <label>状态<select name="status">{createStatuses.map(s=><option key={s} value={s}>{statusLabels[s]}</option>)}</select></label>
      <label>任务书<textarea name="prompt"/></label><label>执行输出<textarea name="output"/></label>
      <button>创建派发</button>
    </Action>}
    {rows.notice}
    {rows.data?.length===0 && <p className="muted">暂无符合条件的派发记录</p>}
    <div className="split">
      <div>{rows.data?.map(row=><button className="record" key={row.id} aria-pressed={row.id===id}
        onClick={()=>select(row.id)}><Run run={row}/><Quality run={row}/></button>)}</div>
      {detail.notice}
      {r && <section key={r.id}>
        <div className="section-head">
          <div><Run run={r}/><Quality run={r}/></div>
          {(r.status==="queued" || r.status==="running") && <button type="button" className="btn-danger" disabled={cancelling} onClick={()=>handleCancel(r)}>中止任务</button>}
        </div>
        <h3>任务书</h3><pre>{r.prompt_md||"暂无任务书"}</pre>
        <h3>执行输出</h3><pre>{r.output_md||"暂无输出"}</pre>
        {r.status!=="cancelled" && <Action submit={async (f,button)=>{
          if(!button)return;
          const output=f("output");
          await updateDispatch(r.id,{status:button as DispatchStatus,
            ...(output?{output_md:[r.output_md,output].filter(Boolean).join("\n")}:{})});
          bump(v=>v+1);
        }}>
          <label>补充输出<textarea name="output"/></label>
          <button value="succeeded">标记成功</button> <button value="failed">标记失败</button> <button value="blocked">标记阻塞</button>
        </Action>}
      </section>}
    </div>
  </>;
}
