import {formatTier,formatRole,type PageProps} from "../shared";
import {useEffect,useState,type FormEvent} from "react";
import {ApiError} from "../../api/client";
import {fetchGiteaUsers,type GiteaUser,fetchRunners,fetchSlots,saveSlot,type AgentRunner,type AgentSlot} from "../../api/dispatch";

const ALL_ROLES = ["executor","arbiter","reviewer","planner"] as const;

function formatPriority(p: number): string {
  if (p === 10) return "高 (10)";
  if (p === 0) return "正常 (0)";
  if (p === -10) return "低 (-10)";
  return String(p);
}

function Choice({name,current="",options=[]}:{name:string;current?:string;options?:string[]}) {
  const [value,setValue]=useState(current);
  const [custom,setCustom]=useState(false);
  if(!options.length || custom)return <span className="slot-choice">
    <input name={name} value={value} placeholder="输入名称" onChange={e=>setValue(e.target.value)}/>
    {!!options.length && <button type="button" className="btn-ghost" onClick={()=>setCustom(false)}>返回列表</button>}
  </span>;
  const choices=[...new Set(["",...options,value])];
  return <select name={name} value={value} onChange={e=>{
    if(e.target.selectedIndex===choices.length)setCustom(true);
    else setValue(e.target.value);
  }}>
    {choices.map(v=><option key={v} value={v}>{v||"未设置"}</option>)}
    <option value="__custom__">自定义…</option>
  </select>;
}

function Settings({slot,users}:{slot?:AgentSlot;users:GiteaUser[]}) {
  const [account,setAccount]=useState(slot?.gitea_username??"");
  const [count,setCount]=useState(String(slot?.max_concurrency??1));
  const step=(delta:number)=>setCount(String(Math.max(1,(Number(count)||0)+delta)));
  return <>
    <div className="slot-fields">
      {!slot && <label><span>智能体名称</span><input name="name" required pattern=".*\S.*" placeholder="例如 agent-codex"/></label>}
      <label><span>Gitea 绑定账号</span>{users.length ? <select name="gitea_username" value={account} onChange={e=>setAccount(e.target.value)}>
        <option value="">未绑定</option>
        {account && !users.some(u=>u.username===account) && <option value={account}>{account}</option>}
        {users.map(u=><option key={u.username} value={u.username}>{u.username}{u.full_name && `（${u.full_name}）`}</option>)}
      </select> : <input name="gitea_username" placeholder="未绑定" value={account} onChange={e=>setAccount(e.target.value)}/>}</label>
      <label><span>默认模型</span><Choice name="default_model" current={slot?.default_model} options={slot?.available_models}/></label>
      <label><span>默认强度</span><Choice name="default_effort" current={slot?.default_effort} options={slot?.available_efforts}/></label>
      {slot && <>
        <div className="slot-count"><span>最大并发</span><span className="stepper">
          <button type="button" aria-label="减少并发" disabled={Number(count)<=1} onClick={()=>step(-1)}>−</button>
          <input aria-label="最大并发" type="number" required min="1" name="max_concurrency" value={count} onChange={e=>setCount(e.target.value)}/>
          <button type="button" aria-label="增加并发" onClick={()=>step(1)}>+</button>
        </span></div>
        <label><span>优先级</span><select name="priority" defaultValue={slot.priority}>
          <option value="10">高 (10)</option>
          <option value="0">正常 (0)</option>
          <option value="-10">低 (-10)</option>
          {![10,0,-10].includes(slot.priority) && <option value={slot.priority}>当前 ({slot.priority})</option>}
        </select></label>
      </>}
    </div>
    {slot && <div className="slot-footer">
      <div className="role-group">
        <span className="role-label">承担角色</span>
        {ALL_ROLES.map(role=><label className="role-pill" key={role}>
          <input type="checkbox" name="roles" value={role} defaultChecked={slot.roles.includes(role)}/>
          <span>{formatRole(role)}</span>
        </label>)}
      </div>
    </div>}
    {slot && <div className="role-group">
      <span className="role-label">承接难度</span>
      {["simple","medium","hard"].map(tier=><label className="role-pill" key={tier}>
        <input type="checkbox" name="tiers" value={tier} defaultChecked={slot.tiers.includes(tier)}/>
        <span>{formatTier(tier)}</span>
      </label>)}
    </div>}
  </>;
}

export function RunnersPage(_props:PageProps) {
  const [users,setUsers]=useState<GiteaUser[]>([]);
  const [formKey,setFormKey]=useState(0);
  const [editing,setEditing]=useState<string | null>(null);
  useEffect(()=>{
    let active=true;
    fetchGiteaUsers().then(items=>{if(active)setUsers(items)});
    return ()=>{active=false};
  },[]);
  const [revision,refresh]=useState(0);
  const [data,setData]=useState<{runners:AgentRunner[];slots:AgentSlot[]}>();
  const [error,setError]=useState("");
  const [message,setMessage]=useState("");
  const [saving,setSaving]=useState(false);
  useEffect(()=>{
    let active=true;
    let timer:number;
    async function load(){
      try {
        const [runners,slots]=await Promise.all([fetchRunners(),fetchSlots()]);
        if(active){setData({runners,slots});setError("")}
      } catch(e){
        if(active)setError("加载失败："+String(e));
      } finally {
        if(active)timer=window.setTimeout(load,15000);
      }
    }
    load();
    return ()=>{active=false;window.clearTimeout(timer)};
  },[revision]);

  async function toggleEnabled(slot:AgentSlot,enabled:boolean) {
    setSaving(true);
    setMessage("正在保存…");
    try {
      await saveSlot(slot.name,{enabled});
      setMessage(slot.name+(enabled?" 已启用":" 已暂停"));
      refresh(v=>v+1);
    } catch(e){
      setMessage(e instanceof ApiError && e.status===403?"修改智能体需要站点管理员权限":"保存失败："+String(e));
    } finally {setSaving(false)}
  }

  async function submit(event:FormEvent<HTMLFormElement>,slot?:AgentSlot){
    event.preventDefault();
    const form=event.currentTarget;
    const values=new FormData(form);
    const field=(key:string)=>String(values.get(key)??"").trim();
    const name=slot?.name??field("name");
    if(!slot && data?.slots.some(s=>s.name===name))return setMessage("智能体已存在，请在下方编辑");
    const tiers=values.getAll("tiers").map(String);
    if(slot && !tiers.length)return setMessage("请至少选择一项承接难度");
    const roles=values.getAll("roles").map(String);
    if(slot && !roles.length)return setMessage("请至少选择一个角色");
    setSaving(true);
    setMessage("正在保存…");
    try {
      await saveSlot(name,{
        gitea_username:field("gitea_username"),default_model:field("default_model"),default_effort:field("default_effort"),
        ...(slot && {roles,tiers,enabled:slot.enabled,priority:Number(field("priority")),max_concurrency:Number(field("max_concurrency"))})
      });
      if(!slot)setFormKey(k=>k+1);
      else setEditing(null);
      setMessage(name+" 已保存");
      refresh(v=>v+1);
    } catch(e){
      setMessage(e instanceof ApiError && e.status===403?"保存智能体需要站点管理员权限":"保存失败："+String(e));
    } finally {setSaving(false)}
  }

  return <>
    <div className="runners-head">
      <div>
        <h3>运行器与智能体</h3>
        <span className="muted">查看在线运行器与各智能体状态，按需展开编辑绑定账号、模型与并发参数</span>
      </div>
      {message && <span className="chip running" role="status">{message}</span>}
    </div>
    {error && <p role="alert">{error}</p>}
    {!data && !error && <p className="muted">加载中…</p>}
    <section>
      <div className="section-head">
        <h3>已注册运行器</h3>
        <span className="muted">{data?.runners.filter(r=>r.online).length??0} / {data?.runners.length??0} 在线</span>
      </div>
      {data?.runners.length===0 && <p className="muted">暂无运行器。配置服务地址、Runner 令牌和 Agent 能力后，启动 <code>gitea-ext-runner</code> 即可自动注册。</p>}
      <div className="runner-list">
        {data?.runners.map(r=><div className="runner-card" key={r.runner_id}>
          <div className="runner-card-top">
            <strong>{r.runner_id}</strong>
            <span className={"chip "+(r.online?"succeeded":"offline")}>{r.online?"在线":"离线"}</span>
            <span className="muted">最近心跳：{new Date(r.last_heartbeat_at).toLocaleString()}</span>
          </div>
          <div className="runner-caps">
            {r.capabilities.map(c=><span className="chip" key={c.agent}>{c.agent} · {c.roles.map(formatRole).join(" / ")} · 并发 {c.max_concurrency}</span>)}
          </div>
        </div>)}
      </div>
    </section>
    <section>
      <div className="section-head">
        <h3>智能体配置</h3>
        <span className="muted">共 {data?.slots.length??0} 个智能体</span>
      </div>
      <details className="slot-add">
        <summary>+ 手动新增智能体</summary>
        <form className="slot-add-form" onSubmit={e=>submit(e)}>
          <Settings key={formKey} users={users}/>
          <div className="slot-add-actions"><button className="primary" disabled={saving || !data}>新增智能体</button></div>
        </form>
      </details>
      <div className="slot-list">
        {data?.slots.map(s=>{
          const isEditing=editing===s.name;
          return <div className={"slot-card"+(s.enabled?"":" slot-disabled")} key={s.name}>
            <div className="slot-card-head">
              <div className="slot-card-title">
                <strong>{s.name}</strong>
                {s.roles.map(role=><span className="chip running" key={role}>{formatRole(role)}</span>)}
                <span className={"chip "+(s.online_runners>0?"succeeded":"offline")}>在线 Runner {s.online_runners}</span>
                <span className="chip">空闲 {s.free} · 占用 {s.occupied}/{s.max_concurrency}</span>
              </div>
              <div className="slot-card-actions">
                <label className="switch-inline"><input type="checkbox" role="switch" checked={s.enabled} disabled={saving} onChange={e=>toggleEnabled(s,e.target.checked)}/><span>{s.enabled?"已启用":"已暂停"}</span></label>
                <button type="button" onClick={()=>setEditing(isEditing?null:s.name)}>{isEditing?"收起":"编辑"}</button>
              </div>
            </div>
            {!isEditing ? <div className="slot-meta">
              <div className="slot-meta-item"><small>承接难度</small><span>{s.tiers.map(formatTier).join(" / ")}</span></div>
              <div className="slot-meta-item"><small>Gitea 绑定账号</small><span>{s.gitea_username ? "@"+s.gitea_username : "未绑定"}</span></div>
              <div className="slot-meta-item"><small>默认模型</small><span>{s.default_model || "未设置"}</span></div>
              <div className="slot-meta-item"><small>默认强度</small><span>{s.default_effort || "未设置"}</span></div>
              <div className="slot-meta-item"><small>最大并发</small><span>{s.max_concurrency}</span></div>
              <div className="slot-meta-item"><small>优先级</small><span>{formatPriority(s.priority)}</span></div>
            </div> : <form className="slot-edit-box" key={s.name+":"+s.updated_at} onSubmit={e=>submit(e,s)}>
              <Settings users={users} slot={s}/>
              <div className="slot-add-actions">
                <button type="button" disabled={saving} onClick={()=>setEditing(null)}>取消</button>
                <button className="primary" disabled={saving}>保存配置</button>
              </div>
            </form>}
          </div>;
        })}
      </div>
    </section>
  </>;
}
