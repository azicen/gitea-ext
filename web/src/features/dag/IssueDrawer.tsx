import type {DagNodeData} from "./types";
import {listRulings} from "../../api/ruling";
import {listDispatches} from "../../api/dispatch";
import {Issues,Run,useLoad,formatLabel,type Jump} from "../shared";
import type {Repository} from "../../api/client";

type Props=Repository & {issue:DagNodeData;onClose:()=>void;onJumpTab:Jump};
export function IssueDrawer({owner,repo,issue:n,onClose,onJumpTab}:Props) {
  const issue=n.number;
  const filters={owner,repo,issue};
  const rulings=useLoad(filters,()=>listRulings(filters));
  const runs=useLoad(filters,()=>listDispatches(filters));
  return <aside className="ws drawer" aria-label="节点关联" onKeyDown={e=>{if(e.key==="Escape")onClose()}}>
    <button autoFocus onClick={onClose}>关闭 ×</button>
    <h2>#{issue} {n.title}</h2>
    <p>状态 · {n.state} / {n.status}</p>
    <p>里程碑 · {n.milestone||"—"}</p><p>看板列 · {n.column||"—"}</p>
    <p>标签 · {n.labels?.map(formatLabel).join("、")||"—"}</p>
    <p>前置 <Issues numbers={n.depends_on}/></p><p>下游 <Issues numbers={n.blocks}/></p>
    <section><h3>关联裁决</h3>{rulings.notice}
      {rulings.data?.length===0 && <p>暂无关联裁决</p>}
      {rulings.data?.map(r=><p key={r.id}>{r.code} · {r.title} · {r.status}</p>)}
      <button onClick={()=>onJumpTab("rulings",{issue})}>进入裁决中心</button>
    </section>
    <section><h3>关联派发</h3>{runs.notice}
      {runs.data?.length===0 && <p>暂无关联派发</p>}
      {runs.data?.map(run=><Run key={run.id} run={run}/>)}
      <button onClick={()=>onJumpTab("dispatches",{issue})}>进入派发档案</button>
    </section>
  </aside>;
}
