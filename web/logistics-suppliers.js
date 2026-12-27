'use strict';

function renderLogisticsSuppliers(content) {
  const url='/api/logistics/suppliers/manage';
  const add=el('button','','新增');
  add.type='button';
  const grid=new LayoutTable('logistics-suppliers',[
    ['code','供应商编码',150,true],['name','供应商名称',360,true],
    ['created','创建时间',185],['status','状态',90]
  ],[
    ['启用',(row,button)=>change(row,button,'enable'),row=>row.status==='停用','bill-approve-button'],
    ['停用',(row,button)=>change(row,button,'disable'),row=>row.status==='启用']
  ],{showSelectAll:false,primaryButton:add});
  const retry=el('button','secondary','重新加载');
  retry.hidden=true;
  retry.onclick=()=>reload();
  grid.error.setAttribute('role','status');
  grid.controls.append(retry);
  content.append(grid.root);

  async function reload(page=1,saved=false) {
    grid.root.inert=true;
    grid.error.textContent='';
    retry.hidden=true;
    try {
      const [data]=await Promise.all([api(url),grid.ready]);
      if(!content.isConnected)return;
      grid.setRows(data.rows.map(row=>({
        ...row,status:row.status==='1'?'启用':row.status==='0'?'停用':'未知'
      })),null,page);
      if(page===1)grid.wrap.scrollTop=0;
    } catch(e) {
      if(!content.isConnected)return;
      if(e.status===401){showLogin(e.message);return;}
      grid.setRows([]);
      grid.error.textContent=(saved?'操作已成功，刷新列表失败。':'')+e.message;
      retry.hidden=false;
    } finally {grid.root.inert=false;}
  }

  async function change(row,button,action) {
    if(grid.root.inert||!window.confirm('确定'+button.textContent+'后勤供应商“'+row.name+'”（'+row.code+'）？'))return;
    grid.root.inert=true;
    button.setAttribute('aria-busy','true');
    try {
      await api(url,{method:'POST',body:JSON.stringify({action,id:row.id})});
      if(content.isConnected)await reload(grid.pagination.page,true);
    } catch(e) {
      if(!content.isConnected)return;
      if(e.status===401){showLogin(e.message);return;}
      grid.error.textContent=e.message;
      retry.hidden=false;
    } finally {
      button.removeAttribute('aria-busy');
      grid.root.inert=false;
    }
  }

  add.onclick=()=>{
    const dialog=el('dialog','material-dialog supplier-create'),form=el('form');
    const header=el('div','material-dialog-header'),title=el('h2','','新增后勤供应商');
    title.id='supplier-create-title';
    dialog.setAttribute('aria-labelledby',title.id);
    header.append(title);
    const field=el('div','filter-field'),label=el('label','','供应商名称'),name=el('input');
    label.htmlFor=name.id='supplier-create-name';
    name.required=true;
    name.placeholder='请输入供应商名称';
    const error=el('div','error-message');
    error.setAttribute('role','alert');
    field.append(label,name,error);
    const footer=el('div','material-dialog-footer');
    const cancel=el('button','secondary','取消'),submit=el('button','','新增');
    cancel.type='button';
    submit.type='submit';
    footer.append(cancel,submit);
    form.append(header,field,footer);
    dialog.append(form);
    content.append(dialog);
    function close() {dialog.close();dialog.remove();}
    cancel.onclick=close;
    dialog.oncancel=e=>{e.preventDefault();if(!submit.disabled)close();};
    name.oninput=()=>{error.textContent='';};
    form.onsubmit=async e=>{
      e.preventDefault();
      if(submit.disabled)return;
      const value=name.value.trim();
      if(!value){error.textContent='请填写供应商名称';name.focus();return;}
      name.disabled=cancel.disabled=submit.disabled=true;
      submit.setAttribute('aria-busy','true');
      try {
        await api(url,{method:'POST',body:JSON.stringify({action:'create',name:value})});
        close();
        if(content.isConnected)await reload(1,true);
      } catch(e) {
        if(!content.isConnected)return;
        if(e.status===401){close();showLogin(e.message);return;}
        error.textContent=e.message;
        name.disabled=cancel.disabled=submit.disabled=false;
        submit.removeAttribute('aria-busy');
        name.focus();
      }
    };
    dialog.showModal();
    name.focus();
  };
  reload();
}
