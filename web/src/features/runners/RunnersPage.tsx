import type {PageProps} from "../shared";
import {useEffect,useState,type FormEvent} from "react";
import {ApiError} from "../../api/client";
import {fetchGiteaUsers,type GiteaUser,fetchRunners,fetchSlots,saveSlot,type AgentRunner,type AgentSlot} from "../../api/dispatch";

function Choice({name,current="",options=[]}:{name:string;current?:string;options?:string[]}) {
  const [value,setValue]=useState(current);
  const [custom,setCustom]=useState(false);
  if(!options.length || custom)return <span className="slot-choice">
    <input name={name} value={value} onChange={e=>setValue(e.target.value)}/>
    {!!options.length && <button type="button" onClick={()=>setCustom(false)}>返回列表</button>}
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
      {!slot && <label>槽位名<input name="name" required pattern=".*\S.*"/></label>}
      <label>Gitea 绑定账号{users.length ? <select name="gitea_username" value={account} onChange={e=>setAccount(e.target.value)}>
        <option value="">未绑定</option>
        {account && !users.some(u=>u.username===account) && <option value={account}>{account}</option>}
        {users.map(u=><option key={u.username} value={u.username}>{u.username}{u.full_name && `（${u.full_name}）`}</option>)}
      </select> : <input name="gitea_username" value={account} onChange={e=>setAccount(e.target.value)}/>}</label>
      <label>默认模型<Choice name="default_model" current={slot?.default_model} options={slot?.available_models}/></label>
      <label>默认强度<Choice name="default_effort" current={slot?.default_effort} options={slot?.available_efforts}/></label>
      {slot && <>
        <div className="slot-count">最大并发<span className="stepper">
          <button type="button" aria-label="减少并发" disabled={Number(count)<=1} onClick={()=>step(-1)}>−</button>
          <input aria-label="最大并发" type="number" required min="1" name="max_concurrency" value={count} onChange={e=>setCount(e.target.value)}/>
          <button type="button" aria-label="增加并发" onClick={()=>step(1)}>+</button>
        </span></div>
        <label>优先级<select name="priority" defaultValue={slot.priority}>
          <option value="10">高 (10)</option>
          <option value="0">正常 (0)</option>
          <option value="-10">低 (-10)</option>
          {![10,0,-10].includes(slot.priority) && <option value={slot.priority}>当前 ({slot.priority})</option>}
        </select></label>
      </>}
    </div>
    {slot && <div className="bar">
      <label><input type="checkbox" role="switch" name="enabled" defaultChecked={slot.enabled}/>启用</label>
      角色
      {["executor","arbiter","reviewer","planner"].map(role=><label key={role}>
        <input type="checkbox" name="roles" value={role} defaultChecked={slot.roles.includes(role)}/>{role}
      </label>)}
    </div>}
  </>;
}

export function RunnersPage(_props:PageProps) {
  const [users,setUsers]=useState<GiteaUser[]>([]);
  const [formKey,setFormKey]=useState(0);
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
        if(active)setError("刷新失败："+String(e));
      } finally {
        if(active)timer=window.setTimeout(load,15000);
      }
    }
    load();
    return ()=>{active=false;window.clearTimeout(timer)};
  },[revision]);

  async function submit(event:FormEvent<HTMLFormElement>,slot?:AgentSlot){
    event.preventDefault();
    const form=event.currentTarget;
    const values=new FormData(form);
    const field=(key:string)=>String(values.get(key)??"").trim();
    const name=slot?.name??field("name");
    if(!slot && data?.slots.some(s=>s.name===name))return setMessage("槽位已存在，请在下方编辑");
    const roles=values.getAll("roles").map(String);
    if(slot && !roles.length)return setMessage("请至少选择一个角色");
    setSaving(true);
    setMessage("正在保存…");
    try {
      await saveSlot(name,{
        gitea_username:field("gitea_username"),default_model:field("default_model"),default_effort:field("default_effort"),
        ...(slot && {roles,enabled:values.has("enabled"),priority:Number(field("priority")),max_concurrency:Number(field("max_concurrency"))})
      });
      if(!slot)setFormKey(k=>k+1);
      setMessage(name+" 已保存");
      refresh(v=>v+1);
    } catch(e){
      setMessage(e instanceof ApiError && e.status===403?"保存槽位需要站点管理员权限":"保存失败："+String(e));
    } finally {setSaving(false)}
  }

  return <>
    <div className="bar">
      <h3>Agent 运行器与槽位管理</h3>
      <button onClick={()=>{setMessage("");refresh(v=>v+1)}}>刷新</button>
      <span role="status">{message}</span>
    </div>
    {error && <p role="alert">{error}</p>}
    {!data && !error && <p>加载中…</p>}
    <section>
      <h3>已注册运行器（Runners）</h3>
      {data?.runners.length===0 && <p>暂无运行器。配置服务地址、Runner 令牌和 Agent 能力后，启动 <code>gitea-ext-runner</code> 即可自动注册。</p>}
      {data?.runners.map(r=><div className="bar" key={r.runner_id}>
        <strong>{r.runner_id}</strong>
        <span className={"chip "+(r.online?"succeeded":"offline")}>{r.online?"在线":"离线"}</span>
        最近心跳 {new Date(r.last_heartbeat_at).toLocaleString()}
        {r.capabilities.map(c=><code className="chip" key={c.agent}>{c.agent} · 并发 {c.max_concurrency}</code>)}
      </div>)}
    </section>
    <section>
      <h3>Agent 槽位配置（Slots）</h3>
      <details>
        <summary>手动新增槽位</summary>
        <form onSubmit={e=>submit(e)}>
          <Settings key={formKey} users={users}/>
          <button disabled={saving || !data}>新增槽位</button>
        </form>
      </details>
      {data?.slots.map(s=><form key={s.name+":"+s.updated_at} onSubmit={e=>submit(e,s)}>
        <fieldset disabled={saving}>
          <legend><strong>{s.name}</strong> · 在线 Runner {s.online_runners} · 空闲 {s.free} · 占用 {s.occupied}/{s.max_concurrency}</legend>
          <Settings users={users} slot={s}/>
          <button>保存</button>
        </fieldset>
      </form>)}
    </section>
  </>;
}
