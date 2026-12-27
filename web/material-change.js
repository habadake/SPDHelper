'use strict';

globalThis.MaterialChange=(()=>{
  const groups=[
    ['批量启停',[['enable','启用'],['disable','停用']]],
    ['批量启停采购',[['purchase-on','启用'],['purchase-off','停用']]],
    ['批量启停计费',[['charge-on','可收费'],['charge-off','不可收费']]],
    ['批量设置临采',[['temporary-on','临采'],['temporary-off','常采']]],
    ['批量变更HIS编码',[['his-auto','自动降序分配'],['his-manual','手动填写']]],
    ['批量变更招标时间',[['tender','批量变更招标时间']]],
    ['批量设置骨科不备货',[['stock-off','可不备货'],['stock-on','备货入库']]]
  ];
  let menu=null,dialog=null,running=false;
  function closeMenu(){menu?.remove();menu=null;}
  document.addEventListener('pointerdown',event=>{if(menu&&!menu.contains(event.target))closeMenu();});
  document.addEventListener('contextmenu',event=>{if(!event.defaultPrevented)closeMenu();});
  document.addEventListener('keydown',event=>{if(event.key==='Escape')closeMenu();});
  window.addEventListener('resize',closeMenu);
  window.addEventListener('scroll',closeMenu,true);
  window.addEventListener('beforeunload',event=>{if(running){event.preventDefault();event.returnValue='';}});
  function openMenu(event,selected){
    closeMenu();if(dialog||!selected.length)return;
    menu=el('div','material-change-menu');menu.setAttribute('role','menu');
    for(const [label,actions] of groups){
      const group=el('div','material-change-group'),button=el('button','material-change-menu-item',label);button.type='button';
      if(actions.length===1){button.onclick=()=>openDialog(actions[0][0],label,selected);group.append(button);}
      else{
        button.append(el('span','material-change-arrow','›'));button.setAttribute('aria-haspopup','true');button.setAttribute('aria-expanded','false');
        const submenu=el('div','material-change-submenu');submenu.setAttribute('role','menu');
        for(const [operation,text] of actions){const item=el('button','material-change-menu-item',text);item.type='button';item.onclick=()=>openDialog(operation,label+' · '+text,selected);submenu.append(item);}
        button.onclick=()=>{const show=!group.classList.contains('expanded');for(const node of menu.querySelectorAll('.expanded')){node.classList.remove('expanded');node.firstChild.setAttribute('aria-expanded','false');}group.classList.toggle('expanded',show);button.setAttribute('aria-expanded',String(show));if(show)submenu.firstChild.focus();};
        group.append(button,submenu);
      }
      menu.append(group);
    }
    document.body.append(menu);const rect=menu.getBoundingClientRect();
    const x=Math.max(4,Math.min(event.clientX,innerWidth-rect.width-4));const y=Math.max(4,Math.min(event.clientY,innerHeight-rect.height-4));
    menu.style.left=x+'px';menu.style.top=y+'px';if(x+rect.width+180>innerWidth)menu.classList.add('submenu-left');
  }
  function post(path,body){return api('/api/materials/change/'+path,{method:'POST',body:JSON.stringify(body)});}
  function openDialog(operation,title,selected){
    closeMenu();if(dialog)return;
    const selections=selected.map(({spd_id,supplier_id})=>({spd_id:String(spd_id),supplier_id}));
    const isHIS=operation==='his-auto'||operation==='his-manual',manual=operation==='his-manual';
    const current=dialog=el('dialog','material-dialog material-change-dialog'+(isHIS?' his-change-dialog':'')),header=el('div','material-dialog-header'),heading=el('h2','',title),body=el('div','material-change-body'),footer=el('div','material-dialog-footer'),cancel=el('button','secondary','取消'),confirm=el('button','','确定');
    heading.id='material-change-title';current.setAttribute('aria-labelledby',heading.id);header.append(heading);footer.append(cancel,confirm);current.append(header,body,footer);document.body.append(current);
    cancel.type=confirm.type='button';confirm.disabled=true;
    const dismiss=()=>{if(running)return;current.close();current.remove();dialog=null;};cancel.onclick=dismiss;current.addEventListener('cancel',event=>{event.preventDefault();dismiss();});
    const summary=el('p','material-change-summary','正在核对选中耗材的当前状态…'),error=el('p','error-message'),fields=el('div','material-change-fields');error.setAttribute('role','alert');body.append(summary,error,fields);current.showModal();
    const remark=el('textarea');remark.rows=3;remark.maxLength=200;remark.required=true;remark.placeholder='请输入变更原因或备注（最多200字）';
    const remarkLabel=el('label','material-change-field');remarkLabel.append(el('span','','备注（必填）'),remark);
    const submitLabel=el('label','selection-toggle'),submit=el('input','selection-checkbox');submit.type='checkbox';submit.disabled=operation==='enable'||operation==='disable';submit.checked=!submit.disabled;submitLabel.append(submit,el('span','','直接提交'));
    if(submit.disabled)submitLabel.append(el('span','muted','启停变更单仅保存'));
    const date=el('input');date.type='date';date.required=true;
    const dateLabel=el('label','material-change-field');dateLabel.append(el('span','','招标日期'),date);
    (async()=>{
      let preview;try{preview=await post('preview',{operation,selections});}catch(e){if(dialog===current)error.textContent=e.message;return;}
      if(dialog!==current)return;
      const goods=preview.goods||[];summary.textContent=`已选 ${selected.length.toLocaleString()} 条，实际变更 ${goods.length.toLocaleString()} 种耗材，已过滤 ${preview.skipped||0} 条相同状态。`;
      if(!goods.length){error.textContent='没有需要变更的耗材。';return;}
      summary.append(el('span','muted',` 预计 ${Math.ceil(goods.length/100)} 张变更单`));
      const inputs=[];
      if(isHIS){
        const container=el('div','material-change-table-wrap'),table=el('table','material-change-table'),thead=el('thead'),head=el('tr'),tbody=el('tbody');
        for(const label of ['序号','物资ID','商品名称','规格型号','供应商','厂家','单位','单价','原HIS编码','变更后HIS编码'])head.append(el('th','',label));thead.append(head);table.append(thead,tbody);container.append(table);
        goods.forEach((good,index)=>{const row=el('tr');for(const value of [index+1,good.spd_id,good.name,good.specification,good.supplier,good.manufacturer,good.unit,good.price,good.old_value])row.append(el('td','',String(value??'')));const cell=el('td');if(manual){const input=el('input');input.value=good.new_value||'';input.maxLength=36;input.required=true;input.setAttribute('aria-label',`物资 ${good.spd_id} 新HIS编码`);inputs.push(input);cell.append(input);}else cell.textContent=good.new_value;row.append(cell);tbody.append(row);});fields.append(container);
      }
      if(operation==='tender')fields.append(dateLabel);
      fields.append(remarkLabel,submitLabel);confirm.disabled=false;remark.focus();
      confirm.onclick=async()=>{
        const note=remark.value.trim();if(!note){remark.reportValidity();error.textContent='请填写备注。';remark.focus();return;}
        if(operation==='tender'&&!date.value){date.reportValidity();return;}
        const targets=goods.map((good,index)=>({spd_id:good.spd_id,supplier_id:good.supplier_id,new_value:manual?inputs[index].value.trim():operation==='tender'?date.value:good.new_value||''}));
        if(isHIS){const codes=targets.map(g=>g.new_value.toUpperCase());if(codes.some(code=>!code)||(!manual&&new Set(codes).size!==codes.length)){error.textContent=manual?'HIS 编码不能为空。':'自动分配的 HIS 编码不能为空或重复。';return;}}
        const directSubmit=submit.checked&&!submit.disabled;
        error.textContent='';running=true;cancel.disabled=confirm.disabled=true;fields.hidden=true;fields.querySelectorAll('input,textarea').forEach(input=>input.disabled=true);
        summary.append(el('span','muted',directSubmit?' · 直接提交':' · 保存变更单'));
        const progress=el('progress','material-change-progress');progress.max=targets.length;progress.value=0;progress.setAttribute('aria-label','变更单处理进度');
        const progressText=el('p','material-change-summary'),results=el('ul','material-change-results');body.append(progress,progressText,results);progressText.setAttribute('aria-live','polite');
        let processed=0,success=0,skipped=0,failed=0;
        for(let start=0;start<targets.length;start+=100){
          const batch=targets.slice(start,start+100),number=start/100+1,payload={operation,selections:batch,remark:note,submit:directSubmit};
          progressText.textContent=`正在处理第 ${number} / ${Math.ceil(targets.length/100)} 张变更单（${processed} / ${targets.length}）`;
          try{
            let result=await post('submit',payload);
            if(result.warning){
              if(window.confirm(`第 ${number} 批保存前检查提示：\n${result.warning}\n\n是否继续保存？`))result=await post('submit',{...payload,accept_warning:true});
              else{skipped+=batch.length;results.append(el('li','muted',`第 ${number} 批已取消保存（${batch.length} 条）`));processed+=batch.length;progress.value=processed;continue;}
            }
            success+=result.count||0;skipped+=result.skipped||0;
            results.append(el('li',result.number_pending?'error-message':'',result.count?`第 ${number} 张：${result.bill_id||'单号待核对'}，${result.count} 条，${result.skipped||0} 条跳过`:`第 ${number} 批：无须建单，${result.skipped||0} 条跳过`));
          }catch(e){failed+=batch.length;results.append(el('li','error-message',`第 ${number} 批（${batch.length} 条）：${e.message}。后续批次已停止，请核对业务结果。`));processed+=batch.length;progress.value=processed;break;}
          processed+=batch.length;progress.value=processed;
        }
        const remaining=targets.length-processed;progressText.textContent=`处理结束 · 已建单 ${success} 条，跳过 ${skipped} 条，失败或待核对 ${failed} 条，未处理 ${remaining} 条。`;
        running=false;cancel.disabled=false;cancel.textContent='关闭';confirm.hidden=true;cancel.focus();
      };
    })();
  }
  return Object.freeze({openMenu,isRunning:()=>running});
})();
