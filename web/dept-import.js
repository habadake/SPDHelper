'use strict';
(function(root){
  let dialog=null,timer=null,generation=0,options=null,owner=null,running=false;
  const storageKey=account=>'spdhelper-dept-import:'+account;
  const remember=(account,id)=>{try{root.sessionStorage?.setItem(storageKey(account),id);}catch{}};
  const forget=account=>{try{root.sessionStorage?.removeItem(storageKey(account));}catch{}};
  const saved=account=>{try{return root.sessionStorage?.getItem(storageKey(account));}catch{return null;}};
  const notify=()=>{if(typeof materialState!=='undefined')materialState.selectionRefresh?.();};
  function destroy(clearSaved=false){generation++;clearTimeout(timer);timer=null;if(clearSaved&&owner)forget(owner);if(dialog){dialog.close();dialog.remove();}dialog=null;running=false;notify();}
  function summary(job){
    const results=job.results||[],success=results.filter(item=>item.status==='success').length,partial=results.filter(item=>item.status==='partial').length,failed=results.filter(item=>item.status==='failed').length,skipped=results.filter(item=>item.status==='skipped').length;
    let message='科室导入及货位维护结束\n成功科室：'+success+'\n部分完成：'+partial+'\n失败科室：'+failed+'\n跳过科室：'+skipped+'\n过滤停用产品：'+job.disabled+'\n过滤失效产品：'+job.missing;
    if(job.error)message+='\n任务说明：'+job.error;
    if(job.package_total){const items=job.package_results||[];message+='\n单元包成功：'+items.filter(x=>x.status==='success').length+' / '+job.package_total+'\n请先设置院区单元包：'+items.filter(x=>x.message==='请先设置院区单元包').map(x=>x.spd_id).join('、')+'\n单元包失败：'+items.filter(x=>x.status==='failed').length;}
    if(partial||results.some(item=>item.needs_review))message+='\n存在已提交但需核对的操作，请先核对原站结果。';
    if(job.completed<job.total)message+='\n尚未处理科室：'+(job.total-job.completed);
    return message;
  }
  function open(rows=[],resumeID=null){
    if(dialog)return;
    const account=typeof currentUser!=='undefined'?currentUser?.username:null;if(!account)return;
    if(owner!==account){options=null;owner=account;}
    const products=[],unique=new Set();for(const selected of rows){const key=selected.spd_id+'|'+selected.supplier_id;if(!unique.has(key)){unique.add(key);products.push({spd_id:selected.spd_id,supplier_id:selected.supplier_id});}}
    if(!products.length&&!resumeID)return;
    const token=++generation;let jobID=resumeID,pendingRequest=null,alerted=false;
    dialog=el('dialog','dept-import-dialog');dialog.setAttribute('aria-labelledby','dept-import-title');
    const heading=el('div','dept-import-header'),title=el('h2','','批量导入科室'),close=el('button','secondary','关闭');title.id='dept-import-title';close.type='button';heading.append(title,close);
    const intro=el('p','dept-import-intro',resumeID?'正在恢复导入任务进度。':'已选择 '+products.length+' 种产品，执行时重新校验并过滤停用产品。');
      const target = el('p', 'dept-import-target', '请购目标：SPD运营中心。已有货位保留，仅为未上架产品按普通、高值类型添加货位。');
    const departments=createDepartmentPicker({onChange:controls});
    const {picker,chosen}=departments;
    // 原版科室管理 deptKind 字典：0 临床，1 设备，2 供应室，3 检验，4 医技，5 行政。
    const presets=el('div','dept-import-presets');
      const categoryButtons = [['临床科室', ['0']], ['医技科室', ['1', '2', '3', '4']], ['行政科室', ['5']]].map(([name, kinds]) => {
      const button=el('button','secondary','批量选择'+name);button.type='button';button.disabled=true;
      const ids=()=> (options||[]).filter(department=>kinds.includes(department.dept_kind)).map(department=>department.id);
      button.onclick=()=>{
        const matching=ids();
        departments.setSelected(matching,!matching.every(id=>chosen.has(id)));
      };
      presets.append(button);
      return {button,name,ids};
    });
    const packagePanel=el('div','dept-import-presets'),size=el('select'),consume=el('select'),allow=el('input','selection-checkbox'),overwrite=el('input','selection-checkbox');
    size.name='package-size';consume.name='package-consume';allow.type=overwrite.type='checkbox';
    for(const [select,label,choices] of [[size,'低值单元包',[['','请选择'],['min','最小包'],['max','最大包']]],[consume,'消耗方式',[['10','自动消耗'],['20','手动消耗']]]]){const wrapper=el('label','filter-field');wrapper.append(el('span','',label));for(const [value,text] of choices){const option=el('option','',text);option.value=value;select.append(option);}wrapper.append(select);packagePanel.append(wrapper);}
    size.value='';consume.value='10';for(const [input,label] of [[allow,'允许设非常备包'],[overwrite,'是否覆盖原单元包设置']]){const wrapper=el('label','selection-toggle');wrapper.append(input,el('span','',label));packagePanel.append(wrapper);}
      packagePanel.append(el('span', 'muted', '仅为本次选中科室的启用产品设置单元包（排除 SPD 运营中心）。'));
    const error=el('p','error'),progressArea=el('div','dept-progress-area'),progress=el('progress','dept-import-progress'),phase=el('p','dept-import-phase'),progressLabel=el('span','muted'),retry=el('button','secondary','重新获取进度');error.setAttribute('role','alert');error.hidden=true;progress.max=100;progress.value=0;retry.type='button';retry.hidden=true;progressArea.hidden=true;progressArea.append(phase,progress,progressLabel,retry);
    const resultArea=el('div','dept-import-results'),footer=el('div','dept-import-footer'),confirm=el('button','','确定导入');confirm.type='button';footer.append(el('span','muted','逐科室处理；货位或请购关系不完整的科室会报告失败原因。'),confirm);
    dialog.append(heading,intro,target,picker,presets,packagePanel,error,progressArea,resultArea,footer);document.body.append(dialog);dialog.showModal();
    function setError(message){error.textContent=message;error.hidden=!message;}
    function controls(){
      close.disabled=running;departments.setDisabled(running||!!pendingRequest,running);confirm.disabled=running||(!pendingRequest&&(!products.length||!chosen.size||!options||!size.value||!consume.value));confirm.textContent=pendingRequest?'查询提交结果':'确定导入';
      size.disabled=consume.disabled=allow.disabled=overwrite.disabled=running||!!pendingRequest;
      for(const {button,name,ids} of categoryButtons){
        const matching=ids(),selected=matching.filter(id=>chosen.has(id)).length;
        const allSelected=matching.length>0&&selected===matching.length;
        button.textContent=(allSelected?'清空':'批量选择')+name+'（'+selected+'/'+matching.length+'）';
        button.disabled=running||!!pendingRequest||!matching.length;
      }
      for(const button of [close,confirm])button.setAttribute('aria-busy',String(running));
    }
    size.onchange=consume.onchange=controls;
    function renderJob(job){
      progressArea.hidden=false;progress.value=job.percent||0;phase.textContent=(job.current_department?job.current_department+' · ':'')+job.stage;progressLabel.textContent=job.percent+'% · 已处理 '+job.completed+' / '+job.total+' 个科室 · 可导入 '+job.eligible+' 种产品 · 过滤停用 '+job.disabled+' 种';resultArea.replaceChildren();
      if(job.results?.length){const table=el('table','dept-result-table'),header=el('tr');for(const text of ['科室','状态','结果','说明'])header.append(el('th','',text));table.append(header);for(const item of job.results){const tr=el('tr'),status={success:'成功',partial:'部分完成',failed:'失败',skipped:'跳过'}[item.status]||item.status;tr.append(el('td','',item.name),el('td','',status),el('td','','新增 '+item.imported+' / 已有 '+item.existing+' / 货位 '+item.maintained+' / 跳过 '+item.skipped),el('td','',item.message));table.append(tr);}resultArea.append(table);}
      if(job.package_total){resultArea.append(el('p','','单元包设置 '+job.package_completed+' / '+job.package_total));const table=el('table','dept-result-table');for(const item of job.package_results||[]){const tr=el('tr');tr.append(el('td','',item.spd_id+' '+item.name),el('td','','科室 '+item.departments),el('td','',item.message));table.append(tr);}resultArea.append(table);}
    }
    async function poll(){
      if(token!==generation||!jobID)return;retry.hidden=true;
      try{const job=await api('/api/dept-import/jobs/'+encodeURIComponent(jobID));if(token!==generation)return;setError('');renderJob(job);
        if(job.status==='completed'||job.status==='failed'){running=false;forget(account);controls();notify();if(!alerted){alerted=true;root.alert(summary(job));}return;}
        timer=setTimeout(poll,1200);
      }catch(e){if(token!==generation)return;if(e.status===401){root.alert('登录已失效，导入任务已停止继续提交，请核对原站已完成的操作。');destroy(true);showLogin(e.message);return;}if(e.status===404){running=false;forget(account);controls();setError(e.message);root.alert(e.message);return;}setError(e.message+'；任务可能仍在执行，请重新获取进度，勿重复提交。');retry.hidden=false;}
    }
    retry.onclick=poll;
    close.onclick=()=>{if(!running)destroy();};dialog.addEventListener('cancel',event=>{event.preventDefault();if(!running)destroy();});
    confirm.onclick=async()=>{
      if(running)return;if(!pendingRequest){if(!chosen.size||!products.length||!size.value||!consume.value)return;const requestID=root.crypto?.randomUUID?.()||Date.now().toString(36)+'-'+Math.random().toString(36).slice(2);pendingRequest={request_id:requestID,department_ids:Array.from(chosen),products,package:{size:size.value,consume_mode:Number(consume.value),allow_non_stock:!!allow.checked,overwrite:!!overwrite.checked}};}
      running=true;alerted=false;setError('');controls();notify();
      try{const job=await api('/api/dept-import/jobs',{method:'POST',body:JSON.stringify(pendingRequest)});if(token!==generation)return;jobID=job.id;pendingRequest=null;remember(account,jobID);departments.close();renderJob(job);poll();}
      catch(e){if(token!==generation)return;running=false;if(e.status===401){destroy(true);showLogin(e.message);return;}if(e.status&&e.status<500)pendingRequest=null;setError(e.message+(pendingRequest?'；再次点击将查询同一提交，不会重复创建任务。':''));controls();notify();}
    };
    async function load(){
      if(resumeID){running=true;picker.hidden=true;presets.hidden=true;packagePanel.hidden=true;confirm.hidden=true;controls();notify();poll();return;}
      controls();try{if(!options){const response=await api('/api/dept-import/departments');if(token!==generation)return;options=response.departments;}departments.setOptions(options);controls();}
      catch(e){if(token!==generation)return;if(e.status===401){destroy(true);showLogin(e.message);}else setError(e.message);}
    }
    notify();load();
  }
  root.DepartmentImport=Object.freeze({open,reset:()=>{destroy(true);options=null;owner=null;},isOpen:()=>!!dialog,isRunning:()=>running,resume:()=>{if(dialog)return;const account=typeof currentUser!=='undefined'?currentUser?.username:null;if(!account)return;const id=saved(account);if(id)open([],id);}});
})(globalThis);
