import {useState} from "react";
import {cancelDispatch,listDispatches,getDispatch,createDispatch,updateDispatch,type DispatchRun,type DispatchStatus} from "../../api/dispatch";
import {Action,Fields,Run,numbers,useLoad,type PageProps} from "../shared";

const roles:Record<string,string>={executor:"执行者",reviewer:"审查者",arbiter:"裁决者",planner:"规划者"};
function Quality({run:r}:{run:DispatchRun}) {
  const link=/^https?:\/\//i.test(r.pr_url) ? r.pr_url : `/${r.owner}/${r.repo}/pulls/${r.pr_number}`;
  return <div>
    <span className="chip">{roles[r.role] ?? r.role}</span>
    {r.pr_number>0 && <a href={link}>#{r.pr_number}</a>}
    {r.review_verdict && <span className="chip">审查结论：{r.review_verdict==="approved"?"已批准":"需修改"}</span>}
    {r.rework_round>0 && <span className="chip">返工第 {r.rework_round} 轮</span>}
    {r.merge_sha && <code title={r.merge_sha}>{r.merge_sha.slice(0,8)}</code>}
  </div>;
}

const options=["running","queued","succeeded","failed","blocked"].map(s=><option key={s}>{s}</option>);
export function DispatchesPage(p:PageProps) {
  const {owner,repo}=p;
  const [issue,setIssue]=useState(p.issue);
  const [agent,setAgent]=useState("");
  const [status,setStatus]=useState<DispatchStatus|"">("");
  const [selected,select]=useState(0);
  const [creating,toggle]=useState(false);
  const [version,bump]=useState(0);
  const filters={owner,repo,issue:Number(issue)||undefined,agent:agent.trim(),status:status||undefined};
  const rows=useLoad([filters,version],()=>listDispatches(filters));
  const id=rows.data?.find(r=>r.id===selected)?.id ?? rows.data?.[0]?.id;
  const detail=useLoad([id,version],async()=>id?getDispatch(id):null);
  const r=detail.data;
  return <>
    <div className="bar">
      <input type="number" min="1" placeholder="Issue 编号" value={issue} onChange={e=>setIssue(e.target.value)}/>
      <input placeholder="Agent 名称" value={agent} onChange={e=>setAgent(e.target.value)}/>
      <select aria-label="状态" value={status} onChange={e=>setStatus(e.target.value as DispatchStatus|"")}><option value="">全部</option>{options}<option value="cancelled">已中止</option></select>
      <button onClick={()=>bump(v=>v+1)}>刷新</button>
      <button className="primary" onClick={()=>toggle(!creating)}>{creating?"取消":"新建派发"}</button>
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
      <label>Agent<input name="agent_name"/></label><label>Model<input name="model_name"/></label>
      <label>状态<select name="status">{options}</select></label>
      <label>任务书<textarea name="prompt"/></label><label>执行输出<textarea name="output"/></label>
      <button>创建派发</button>
    </Action>}
    {rows.notice}
    {rows.data?.length===0 && <p>暂无符合条件的派发</p>}
    <div className="split">
      <div>{rows.data?.map(row=><div key={row.id}><button className="record" aria-pressed={row.id===id}
        onClick={()=>select(row.id)}><Run run={row}/></button><Quality run={row}/>
        {(row.status==="queued" || row.status==="running") && <Action submit={async()=>{
          if(!window.confirm("确认中止派发 #"+row.id+"「"+row.title+"」？"))return;
          await cancelDispatch(row.id);
          bump(v=>v+1);
        }}><button>中止</button></Action>}
      </div>)}</div>
      {detail.notice}
      {r && <section key={r.id}><Run run={r}/><Quality run={r}/>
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
