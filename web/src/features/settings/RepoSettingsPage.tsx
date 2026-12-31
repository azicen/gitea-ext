import {useState} from "react";
import {ApiError,fetchRepoStatus,reconcileRepoLabels,saveRepoConfig,type Settings} from "../../api/admin";
import {sources,switches} from "../admin/AdminPage";
import {Failure,useLoad,type PageProps} from "../shared";

export function RepoSettingsPage({owner,repo}:PageProps) {
  const [version,bump]=useState(0);
  const {data,notice}=useLoad([owner,repo,version],()=>fetchRepoStatus(owner,repo,true));
  const [busy,setBusy]=useState(false);
  const [message,setMessage]=useState("");
  const [error,setError]=useState<unknown>();
  async function change(config?:Settings) {
    setBusy(true);
    setMessage("");
    setError(undefined);
    try {
      if(config){
        const saved=await saveRepoConfig(owner,repo,config);
        setMessage(saved.reconcile_error?"设置已保存，标签修复失败："+saved.reconcile_error:"设置已保存");
        bump(v=>v+1);
      }else{
        const result=await reconcileRepoLabels(owner,repo);
        setMessage(result.skipped?"已跳过修复":"新增 "+result.created+" 个标签，更新 "+result.updated+" 个标签");
      }
    }catch(e){
      if(e instanceof ApiError && e.status===403)setMessage("需要 Gitea 站点管理员权限才能修改仓库设置");
      else setError(e);
    }finally{setBusy(false)}
  }
  return <section className="settings">
    {notice}
    {data && <>
      <h3>{owner}/{repo} · {data.enabled?"已启用":"已停用"} <span className="chip">{sources[data.source]}</span></h3>
      {switches.map(([key,label])=><label className="line" key={key}>{label}
        <input type="checkbox" role="switch" disabled={busy} checked={data.config[key]}
          onChange={e=>change({...data.config,[key]:e.target.checked})}/></label>)}
      <button disabled={busy || !data.enabled || !data.config.enable_label_guard} onClick={()=>change()}>立即修复标签</button>
    </>}
    <p role="status">{message}</p>{!!error && <Failure error={error}/>}
  </section>;
}
