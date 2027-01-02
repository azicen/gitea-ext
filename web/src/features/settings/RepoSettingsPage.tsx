import {useState} from "react";
import {ApiError,fetchRepoStatus,reconcileRepoLabels,saveRepoConfig,type Settings} from "../../api/admin";
import {switches} from "../admin/AdminPage";
import {Failure,useLoad,type PageProps} from "../shared";

export function RepoSettingsPage({owner,repo}:PageProps) {
  const [version,bump]=useState(0);
  const {data,notice}=useLoad([owner,repo,version],()=>fetchRepoStatus(owner,repo));
  const [busy,setBusy]=useState(false);
  const [message,setMessage]=useState("");
  const [error,setError]=useState<unknown>();
  async function change(config?:Settings) {
    setBusy(true);
    setMessage("");
    setError(undefined);
    try {
      if(config){
        const saved=await saveRepoConfig(data?.owner ?? owner,data?.repo ?? repo,config);
        setMessage(saved.reconcile_error?"设置已保存，标签修复失败："+saved.reconcile_error:"设置已保存");
        bump(v=>v+1);
      }else{
        const result=await reconcileRepoLabels(data?.owner ?? owner,data?.repo ?? repo);
        setMessage(result.skipped?"已跳过修复":"新增 "+result.created+" 个标签，更新 "+result.updated+" 个标签，同步工单 "+(result.synced ?? 0)+" 条");
      }
    }catch(e){
      if(e instanceof ApiError && e.status===403)setMessage("需要 Gitea 站点管理员权限才能修改仓库设置");
      else setError(e);
    }finally{setBusy(false)}
  }
  return <>
    {notice}
    {data && <>
      <div className="runners-head">
        <div className="runner-card-top">
          <h3>{owner}/{repo}</h3>
          <span className={"chip "+(data.enabled?"succeeded":"offline")}>{data.enabled?"已启用":"未启用"}</span>
        </div>
        <div className="runner-card-top">
          {message && <span className="chip running" role="status">{message}</span>}
          <button disabled={busy || !data.enabled || !data.config.enable_label_guard} onClick={()=>change()}>立即修复标签</button>
        </div>
      </div>
      <div className="pair">
        <section>
          <h3>功能开关</h3>
          {switches.map(([key,label])=><label className="line" key={key}>{label}
            <input type="checkbox" role="switch" disabled={busy} checked={data.config[key]}
              onChange={e=>change({...data.config,[key]:e.target.checked})}/></label>)}
        </section>
        <section>
          <h3>自动化与合并</h3>
          <label className="line">暂停自动派发
            <input type="checkbox" role="switch" disabled={busy} checked={!!data.config.paused}
              onChange={e=>change({...data.config,paused:e.target.checked})}/></label>
          <label className="line">自动合并
            <input type="checkbox" role="switch" disabled={busy} checked={data.config.auto_merge}
              onChange={e=>change({...data.config,auto_merge:e.target.checked})}/></label>
          <div className="line">
            <span>最大返工轮数</span>
            <span className="stepper" style={{width:112}}>
              <button type="button" aria-label="减少轮数" disabled={busy || data.config.max_rework_rounds<=1}
                onClick={()=>change({...data.config,max_rework_rounds:Math.max(1,data.config.max_rework_rounds-1)})}>−</button>
              <input aria-label="最大返工轮数" type="number" min={1} max={10} required disabled={busy} key={version}
                defaultValue={data.config.max_rework_rounds} onBlur={e=>{
                  const input=e.currentTarget;
                  if(!input.validity.valid) input.value=String(data.config.max_rework_rounds);
                  else if(input.valueAsNumber!==data.config.max_rework_rounds) change({...data.config,max_rework_rounds:input.valueAsNumber});
                }}/>
              <button type="button" aria-label="增加轮数" disabled={busy || data.config.max_rework_rounds>=10}
                onClick={()=>change({...data.config,max_rework_rounds:Math.min(10,data.config.max_rework_rounds+1)})}>+</button>
            </span>
          </div>
          <label className="line">合并方式
            <select disabled={busy} value={data.config.merge_style} style={{width:160}}
              onChange={e=>change({...data.config,merge_style:e.target.value as Settings["merge_style"]})}>
              <option value="squash">Squash 合并</option>
              <option value="merge">普通合并</option>
              <option value="rebase">Rebase 合并</option>
            </select></label>
        </section>
      </div>
    </>}
    {!!error && <Failure error={error}/>}
  </>;
}
