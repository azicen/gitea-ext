import {apiBase} from "./api/client";
import {fetchRepoStatus,saveRepoConfig} from "./api/admin";
import {useEffect,useRef,useState} from "react";
import {listRulings} from "./api/ruling";
import { AdminPage } from "./features/admin/AdminPage";
import { DagView } from "./features/dag/DagView";
import {OverviewPage} from "./features/overview/OverviewPage";
import {RunnersPage} from "./features/runners/RunnersPage";
import {DispatchesPage} from "./features/dispatches/DispatchesPage";
import {RulingsPage} from "./features/rulings/RulingsPage";
import {RepoSettingsPage} from "./features/settings/RepoSettingsPage";
import {useLoad,type Jump} from "./features/shared";
import "./features/workspace.css";

const tabs={overview:"总控面板",dag:"活动网络图",rulings:"裁决中心",dispatches:"派发档案",runners:"运行器",settings:"仓库设置"};
function currentPage(){
  return location.pathname.slice(apiBase().length).replace(/\/$/,"") || "overview";
}
export function App() {
  const [search,setSearch]=useState(location.href);
  useEffect(()=>{
    const sync=()=>setSearch(location.href);
    window.addEventListener("popstate",sync);
    return ()=>window.removeEventListener("popstate",sync);
  },[]);
  const q=new URL(search).searchParams;
  useEffect(()=>{
    if(q.get("embed")==="1" && window.parent!==window) {
      window.parent.postMessage({type:"gitea-ext:page",tab:currentPage(),
        issue:q.get("issue"),ruling:q.get("ruling"),focus:q.get("focus")},location.origin);
    }
  },[search]);
  if (/\/admin\/?$/.test(location.pathname))return <AdminPage/>;
  return <Workspace q={q} sync={()=>setSearch(location.href)}/>;
}

function Workspace({q,sync}:{q:URLSearchParams;sync:()=>void}) {
  const owner=q.get("owner")?.trim()||"",repo=q.get("repo")?.trim()||"";
  const selected=currentPage();
  const tab=Object.keys(tabs).includes(selected)?selected:"overview";
  const [version,bump]=useState(0);
  const [toggling,setToggling]=useState(false);
  const repoStatus=useLoad([owner,repo,version],()=>owner && repo?fetchRepoStatus(owner,repo):Promise.resolve(undefined));
  const pending=useLoad([owner,repo,version],()=>owner && repo?
    listRulings({owner,repo,status:"pending",category:"needs_user"}):Promise.resolve([]));
  async function togglePause() {
    const cur=repoStatus.data;
    if (!cur || toggling) return;
    setToggling(true);
    try {
      await saveRepoConfig(cur.owner,cur.repo,{...cur.config,paused:!cur.config.paused});
      bump(v=>v+1);
    } finally { setToggling(false); }
  }
  const jump:Jump=(tab,params={})=>{
    const url=new URL(location.href);
    for(const key of ["issue","ruling","focus"])url.searchParams.delete(key);
    url.pathname=apiBase()+tab;
    for(const [key,n] of Object.entries(params))url.searchParams.set(key,String(n));
    if (embedded) history.replaceState(null,"",url);
    else history.pushState(null,"",url);
    sync();
  };
  const embedded=q.get("embed")==="1";
  const autoHeight=embedded && tab!=="dag";
  const rootRef=useRef<HTMLDivElement>(null);
  useEffect(()=>{
    if (!embedded || window.parent===window) return;
    let origin="";
    try { origin=window.parent.location.origin; } catch { return; }
    if (origin!==window.location.origin) return;
    const post=()=>{
      if (tab==="dag") {
        window.parent.postMessage({type:"gitea-ext:resize",mode:"viewport"},origin);
        return;
      }
      const el=rootRef.current;
      if (!el) return;
      const height=Math.ceil(Math.max(el.scrollHeight,el.getBoundingClientRect().height));
      window.parent.postMessage({type:"gitea-ext:resize",mode:"auto",height},origin);
    };
    post();
    if (tab==="dag") {
      window.addEventListener("resize",post);
      return ()=>window.removeEventListener("resize",post);
    }
    const el=rootRef.current;
    if (!el || typeof ResizeObserver==="undefined") return;
    const observer=new ResizeObserver(post);
    observer.observe(el);
    return ()=>observer.disconnect();
  },[embedded,tab,owner,repo,version]);
  const props={owner,repo,jump,issue:q.get("issue")||"",ruling:Number(q.get("ruling")),refresh:()=>bump(v=>v+1)};
  return <div ref={rootRef} className={"workspace"+(autoHeight?" workspace-auto":"")}>
    {owner && repo && <nav aria-label="工作台">{Object.entries(tabs).map(([key,label])=>
      <button key={key} aria-current={tab===key?"page":undefined} onClick={()=>jump(key)}>{label}
        {key==="rulings" && !!pending.data?.length && <b>{pending.data.length}</b>}</button>)}
      {repoStatus.data && <div className="nav-actions">
        {repoStatus.data.config.paused && <span role="status" className="nav-paused-badge">自动派发已暂停</span>}
        <button type="button" disabled={toggling} className={"nav-btn "+(repoStatus.data.config.paused?"nav-btn-resume":"nav-btn-pause")} onClick={togglePause}>
          {repoStatus.data.config.paused?"继续派发":"暂停派发"}
        </button>
      </div>}
    </nav>}
    <div className="ws-body" key={[owner,repo,tab].join("/")}>
      {tab==="dag"?<DagView focusIssue={Number(q.get("focus"))||undefined} onJumpTab={jump} onLocation={sync}/>:
        <div className="ws">{tab==="overview"?<OverviewPage {...props} query={q}/>:
          tab==="rulings"?<RulingsPage {...props}/>:tab==="dispatches"?<DispatchesPage {...props}/>:tab==="runners"?<RunnersPage {...props}/>:<RepoSettingsPage {...props}/>}</div>}
    </div>
  </div>;
}
