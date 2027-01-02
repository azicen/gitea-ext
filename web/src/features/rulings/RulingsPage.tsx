import {useState} from "react";
import {listRulings,getRuling,createRuling,decideRuling,addRulingAmendment,type RulingCategory,type Ruling} from "../../api/ruling";
import {Action,Fields,Issues,formatTier,numbers,useLoad,type PageProps} from "../shared";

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
  const [creating,toggle]=useState(false);
  const [version,bump]=useState(0);
  const filters={owner,repo,issue:Number(issue)||undefined,category:category||undefined,
    status:category==="needs_user"?"pending" as const:undefined};
  const rows=useLoad([filters,version],()=>listRulings(filters));
  const id=rows.data?.find(r=>r.id===selected)?.id ?? rows.data?.[0]?.id;
  const detail=useLoad([id,version],async()=>id?getRuling(id):null);
  const r=detail.data;
  function refresh(){
    bump(v=>v+1);
    p.refresh();
  }
  return <>
    <div className="bar">
      {(["","needs_user","auto_ruled","adopted"] as const).map(k=>
        <button key={k} aria-pressed={category===k} onClick={()=>filter(k)}>{!k?"全部":k==="needs_user"?"待我拍板":categories[k]}</button>)}
      <input type="number" min="1" placeholder="按工单号筛选" value={issue} onChange={e=>setIssue(e.target.value)} style={{width:140}}/>
      <button className="primary" style={{marginLeft:"auto"}} onClick={()=>toggle(!creating)}>{creating?"取消":"新建裁决"}</button>
    </div>
    {creating && <Action submit={async f=>{
      const item=await createRuling({owner,repo,title:f("title"),category:f("category") as RulingCategory,
        arbiter:f("arbiter"),issue_numbers:numbers(f("issues")),body_md:f("body")});
      select(item.id);
      filter("");
      setIssue("");
      toggle(false);
      refresh();
    }}>
      <Fields issue={issue}/>
      <label>类别<select name="category">{Object.entries(categories).map(([k,v])=><option key={k} value={k}>{v}</option>)}</select></label>
      <label>裁决者<input name="arbiter"/></label>
      <label>裁决原文<textarea required name="body"/></label><button>创建裁决</button>
    </Action>}
    {rows.notice}
    {rows.data?.length===0 && <p className="muted">暂无符合条件的裁决</p>}
    <div className="split">
      <div>{rows.data?.map(row=><button className="record" key={row.id} aria-pressed={id===row.id}
        onClick={()=>select(row.id)}><Summary row={row}/></button>)}</div>
      {detail.notice}
      {r && <section key={r.id}>
        <Summary row={r}/>
        <p>裁决者 · {r.arbiter||"未填写"}</p>
        <h3>只读原文，不可回改</h3><pre>{r.body_md}</pre>
        {r.user_decision_md && <><h3>用户拍板意见</h3><pre>{r.user_decision_md}</pre></>}
        {r.status==="pending" && <Action submit={async f=>{
          await decideRuling(r.id,{decision_md:f("decision")});
          refresh();
        }}><label>拍板意见<textarea required name="decision"/></label><button>提交拍板</button></Action>}
        <h3>更正时间线 · 只追加</h3>
        <ol>{r.amendments?.map(a=><li key={a.id}>{a.author||"匿名"} · {new Date(a.created_at).toLocaleString()}<pre>{a.body_md}</pre></li>)}</ol>
        <Action submit={async f=>{
          await addRulingAmendment(r.id,{author:f("author"),body_md:f("body")});
          refresh();
        }}><label>作者（可选）<input name="author"/></label>
          <label>更正内容<textarea required name="body"/></label><button>追加更正</button></Action>
      </section>}
    </div>
  </>;
}
