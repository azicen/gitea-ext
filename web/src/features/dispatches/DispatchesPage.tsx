import {useState,type FormEvent} from "react";
import {cancelDispatch,listDispatches,getDispatch,createDispatch,updateDispatch,fetchAgents,type DispatchRun,type DispatchStatus} from "../../api/dispatch";
import {OverlayPortal} from "../../components/OverlayPortal";
import {Action,CloseIcon,Pagination,Run,formatRole,formatTier,numbers,useLoad,type PageProps} from "../shared";

const PAGE_SIZE=15;

const statusLabels:Record<DispatchStatus,string>={
  queued:"排队中",
  running:"运行中",
  succeeded:"已成功",
  failed:"已失败",
  blocked:"已阻塞",
  cancelled:"已中止",
};

const roles=["executor","reviewer","arbiter","planner"] as const;
const tiers=["simple","medium","hard"] as const;

function Quality({run:r}:{run:DispatchRun}) {
  const link=/^https?:\/\//i.test(r.pr_url) ? r.pr_url : `/${r.owner}/${r.repo}/pulls/${r.pr_number}`;
  return <div className="dispatch-tags">
    <span className="chip">{formatRole(r.role)}</span>
    {r.tier && <span className="chip">{formatTier(r.tier)}</span>}
    {r.pr_number>0 && <a className="chip" href={link} target="_blank" rel="noopener noreferrer" onClick={e=>e.stopPropagation()}>PR #{r.pr_number} ↗</a>}
    {r.review_verdict && <span className={"chip "+(r.review_verdict==="approved"?"succeeded":"blocked")}>审查：{r.review_verdict==="approved"?"已批准":"需修改"}</span>}
    {r.rework_round>0 && <span className="chip">返工第 {r.rework_round} 轮</span>}
    {r.merge_sha && <code className="chip" title={r.merge_sha}>{r.merge_sha.slice(0,8)}</code>}
  </div>;
}

export function DispatchesPage(p:PageProps) {
  const {owner,repo}=p;
  const [issue,setIssue]=useState(p.issue);
  const [agent,setAgent]=useState("");
  const [status,setStatus]=useState<DispatchStatus|"">("");
  const [selected,select]=useState(0);
  const [page,setPage]=useState(1);
  const [creating,setCreating]=useState(false);
  const [saving,setSaving]=useState(false);
  const [createError,setCreateError]=useState("");
  const [cancelling,setCancelling]=useState(false);
  const [version,bump]=useState(0);
  const filters={owner,repo,issue:Number(issue)||undefined,agent:agent.trim(),status:status||undefined};
  const rows=useLoad([filters,version],()=>listDispatches(filters));
  const allRows=rows.data??[];
  const totalPages=Math.max(1,Math.ceil(allRows.length/PAGE_SIZE));
  const currentPage=Math.min(page,totalPages);
  const pageRows=allRows.slice((currentPage-1)*PAGE_SIZE,currentPage*PAGE_SIZE);
  const agents=useLoad([creating],async()=>creating?fetchAgents().catch(()=>[]):[]);
  const id=pageRows.find(r=>r.id===selected)?.id ?? allRows.find(r=>r.id===selected)?.id ?? pageRows[0]?.id;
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

  async function submitCreate(e:FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data=new FormData(e.currentTarget);
    const f=(k:string)=>String(data.get(k)??"").trim();
    setSaving(true);
    setCreateError("");
    try {
      const item=await createDispatch({
        owner,
        repo,
        title:f("title"),
        role:f("role")||"executor",
        tier:f("tier")||"medium",
        preferred_agent:f("preferred_agent"),
        status:"queued",
        stage:"queued",
        issue_numbers:numbers(f("issues")),
        prompt_md:f("prompt"),
      });
      select(item.id);
      setIssue("");
      setAgent("");
      setStatus("");
      setCreating(false);
      bump(v=>v+1);
    } catch(err) {
      setCreateError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  return <>
    <div className="bar">
      <input type="number" min="1" placeholder="按工单号筛选" value={issue} onChange={e=>{setIssue(e.target.value);setPage(1);}} style={{width:140}}/>
      <input placeholder="按智能体筛选" value={agent} onChange={e=>{setAgent(e.target.value);setPage(1);}} style={{width:160}}/>
      <select aria-label="状态" value={status} onChange={e=>{setStatus(e.target.value as DispatchStatus|"");setPage(1);}}>
        <option value="">全部状态</option>
        {(Object.keys(statusLabels) as DispatchStatus[]).map(s=><option key={s} value={s}>{statusLabels[s]}</option>)}
      </select>
      <button className="primary" style={{marginLeft:"auto"}} onClick={()=>{setCreateError("");setCreating(true);}}>+ 新建派发</button>
    </div>
    {rows.notice}
    {rows.data?.length===0 && <p className="muted">暂无符合条件的派发记录</p>}
    <div className="split">
      <div>
        {pageRows.map(row=><button className="record" key={row.id} aria-pressed={row.id===id}
          onClick={()=>select(row.id)}><Run run={row}/><Quality run={row}/></button>)}
        <Pagination page={currentPage} total={allRows.length} pageSize={PAGE_SIZE} onChange={setPage}/>
      </div>
      {detail.notice}
      {r && <section className="detail-pane" key={r.id}>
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
    {creating && <OverlayPortal><div className="modal-backdrop" onClick={e=>{if(e.target===e.currentTarget && !saving)setCreating(false)}}>
      <div className="modal-dialog" role="dialog" aria-modal="true" aria-label="新建派发">
        <div className="modal-head">
          <h3>新建派发</h3>
          <button type="button" className="modal-close" aria-label="关闭" disabled={saving} onClick={()=>setCreating(false)}><CloseIcon/></button>
        </div>
        <form className="modal-body" onSubmit={submitCreate}>
          <div className="modal-grid">
            <label className="modal-span-2"><span>标题</span><input required name="title" placeholder="例如：[T14] 补充集成测试"/></label>
            <label><span>关联工单号</span><input name="issues" defaultValue={issue} placeholder="例如：4, 9"/></label>
            <label><span>角色</span><select name="role" defaultValue="executor">{roles.map(role=><option key={role} value={role}>{formatRole(role)}</option>)}</select></label>
            <label><span>难度等级</span><select name="tier" defaultValue="medium">{tiers.map(t=><option key={t} value={t}>{formatTier(t)}</option>)}</select></label>
            <label><span>指定智能体</span><select name="preferred_agent" defaultValue="">
              <option value="">自动路由</option>
              {(agents.data??[]).map(a=><option key={a.name} value={a.name}>{a.name}{a.gitea_username?` (@${a.gitea_username})`:""}</option>)}
            </select></label>
            <label className="modal-span-2"><span>任务说明</span><textarea name="prompt" rows={4} placeholder="描述本次任务要求与验收标准"/></label>
          </div>
          {createError && <p role="alert" style={{margin:0}}>{createError}</p>}
          <div className="modal-foot">
            <button type="button" disabled={saving} onClick={()=>setCreating(false)}>取消</button>
            <button className="primary" disabled={saving}>创建派发</button>
          </div>
        </form>
      </div>
    </div></OverlayPortal>}
  </>;
}
