import {useEffect,useState} from "react";
import {listRulings} from "./api/ruling";
import { AdminPage } from "./features/admin/AdminPage";
import { DagView } from "./features/dag/DagView";
import {OverviewPage} from "./features/overview/OverviewPage";
import {DispatchesPage} from "./features/dispatches/DispatchesPage";
import {RulingsPage} from "./features/rulings/RulingsPage";
import {RepoSettingsPage} from "./features/settings/RepoSettingsPage";
import {useLoad,type Jump} from "./features/shared";
import "./features/workspace.css";

const tabs={overview:"总控面板",dag:"活动网络图",rulings:"裁决中心",dispatches:"派发档案",settings:"仓库设置"};
export function App() {
  const [search,setSearch]=useState(location.search);
  useEffect(()=>{
    const sync=()=>setSearch(location.search);
    window.addEventListener("popstate",sync);
    return ()=>window.removeEventListener("popstate",sync);
  },[]);
  const q=new URLSearchParams(search);
  if (/\/admin\/?$/.test(location.pathname)||q.get("page")==="admin")return <AdminPage/>;
  return <Workspace q={q} sync={()=>setSearch(location.search)}/>;
}

function Workspace({q,sync}:{q:URLSearchParams;sync:()=>void}) {
  const owner=q.get("owner")?.trim()||"",repo=q.get("repo")?.trim()||"";
  const selected=q.get("tab")||"dag";
  const tab=owner && repo && Object.keys(tabs).includes(selected)?selected:"dag";
  const [version,bump]=useState(0);
  const pending=useLoad([owner,repo,version],()=>owner && repo?
    listRulings({owner,repo,status:"pending",category:"needs_user"}):Promise.resolve([]));
  const jump:Jump=(tab,params={})=>{
    const url=new URL(location.href);
    for(const key of ["issue","ruling","focus"])url.searchParams.delete(key);
    url.searchParams.set("tab",tab);
    for(const [key,n] of Object.entries(params))url.searchParams.set(key,String(n));
    history.replaceState(null,"",url);
    sync();
  };
  const props={owner,repo,jump,issue:q.get("issue")||"",ruling:Number(q.get("ruling")),refresh:()=>bump(v=>v+1)};
  return <div className="workspace">
    {owner && repo && <nav aria-label="工作台">{Object.entries(tabs).map(([key,label])=>
      <button key={key} aria-current={tab===key?"page":undefined} onClick={()=>jump(key)}>{label}
        {key==="rulings" && !!pending.data?.length && <b>{pending.data.length}</b>}</button>)}</nav>}
    <div className="ws-body" key={[owner,repo,tab].join("/")}>
      {tab==="dag"?<DagView focusIssue={Number(q.get("focus"))||undefined} onJumpTab={jump} onLocation={sync}/>:
        <div className="ws">{tab==="overview"?<OverviewPage {...props} query={q}/>:
          tab==="rulings"?<RulingsPage {...props}/>:tab==="dispatches"?<DispatchesPage {...props}/>:<RepoSettingsPage {...props}/>}</div>}
    </div>
  </div>;
}
