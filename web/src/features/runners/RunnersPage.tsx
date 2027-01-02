import {formatTier,formatRole,type PageProps} from "../shared";
import {useEffect,useState,type FormEvent} from "react";
import {OverlayPortal} from "../../components/OverlayPortal";
import {ApiError} from "../../api/client";
import {fetchAccountTokens,saveAccountToken,deleteAccountToken} from "../../api/dispatch";
import {cancelDispatch,fetchGiteaUsers,type GiteaUser,fetchRunners,fetchHarnesses,deleteAgent,type HarnessInfo,fetchAgents,saveAgent,listDispatches,type AgentRunner,type Agent,type DispatchRun} from "../../api/dispatch";

const ALL_ROLES = ["executor","arbiter","reviewer","planner"] as const;

function formatPriority(p: number): string {
  if (p === 10) return "高 (10)";
  if (p === 0) return "正常 (0)";
  if (p === -10) return "低 (-10)";
  return String(p);
}

function Choice({name,current="",options=[],onChange}:{onChange?:(value:string)=>void;name:string;current?:string;options?:string[]}) {
  const [value,setValue]=useState(current);
  const [custom,setCustom]=useState(false);
  function update(next:string){setValue(next);onChange?.(next)}
  if(custom)return <span className="agent-choice">
    <input name={name} value={value} placeholder="输入名称" onChange={e=>update(e.target.value)}/>
    {<button type="button" className="btn-ghost" onClick={()=>setCustom(false)}>返回列表</button>}
  </span>;
  const choices=[...new Set(["",...options,value])];
  return <select name={name} value={value} onChange={e=>{
    if(e.target.selectedIndex===choices.length)setCustom(true);
    else update(e.target.value);
  }}>
    {choices.map(v=><option key={v} value={v}>{v||"未设置"}</option>)}
    <option value="__custom__">自定义…</option>
  </select>;
}

function Settings({agent,users,harnesses,configured}:{configured?:Set<string>;harnesses:HarnessInfo[];agent?:Agent;users:GiteaUser[]}) {
  const [name,setName]=useState("");
  const [harness,setHarness]=useState(agent?.harness??"");
  const [model,setModel]=useState(agent?.model??"");
  const [modelChanged,setModelChanged]=useState(false);
  const selected=harnesses.find(h=>h.name===harness);
  const effortOptions=(model && selected?.model_efforts?.[model]?.length) ? selected.model_efforts[model] : selected?.available_efforts;
  const priority=agent?.priority??0;
  const [account,setAccount]=useState(agent?.gitea_username??"");
  const [count,setCount]=useState(String(agent?.max_concurrency??1));
  const step=(delta:number)=>setCount(String(Math.max(1,(Number(count)||0)+delta)));
  return <>
    <div className="agent-fields">
      {!agent && <label><span>智能体名称</span><input name="name" value={name} onChange={e=>setName(e.target.value)} required pattern=".*\S.*" placeholder="例如 gpt"/></label>}
      <label><span>Gitea 账号</span>{users.length ? <select name="gitea_username" value={account} onChange={e=>{setAccount(e.target.value);if(!name.trim())setName(e.target.value)}}>
        <option value="">未绑定</option>
        {account && !users.some(u=>u.username===account) && <option value={account}>{account}</option>}
        {users.map(u=><option key={u.username} value={u.username}>{u.username}{u.type==="Bot"?"（机器人）":u.full_name?`（${u.full_name}）`:""}</option>)}
      </select> : <input name="gitea_username" placeholder="未绑定" value={account} onChange={e=>{setAccount(e.target.value);if(!name.trim())setName(e.target.value)}}/>}
        {account.trim() && configured && !configured.has(account.trim().toLowerCase()) &&
          <small className="muted">该账号尚未配置令牌，请在「账号令牌」中配置</small>}
      </label>
      <label><span>Harness</span><Choice name="harness" current={harness} options={harnesses.map(h=>h.name)} onChange={value=>{
        const nextHarness=harnesses.find(h=>h.name===value);
        setHarness(value);
        setModel(nextHarness?.available_models?.[0]??"");
        setModelChanged(true);
      }}/></label>
      <label><span>模型</span><Choice key={"model:"+harness} name="model" current={model} options={selected?.available_models} onChange={value=>{setModel(value);setModelChanged(true)}}/></label>
      <label><span>强度</span><Choice key={"effort:"+harness+":"+model} name="effort" current={modelChanged?(effortOptions?.[0]??""):agent?.effort} options={effortOptions}/></label>
        <div className="agent-count"><span>最大并发</span><span className="stepper">
          <button type="button" aria-label="减少并发" disabled={Number(count)<=1} onClick={()=>step(-1)}>−</button>
          <input aria-label="最大并发" type="number" required min="1" name="max_concurrency" value={count} onChange={e=>setCount(e.target.value)}/>
          <button type="button" aria-label="增加并发" onClick={()=>step(1)}>+</button>
        </span></div>
        <label><span>优先级</span><select name="priority" defaultValue={priority}>
          <option value="10">高 (10)</option>
          <option value="0">正常 (0)</option>
          <option value="-10">低 (-10)</option>
          {![10,0,-10].includes(priority) && <option value={priority}>当前 ({priority})</option>}
        </select></label>

    </div>
    <div className="agent-footer">
      <div className="role-group">
        <span className="role-label">承担角色</span>
        {ALL_ROLES.map(role=><label className="role-pill" key={role}>
          <input type="checkbox" name="roles" value={role} defaultChecked={agent?.roles.includes(role)??role==="executor"}/>
          <span>{formatRole(role)}</span>
        </label>)}
      </div>
    </div>
    <div className="role-group">
      <span className="role-label">承接难度</span>
      {["simple","medium","hard"].map(tier=><label className="role-pill" key={tier}>
        <input type="checkbox" name="tiers" value={tier} defaultChecked={agent?.tiers.includes(tier)??true}/>
        <span>{formatTier(tier)}</span>
      </label>)}
    </div>
  </>;
}

export function RunnersPage({owner,repo}:PageProps) {
  const [users,setUsers]=useState<GiteaUser[]>([]);
  const [tokensOpen,setTokensOpen]=useState(false);
  const [configured,setConfigured]=useState<Set<string>>();
  const [tokenError,setTokenError]=useState("");
  useEffect(()=>{
    let active=true;
    fetchAccountTokens().then(items=>{
      if(active){setConfigured(new Set(items.map(i=>i.username.toLowerCase())));setTokenError("")}
    }).catch(e=>{
      if(active){
        setConfigured(undefined);
        setTokenError(e instanceof ApiError && e.status===403?"管理令牌需要站点管理员权限":"读取令牌状态失败");
      }
    });
    return ()=>{active=false};
  },[tokensOpen]);
  const [modal,setModal]=useState<{mode:"create"} | {mode:"edit";agent:Agent} | null>(null);
  const [drawerRunnerId,setDrawerRunnerId]=useState<string | null>(null);
  useEffect(()=>{
    if(!modal && !drawerRunnerId)return;
    const onKey=(e:KeyboardEvent)=>{if(e.key==="Escape"){setModal(null);setDrawerRunnerId(null)}};
    window.addEventListener("keydown",onKey);
    return ()=>window.removeEventListener("keydown",onKey);
  },[modal,drawerRunnerId]);
  useEffect(()=>{
    let active=true;
    fetchGiteaUsers(owner,repo).then(items=>{if(active)setUsers(items)});
    return ()=>{active=false};
  },[owner,repo]);
  const [revision,refresh]=useState(0);
  const [data,setData]=useState<{runners:AgentRunner[];agents:Agent[];harnesses:HarnessInfo[];running:DispatchRun[]}>();
  const [error,setError]=useState("");
  const [message,setMessage]=useState("");
  const [saving,setSaving]=useState(false);
  useEffect(()=>{
    let active=true;
    let timer:number;
    async function load(){
      try {
        const [runners,agents,harnesses,running]=await Promise.all([
          fetchRunners(),fetchAgents(),fetchHarnesses(),
          owner && repo ? listDispatches({owner,repo,status:"running"}).catch(()=>[]) : Promise.resolve([])
        ]);
        if(active){setData({runners,agents,harnesses,running});setError("")}
      } catch(e){
        if(active)setError("加载失败："+String(e));
      } finally {
        if(active)timer=window.setTimeout(load,15000);
      }
    }
    load();
    return ()=>{active=false;window.clearTimeout(timer)};
  },[revision,owner,repo]);
  const drawerRunner=drawerRunnerId ? data?.runners.find(r=>r.runner_id===drawerRunnerId) ?? null : null;

  async function toggleEnabled(agent:Agent,enabled:boolean) {
    setSaving(true);
    setMessage("正在保存…");
    try {
      await saveAgent(agent.name,{enabled});
      setMessage(agent.name+(enabled?" 已启用":" 已暂停"));
      refresh(v=>v+1);
    } catch(e){
      setMessage(e instanceof ApiError && e.status===403?"修改智能体需要站点管理员权限":"保存失败："+String(e));
    } finally {setSaving(false)}
  }

  async function remove(name:string){
    if(!window.confirm("确认删除智能体 "+name+"？"))return;
    setSaving(true);
    try {
      await deleteAgent(name);
      setModal(null);
      setMessage(name+" 已删除");
      refresh(v=>v+1);
    } catch(e){setMessage("删除失败："+String(e))}
    finally {setSaving(false)}
  }

  async function submit(event:FormEvent<HTMLFormElement>,agent?:Agent){
    event.preventDefault();
    const form=event.currentTarget;
    const values=new FormData(form);
    const field=(key:string)=>String(values.get(key)??"").trim();
    const name=agent?.name??field("name");
    if(!agent && data?.agents.some(s=>s.name===name))return setMessage("智能体已存在，请在下方编辑");
    if(!field("harness"))return setMessage("请选择 Harness");
    const tiers=values.getAll("tiers").map(String);
    if(!tiers.length)return setMessage("请至少选择一项承接难度");
    const roles=values.getAll("roles").map(String);
    if(!roles.length)return setMessage("请至少选择一个角色");
    setSaving(true);
    setMessage("正在保存…");
    try {
      await saveAgent(name,{
        gitea_username:field("gitea_username"),model:field("model"),effort:field("effort"),
        harness:field("harness"),roles,tiers,enabled:agent?.enabled??true,priority:Number(field("priority")),max_concurrency:Number(field("max_concurrency"))
      });
      setModal(null);
      setMessage(name+" 已保存");
      refresh(v=>v+1);
    } catch(e){
      setMessage(e instanceof ApiError && e.status===403?"保存智能体需要站点管理员权限":"保存失败："+String(e));
    } finally {setSaving(false)}
  }

  return <>
    {message && <div className="runners-head"><span className="chip running" role="status" style={{marginLeft:"auto"}}>{message}</span></div>}
    {error && <p role="alert">{error}</p>}
    {!data && !error && <p className="muted">加载中…</p>}
    <section>
      <div className="section-head">
        <h3>已注册运行器</h3>
        <span className="muted">{data?.runners.filter(r=>r.online).length??0} / {data?.runners.length??0} 在线</span>
      </div>
      {data?.runners.length===0 && <p className="muted">暂无运行器，启动 <code>gitea-ext-runner</code> 后将自动注册。</p>}
      <div className="runner-list">
        {data?.runners.map(r=><div className="runner-card runner-clickable" key={r.runner_id} onClick={()=>setDrawerRunnerId(r.runner_id)}>
          <div className="runner-card-top">
            <strong>{r.runner_id}</strong>
            <span className={"chip "+(r.online?"succeeded":"offline")}>{r.online?"在线":"离线"}</span>
            <span className="muted">最近心跳：{new Date(r.last_heartbeat_at).toLocaleString()}</span>
            <button type="button" style={{marginLeft:"auto"}} onClick={e=>{e.stopPropagation();setDrawerRunnerId(r.runner_id)}}>详情</button>
          </div>
          <div className="runner-caps">
            {r.harnesses.map(c=><span className="chip" key={c.name} title={`驱动：${c.adapter}`}>{c.name}{c.available_models?.length?` · ${c.available_models.length} 模型`:""} · 并发 {c.max_concurrency}</span>)}
          </div>
        </div>)}
      </div>
    </section>
    <section>
      <div className="section-head">
        <div className="runner-card-top">
          <h3>智能体配置</h3>
          <span className="muted">共 {data?.agents.length??0} 个</span>
        </div>
        <div className="token-actions">
          <button type="button" onClick={()=>setTokensOpen(true)}>账号令牌</button>
          <button type="button" className="primary" disabled={!data} onClick={()=>setModal({mode:"create"})}>+ 新增智能体</button>
        </div>
      </div>
      {data?.agents.length===0 && <p className="muted">暂无智能体，点击右上角「+ 新增智能体」进行配置。</p>}
      <div className="agent-list">
        {data?.agents.map(s=><div className={"agent-card"+(s.enabled?"":" agent-disabled")} key={s.name}>
          <div className="agent-card-head">
            <div className="agent-card-title">
              <strong>{s.name}</strong>{s.gitea_username && <span className="muted">@{s.gitea_username}</span>}
            </div>
            <div className="agent-card-actions">
              <label className="switch-inline"><input type="checkbox" role="switch" checked={s.enabled} disabled={saving} onChange={e=>toggleEnabled(s,e.target.checked)}/><span>{s.enabled?"已启用":"已暂停"}</span></label>
              <button type="button" onClick={()=>setModal({mode:"edit",agent:s})}>编辑</button>
              <button type="button" disabled={saving} onClick={()=>remove(s.name)}>删除</button>
            </div>
          </div>
          <div className="agent-card-badges">
            {configured && s.gitea_username && !configured.has(s.gitea_username.toLowerCase()) && <span className="chip token-missing">未配令牌</span>}
            {s.roles.map(role=><span className="chip running" key={role}>{formatRole(role)}</span>)}
            <span className={"chip "+(s.online_runners>0?"succeeded":"offline")}>在线 Runner {s.online_runners}</span>
            <span className="chip">空闲 {s.free} · 占用 {s.occupied}/{s.max_concurrency}</span>
          </div>
          <div className="agent-meta">
            <div className="agent-meta-item"><small>Harness</small><span>{s.harness}</span></div>
            <div className="agent-meta-item"><small>模型</small><span>{s.model || "未设置"}</span></div>
            <div className="agent-meta-item"><small>强度</small><span>{s.effort || "未设置"}</span></div>
            <div className="agent-meta-item"><small>承接难度</small><span>{s.tiers.map(formatTier).join(" / ")}</span></div>
            <div className="agent-meta-item"><small>最大并发</small><span>{s.max_concurrency}</span></div>
            <div className="agent-meta-item"><small>优先级</small><span>{formatPriority(s.priority)}</span></div>
          </div>
        </div>)}
      </div>
    </section>
    {drawerRunner && <OverlayPortal><div className="drawer-backdrop" onClick={e=>{if(e.target===e.currentTarget)setDrawerRunnerId(null)}}>
      <aside className="runner-drawer" role="dialog" aria-modal="true" aria-label={`运行器详情 ${drawerRunner.runner_id}`}>
        <div className="modal-head">
          <div className="runner-card-top">
            <h3>{drawerRunner.runner_id}</h3>
            <span className={"chip "+(drawerRunner.online?"succeeded":"offline")}>{drawerRunner.online?"在线":"离线"}</span>
          </div>
          <button type="button" className="modal-close" aria-label="关闭" onClick={()=>setDrawerRunnerId(null)}><svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round"><path d="M4 4l8 8M12 4l-8 8"/></svg></button>
        </div>
        <div className="runner-drawer-body">
          <div className="runner-kv">
            <div><small>最近心跳</small><span>{new Date(drawerRunner.last_heartbeat_at).toLocaleString()}</span></div>
            <div><small>Harness 数量</small><span>{drawerRunner.harnesses.length}</span></div>
            <div><small>总并发上限</small><span>{drawerRunner.harnesses.reduce((sum,h)=>sum+(h.max_concurrency||1),0)}</span></div>
          </div>
          <h4>已注册 Harness 与探测模型</h4>
          <div className="runner-list">
            {drawerRunner.harnesses.map(h=>{
              const models = h.available_models ?? [];
              const fallbackEfforts = h.available_efforts ?? [];
              return <div className="harness-detail-card" key={h.name}>
                <div className="harness-detail-head">
                  <strong>{h.name}</strong>
                  <span className="muted">驱动 {h.adapter} · 并发 {h.max_concurrency} · {models.length} 个模型</span>
                </div>
                {models.length ? <div className="harness-model-list">
                  {models.map(m=>{
                    const levels = h.model_efforts?.[m]?.length ? h.model_efforts[m] : fallbackEfforts;
                    return <div className="harness-model-row" key={m}>
                      <span className="harness-model-name">{m}</span>
                      <div className="harness-model-efforts">
                        {levels.length ? levels.map(ef=><span className="effort-tag" key={ef}>{ef}</span>) : <span className="muted">—</span>}
                      </div>
                    </div>;
                  })}
                </div> : <div className="muted" style={{paddingTop:6}}>暂未上报可用模型</div>}
              </div>;
            })}
          </div>
          <h4>当前运行中任务</h4>
          {(()=>{
            const active=(data?.running??[]).filter(run=>run.runner_id===drawerRunner.runner_id);
            if(!active.length) return <p className="muted">当前空闲，暂无运行中的任务。</p>;
            return <div className="runner-list">{active.map(run=><div className="runner-card" key={run.id}>
              <div className="runner-card-top">
                <strong>#{run.id} {run.title}</strong>
                <button type="button" className="btn-danger" style={{marginLeft:"auto"}} disabled={saving} onClick={async()=>{
                  if(!window.confirm(`确认中止派发 #${run.id}？`))return;
                  setSaving(true);
                  try { await cancelDispatch(run.id); refresh(v=>v+1); } finally { setSaving(false); }
                }}>中止</button>
              </div>
              <div className="muted">{run.agent_name} · {run.harness || "—"} · {run.model_name || "—"} · 阶段 {run.stage || "running"}</div>
            </div>)}</div>;
          })()}
        </div>
      </aside>
    </div></OverlayPortal>}
    {tokensOpen && <AccountTokens users={users} agents={data?.agents??[]} configured={configured}
      error={tokenError} onChange={setConfigured} close={()=>setTokensOpen(false)}/>}
    {modal && <OverlayPortal><div className="modal-backdrop" onClick={e=>{if(e.target===e.currentTarget && !saving)setModal(null)}}>
      <div className="modal-dialog" role="dialog" aria-modal="true" aria-label={modal.mode==="create"?"新增智能体":"编辑智能体"}>
        <div className="modal-head">
          <h3>{modal.mode==="create"?"新增智能体":`编辑智能体 · ${modal.agent.name}`}</h3>
          <button type="button" className="modal-close" aria-label="关闭" disabled={saving} onClick={()=>setModal(null)}><svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round"><path d="M4 4l8 8M12 4l-8 8"/></svg></button>
        </div>
        <form className="modal-body" key={modal.mode==="create"?"create":modal.agent.name+":"+modal.agent.updated_at}
          onSubmit={e=>submit(e,modal.mode==="edit"?modal.agent:undefined)}>
          <Settings configured={configured} harnesses={data?.harnesses??[]} users={users} agent={modal.mode==="edit"?modal.agent:undefined}/>
          <div className="modal-foot">
            <button type="button" disabled={saving} onClick={()=>setModal(null)}>取消</button>
            <button className="primary" disabled={saving}>{modal.mode==="create"?"新增智能体":"保存配置"}</button>
          </div>
        </form>
      </div>
    </div></OverlayPortal>}
  </>;
}

function AccountTokens({users,agents,configured,error,onChange,close}:{
  users:GiteaUser[]; agents:Agent[]; configured?:Set<string>; error:string;
  onChange:(next:Set<string>)=>void; close:()=>void;
}) {
  const [editing,setEditing]=useState("");
  const [busy,setBusy]=useState(false);
  const [failure,setFailure]=useState({user:"",message:""});
  useEffect(()=>{
    const key=(e:KeyboardEvent)=>{if(e.key==="Escape" && !busy)close()};
    window.addEventListener("keydown",key);
    return ()=>window.removeEventListener("keydown",key);
  },[busy,close]);

  const bots=new Set(users.filter(u=>u.type==="Bot").map(u=>u.username.toLowerCase()));
  const names=new Map<string,string>();
  for(const raw of [...(configured??[]),...agents.map(a=>a.gitea_username),...users.map(u=>u.username)]){
    if(raw?.trim())names.set(raw.trim().toLowerCase(),raw.trim());
  }
  const accounts=[...names].sort(([a],[b])=>Number(bots.has(b))-Number(bots.has(a)) || a.localeCompare(b));
  function edit(user:string){
    setEditing(user);
    setFailure({user:"",message:""});
  }
  async function update(user:string,token?:string){
    if(!configured || busy)return;
    setBusy(true);
    try{
      const next=new Set(configured);
      if(token===undefined){
        await deleteAccountToken(user);
        next.delete(user);
      }else{
        const {item}=await saveAccountToken(user,token);
        next.add(item.username);
      }
      onChange(next);
      edit("");
    }catch(e){
      setFailure({user,message:e instanceof ApiError?e.message:"操作失败，请重试"});
    }finally{setBusy(false)}
  }
  return <OverlayPortal><div className="modal-backdrop" onClick={e=>{if(e.target===e.currentTarget && !busy)close()}}>
    <div className="modal-dialog" role="dialog" aria-modal="true" aria-label="Gitea 账号令牌">
      <div className="modal-head">
        <h3>Gitea 账号令牌</h3>
          <button type="button" className="modal-close" aria-label="关闭" disabled={busy} onClick={close}><svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round"><path d="M4 4l8 8M12 4l-8 8"/></svg></button>
      </div>
      {!configured ? <div className="modal-body muted">{error || "正在加载…"}</div> :
        accounts.length===0 ? <div className="modal-body muted">暂无可用账号</div> :
        accounts.map(([user,name])=>{
          const ready=configured.has(user);
          return <div className="token-row" key={user}>
            <div className="token-actions">
              <strong>@{name}</strong>
              {bots.has(user) && <span className="chip">机器人</span>}
              <span className={"chip "+(ready?"succeeded":"offline")}>{ready?"已配置":"未配置"}</span>
              {editing!==user && <div className="token-actions token-buttons">
                <button disabled={busy} onClick={()=>edit(user)}>{ready?"更换":"配置令牌"}</button>
                {ready && <button disabled={busy} onClick={()=>update(user)}>清除</button>}
              </div>}
            </div>
            {editing===user && <form className="token-actions" onSubmit={e=>{
              e.preventDefault();
              update(user,String(new FormData(e.currentTarget).get("token")??""));
            }}>
              <input autoFocus required disabled={busy} type="password" name="token" autoComplete="new-password" aria-label={name+" 的访问令牌"} placeholder="粘贴访问令牌"/>
              <button className="primary" disabled={busy}>校验并保存</button>
              <button type="button" disabled={busy} onClick={()=>edit("")}>取消</button>
            </form>}
            {failure.user===user && <small role="alert">{failure.message}</small>}
          </div>
        })}
    </div>
  </div></OverlayPortal>;
}
