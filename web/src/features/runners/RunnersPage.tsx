import type {PageProps} from "../shared";
import {useEffect,useState,type FormEvent} from "react";
import {ApiError} from "../../api/client";
import {fetchRunners,fetchSlots,saveSlot,type AgentRunner,type AgentSlot} from "../../api/dispatch";

function Settings({slot}:{slot?:AgentSlot}) {
  return <>
    <div className="slot-fields">
      {!slot && <label>槽位名<input name="name" required pattern=".*\S.*"/></label>}
      <label>Gitea 绑定账号<input name="gitea_username" defaultValue={slot?.gitea_username}/></label>
      <label>默认模型<input name="default_model" defaultValue={slot?.default_model}/></label>
      <label>默认强度<input name="default_effort" defaultValue={slot?.default_effort}/></label>
      {slot && <>
        <label>最大并发<input type="number" required min="1" name="max_concurrency" defaultValue={slot.max_concurrency}/></label>
        <label>优先级<input type="number" required name="priority" defaultValue={slot.priority}/></label>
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
      if(!slot)form.reset();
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
          <Settings/>
          <button disabled={saving || !data}>新增槽位</button>
        </form>
      </details>
      {data?.slots.map(s=><form key={s.name+":"+s.updated_at} onSubmit={e=>submit(e,s)}>
        <fieldset disabled={saving}>
          <legend><strong>{s.name}</strong> · 在线 Runner {s.online_runners} · 空闲 {s.free} · 占用 {s.occupied}/{s.max_concurrency}</legend>
          <Settings slot={s}/>
          <button>保存</button>
        </fieldset>
      </form>)}
    </section>
  </>;
}
