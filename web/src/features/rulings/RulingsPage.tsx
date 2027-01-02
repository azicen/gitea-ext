import {useState,type FormEvent} from "react";
import {listRulings,getRuling,createRuling,decideRuling,addRulingAmendment,type RulingCategory,type Ruling} from "../../api/ruling";
import {OverlayPortal} from "../../components/OverlayPortal";
import {Action,CloseIcon,Issues,Pagination,formatTier,numbers,useLoad,type PageProps} from "../shared";

const PAGE_SIZE=15;

const categories={needs_user:"需用户决定",auto_ruled:"自行裁决",adopted:"已采纳"};
function Summary({row:r}:{row:Ruling}) {
  return <><span className="chip">{r.code || "R"+r.seq}</span> <strong>{r.title}</strong>
    <div><span className="chip">{categories[r.category]}</span>
      {r.override_tier && <span className="chip">改判难度：{formatTier(r.override_tier)}</span>}
      {r.override_agent && <span className="chip">指定智能体：{r.override_agent}</span>}
      <span className={"chip "+r.status}>{r.status==="pending"?"待拍板":"已解决"}</span>
      <Issues numbers={r.issue_numbers}/></div></>;
}

export function RulingsPage(p:PageProps) {
  const {owner,repo}=p;
  const [issue,setIssue]=useState(p.issue);
  const [category,filter]=useState<RulingCategory|"">("");
  const [selected,select]=useState(p.ruling);
  const [page,setPage]=useState(1);
  const [creating,setCreating]=useState(false);
  const [saving,setSaving]=useState(false);
  const [createError,setCreateError]=useState("");
  const [version,bump]=useState(0);
  const filters={owner,repo,issue:Number(issue)||undefined,category:category||undefined,
    status:category==="needs_user"?"pending" as const:undefined};
  const rows=useLoad([filters,version],()=>listRulings(filters));
  const allRows=rows.data??[];
  const totalPages=Math.max(1,Math.ceil(allRows.length/PAGE_SIZE));
  const currentPage=Math.min(page,totalPages);
  const pageRows=allRows.slice((currentPage-1)*PAGE_SIZE,currentPage*PAGE_SIZE);
  const id=pageRows.find(r=>r.id===selected)?.id ?? allRows.find(r=>r.id===selected)?.id ?? pageRows[0]?.id;
  const detail=useLoad([id,version],async()=>id?getRuling(id):null);
  const r=detail.data;
  function refresh(){
    bump(v=>v+1);
    p.refresh();
  }

  async function submitCreate(e:FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data=new FormData(e.currentTarget);
    const f=(k:string)=>String(data.get(k)??"").trim();
    setSaving(true);
    setCreateError("");
    try {
      const item=await createRuling({
        owner,
        repo,
        title:f("title"),
        category:f("category") as RulingCategory,
        arbiter:f("arbiter"),
        issue_numbers:numbers(f("issues")),
        body_md:f("body"),
      });
      select(item.id);
      filter("");
      setIssue("");
      setCreating(false);
      refresh();
    } catch(err) {
      setCreateError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  return <>
    <div className="bar">
      {(["","needs_user","auto_ruled","adopted"] as const).map(k=>
        <button key={k} aria-pressed={category===k} onClick={()=>{filter(k);setPage(1);}}>{!k?"全部":k==="needs_user"?"待我拍板":categories[k]}</button>)}
      <input type="number" min="1" placeholder="按工单号筛选" value={issue} onChange={e=>{setIssue(e.target.value);setPage(1);}} style={{width:140}}/>
      <button className="primary" style={{marginLeft:"auto"}} onClick={()=>{setCreateError("");setCreating(true);}}>+ 新建裁决</button>
    </div>
    {rows.notice}
    {rows.data?.length===0 && <p className="muted">暂无符合条件的裁决</p>}
    <div className="split">
      <div>
        {pageRows.map(row=><button className="record" key={row.id} aria-pressed={id===row.id}
          onClick={()=>select(row.id)}><Summary row={row}/></button>)}
        <Pagination page={currentPage} total={allRows.length} pageSize={PAGE_SIZE} onChange={setPage}/>
      </div>
      {detail.notice}
      {r && <section className="detail-pane" key={r.id}>
        <Summary row={r}/>
        <p>裁决者 · {r.arbiter||"未填写"}</p>
        <h3>裁决原文</h3><pre>{r.body_md}</pre>
        {r.user_decision_md && <><h3>用户拍板意见</h3><pre>{r.user_decision_md}</pre></>}
        {r.status==="pending" && <Action submit={async f=>{
          await decideRuling(r.id,{decision_md:f("decision")});
          refresh();
        }}><label>拍板意见<textarea required name="decision"/></label><button>提交拍板</button></Action>}
        <h3>更正时间线</h3>
        <ol>{r.amendments?.map(a=><li key={a.id}>{a.author||"匿名"} · {new Date(a.created_at).toLocaleString()}<pre>{a.body_md}</pre></li>)}</ol>
        <Action submit={async f=>{
          await addRulingAmendment(r.id,{author:f("author"),body_md:f("body")});
          refresh();
        }}><label>作者（可选）<input name="author"/></label>
          <label>更正内容<textarea required name="body"/></label><button>追加更正</button></Action>
      </section>}
    </div>
    {creating && <OverlayPortal><div className="modal-backdrop" onClick={e=>{if(e.target===e.currentTarget && !saving)setCreating(false)}}>
      <div className="modal-dialog" role="dialog" aria-modal="true" aria-label="新建裁决">
        <div className="modal-head">
          <h3>新建裁决</h3>
          <button type="button" className="modal-close" aria-label="关闭" disabled={saving} onClick={()=>setCreating(false)}><CloseIcon/></button>
        </div>
        <form className="modal-body" onSubmit={submitCreate}>
          <div className="modal-grid">
            <label className="modal-span-2"><span>标题</span><input required name="title" placeholder="例如：明确登录错误码规范"/></label>
            <label><span>关联工单号</span><input name="issues" defaultValue={issue} placeholder="例如：4, 9"/></label>
            <label><span>类别</span><select name="category" defaultValue="needs_user">{Object.entries(categories).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label>
            <label className="modal-span-2"><span>裁决者</span><input name="arbiter" placeholder="例如：copilot-claude"/></label>
            <label className="modal-span-2"><span>裁决内容</span><textarea required name="body" rows={5} placeholder="填写背景、方案对比与裁决结论"/></label>
          </div>
          {createError && <p role="alert" style={{margin:0}}>{createError}</p>}
          <div className="modal-foot">
            <button type="button" disabled={saving} onClick={()=>setCreating(false)}>取消</button>
            <button className="primary" disabled={saving}>创建裁决</button>
          </div>
        </form>
      </div>
    </div></OverlayPortal>}
  </>;
}
