'use strict';
function preferenceKey(name,account=currentUser?.username){return account?'spdhelper_'+name+'_'+encodeURIComponent(account):null;}
function readPreference(name){
  const key=preferenceKey(name);if(!key)return null;
  try{const entry=String(document.cookie||'').split(';').map(cookie=>cookie.trim()).find(cookie=>cookie.startsWith(key+'='));if(!entry)return null;const value=entry.slice(key.length+1);return JSON.parse(value==='local'?localStorage.getItem(key):decodeURIComponent(value));}catch{return null;}
}
function writePreference(name,value){
  const key=preferenceKey(name);if(!key)return;
  try{const json=JSON.stringify(value);let encoded=encodeURIComponent(json);if(key.length+encoded.length>3500){localStorage.setItem(key,json);encoded='local';}else{globalThis.localStorage?.removeItem(key);}document.cookie=key+'='+encoded+'; Max-Age=31536000; Path=/; SameSite=Lax';}catch{}
}
function restoreMaterialPreferences(){
  const saved=readPreference('materials');if(!saved||!saved.draft)return;
  const draft=MaterialData.defaults();
  for(const key of ['keyword','manufacturer','certificate','tender_code','his_code','supplier_id','pur_mode','enabled','purchasable','temporary','volume'])if(typeof saved.draft[key]==='string')draft[key]=saved.draft[key];
  if(['20','50','100','200'].includes(saved.draft.page_size))draft.page_size=saved.draft.page_size;
  materialState.draft=draft;materialState.page=Number.isSafeInteger(saved.page)&&saved.page>0?saved.page:1;
}
function saveMaterialPreferences(){writePreference('materials',{draft:materialState.draft,page:materialState.page});}

const materialState = {
    draft: MaterialData.defaults(),
    data: null,
    indexes: [],
    page: 1,
    busy: false,
    exporting: false,
    error: '',
    note: '',
    match: null,
    epoch: 0,
    refresh: null,
    suppliers: null,
    supplierPromise: null,
    account: null,
    initializing: null,
    selected: new Set(),
    selectionScope: null,
    selectionRefresh: null,
    layout: MaterialData.defaultLayout(),
    layoutReady: false,
    layoutPromise: null,
    layoutSave: Promise.resolve(),
    layoutError: ''
};
function materialPageIndexes(){const size=Number(materialState.draft.page_size||50);return materialState.indexes.slice((materialState.page-1)*size,materialState.page*size);}

function materialSelectionVersion() {
    const data = materialState.data;
    return data?.fetched_at && !materialState.match ? JSON.stringify([data.fetched_at, data.refreshed_at || null, data.rows.length, materialState.selectionScope]) : null;
}
function saveMaterialSelection(){
  const key=preferenceKey('material_selection');if(!key)return;
  try{const version=materialSelectionVersion();if(version&&materialState.selected.size)globalThis.sessionStorage?.setItem(key,JSON.stringify({version,indexes:[...materialState.selected]}));else globalThis.sessionStorage?.removeItem(key);}catch{}
}
function restoreMaterialSelection(){
  try{const saved=JSON.parse(globalThis.sessionStorage?.getItem(preferenceKey('material_selection'))||'null');if(!saved||saved.version!==materialSelectionVersion()||!Array.isArray(saved.indexes))return;const available=new Set(materialState.indexes);materialState.selected=new Set(saved.indexes.filter(index=>available.has(index)));}catch{}
}
function setMaterialSelection(indexes,selected){for(const index of indexes){if(selected)materialState.selected.add(index);else materialState.selected.delete(index);}saveMaterialSelection();materialState.selectionRefresh?.();}
function clearMaterialSelection(){materialState.selected.clear();saveMaterialSelection();materialState.selectionRefresh?.();}
globalThis.MaterialSelection=Object.freeze({
  getSelectedRows:()=>Array.from(materialState.selected).sort((a,b)=>a-b).filter(index=>materialState.data?.rows[index]).map(index=>({index,spd_id:materialState.data.rows[index][0],supplier_id:materialState.data.supplier_ids[index],row:[...materialState.data.rows[index]],values:Object.fromEntries(materialState.data.columns.map((column,i)=>[column,materialState.data.rows[index][i]]))})),
  getSelectedIDs:()=>Array.from(new Set(Array.from(materialState.selected).map(index=>materialState.data?.rows[index]?.[0]).filter(id=>id!==undefined))),
  clear:clearMaterialSelection,
  selectPage:(selected=true)=>{if(!materialState.busy)setMaterialSelection(materialPageIndexes(),selected);},
  selectAll:(selected=true)=>{if(!materialState.busy)setMaterialSelection(materialState.indexes,selected);},
  setSelected:(index,selected=true)=>{if(materialState.busy||!materialState.indexes.includes(index))return false;setMaterialSelection([index],selected);return true;}
});
function resetMaterials(){
  globalThis.DepartmentImport?.reset();
  materialState.epoch++;
    Object.assign(materialState, {
        draft: MaterialData.defaults(),
        data: null,
        indexes: [],
        page: 1,
        busy: false,
        exporting: false,
        error: '',
        note: '',
        match: null,
        refresh: null,
        suppliers: null,
        supplierPromise: null,
        account: null,
        initializing: null,
        selected: new Set(),
        selectionScope: null,
        selectionRefresh: null,
        layout: MaterialData.defaultLayout(),
        layoutReady: false,
        layoutPromise: null,
        layoutSave: Promise.resolve(),
        layoutError: ''
    });
}
function createFilterLock(panel,cookieName){
  const label=el('label','selection-toggle filter-lock'),checkbox=el('input','selection-checkbox');
  checkbox.type='checkbox';
  checkbox.checked=String(document.cookie||'').split(';').some(cookie=>cookie.trim()===cookieName+'=1');
  const sync=()=>panel.classList.toggle('filter-locked',checkbox.checked);
  sync();
  checkbox.onchange=()=>{
    sync();
    document.cookie=cookieName+'='+(checkbox.checked?'1':'0')+'; Max-Age=31536000; Path=/; SameSite=Lax';
  };
  label.append(checkbox,el('span','','锁定'));
  return label;
}
function renderMaterials(content){
  if(materialState.account!==currentUser?.username)restoreMaterialPreferences();
  const state=materialState,root=el('div','materials-page'),panel=el('section','panel filter-panel'),heading=el('div','panel-heading');heading.tabIndex=0;
  const actions=el('div','filter-actions'),refreshButton=el('button','','刷新'),fullRefreshButton=el('button','','全量刷新'),reset=el('button','secondary','重置');
  const lockLabel=createFilterLock(panel,'spdhelper_filter_locked');
  refreshButton.type=fullRefreshButton.type=reset.type='button';actions.append(refreshButton,fullRefreshButton);heading.append(el('h2','','筛选条件'),actions,lockLabel,reset);panel.append(heading);
  const form=el('form','material-filters'),textFields=[];
  for(const [name,label,placeholder] of [['keyword','ID / 名称 / 规格','输入 SPD ID、名称或规格'],['manufacturer','厂家','输入厂家名称'],['certificate','注册证','输入注册证号'],['tender_code','招采子编码','输入省平台编码'],['his_code','HIS编码','输入 HIS 编码']]){
    const group=el('div','filter-field'),input=el('input');input.id='filter-'+name;input.name=name;input.placeholder=placeholder;input.maxLength=500;input.value=state.draft[name]||'';
    const labelNode=el('label','',label);labelNode.htmlFor=input.id;group.append(labelNode,input);textFields.push(group);
  }
  const supplier=createSupplierPicker({
    initial:state.draft.supplier_id,
      onChange: applyFilters,
    async load(){
      if(state.suppliers)return state.suppliers;
      const epoch=state.epoch;
      try {
        state.supplierPromise??=api('/api/materials/suppliers');
        const data=await state.supplierPromise;
        if(epoch===state.epoch)state.suppliers=data.suppliers;
        return data.suppliers;
      } finally {if(epoch===state.epoch)state.supplierPromise=null;}
    }
  });
  form.append(textFields[0],supplier.group,...textFields.slice(1));
  const statusFilters=el('div','status-filters');
  for(const [name,label] of [['pur_mode','物资类型'],['enabled','启用'],['purchasable','是否采购'],['temporary','是否临采'],['volume','是否带量']]){
      const group = el('div', 'filter-field'), select = el('select');
      select.id = 'filter-' + name;
      select.name = name;
    const choices=name==='pur_mode'?[['','全部'],['10','低值'],['20','高值'],['60','试剂']]:[['','全部'],['yes','是'],['no','否']];
    for(const [value,text] of choices){const option=el('option','',text);option.value=value;select.append(option);}select.value=state.draft[name]||'';
    const title=el('label','',label);title.htmlFor=select.id;group.append(title,select);statusFilters.append(group);
  }
    form.append(statusFilters, el('span', 'muted filter-hint', '条件即时本地筛选'));
    panel.append(form);
    root.append(panel);
  const message=el('div','material-message');message.setAttribute('role','status');
    const results = el('section', 'panel material-results'), summary = el('span', 'result-summary', '查询结果'),
        exportButton = el('button', 'export-button', '导出耗材目录');
    exportButton.type = 'button';
    summary.setAttribute('role', 'status');
  const selectionBar=el('div','material-selection-bar'),pageSelect=el('input','selection-checkbox'),allSelect=el('input','selection-checkbox'),selectedLabel=el('span','selection-summary'),clearSelection=el('button','secondary','清空选择');
    const matchButton = el('button', 'secondary', '匹配表格'), clearMatch = el('button', 'secondary', '清除匹配'),
        matchFile = el('input');
    matchButton.type = clearMatch.type = 'button';
    matchFile.type = 'file';
    matchFile.accept = '.xlsx,.xls';
    matchFile.hidden = true;
    matchButton.onclick = () => matchFile.click();
    clearMatch.onclick = () => {
        state.match = null;
        state.selected.clear();
        applyLocal();
    };
    matchFile.onchange = async () => {
        const file = matchFile.files[0];
        matchFile.value = '';
        if (!file || state.busy) return;
        const epoch = state.epoch;
        state.busy = true;
        state.error = '';
        notify();
        try {
            if (!/\.xlsx?$/i.test(file.name)) throw new Error('请选择 .xlsx 或 .xls 格式的 Excel 文件');
            const bytes = await file.arrayBuffer();
            if (epoch !== state.epoch) return;
            const match = MaterialData.readMatchIDs(bytes, XLSX);
            const fresh = await api('/api/materials/snapshot');
            if (epoch !== state.epoch) return;
            if (!MaterialData.valid(fresh)) throw new Error('耗材数据不完整，请重试');
            state.data = MaterialData.normalizeCodes({...fresh, complete: true});
            state.match = match;
            state.selected.clear();
            state.note = '';
            await saveCache(state.account, epoch);
        } catch (error) {
            if (epoch !== state.epoch) return;
            if (error.status === 401) showLogin(error.message);
            else state.error = error.message;
        } finally {
            if (epoch === state.epoch) {
                state.busy = false;
                if (!state.error) applyLocal(); else notify();
            }
        }
    };
  pageSelect.type=allSelect.type='checkbox';pageSelect.id='select-material-page';allSelect.id='select-material-all';clearSelection.type='button';selectedLabel.setAttribute('aria-live','polite');
  for(const [checkbox,text] of [[pageSelect,'单页全选'],[allSelect,'全表全选']]){const label=el('label','selection-toggle');label.append(checkbox,el('span','',text));selectionBar.append(label);}
  const importDepartments=el('button','dept-import-button','批量导入科室');importDepartments.type='button';importDepartments.onclick=()=>{if(!importDepartments.disabled)globalThis.DepartmentImport?.open(MaterialSelection.getSelectedRows());};
  const layoutButton=el('button','secondary','字段设置'),layoutStatus=el('span','error-message');layoutButton.type='button';layoutStatus.setAttribute('role','status');
    allSelect.title = '选择当前筛选结果的全部记录（跨页）';
    selectionBar.append(selectedLabel, matchFile, matchButton, clearSelection, clearMatch, summary, el("span", "layout-toolbar-spacer"), importDepartments, layoutButton, exportButton, layoutStatus);
    results.append(selectionBar);
  const tableArea=el('div','material-table-area');tableArea.tabIndex=0;tableArea.setAttribute('aria-label','耗材查询结果，可左右滚动查看全部字段');results.append(tableArea);
  const pager=new TablePagination({mode:'local',pageSize:Number(state.draft.page_size||50),onChange:(page,size)=>{state.page=page;state.draft.page_size=String(size);notify();}});
  const pageSize=pager.pageSize,cacheLabel=el('span');pager.info.replaceChildren(cacheLabel,message);
  results.append(pager.root);root.append(results);content.append(root);
    const readFilters=()=>({...Object.fromEntries(new FormData(form)),supplier_id:supplier.value,page_size:pageSize.value});
  const renderedSelection=new Map();let headerSelect=null;
  const copyButton=el('button','cell-copy-button','复制');copyButton.type='button';copyButton.setAttribute('aria-label','复制单元格内容');
  let copyCell=null,copyValue='';
  function hideCellCopy(){copyButton.remove();copyCell=null;copyValue='';}
  function enableCellCopy(cell,value){
    cell.onmouseenter=()=>{copyCell=cell;copyValue=value;copyButton.textContent='复制';cell.append(copyButton);};
    cell.onmouseleave=()=>{if(copyCell===cell)hideCellCopy();};
  }
  copyButton.onblur=hideCellCopy;
  copyButton.onmousedown=e=>e.preventDefault();
  copyButton.onclick=async e=>{
    e.stopPropagation();const cell=copyCell,value=copyValue;if(!cell)return;
    try{
      try{if(!globalThis.navigator?.clipboard?.writeText)throw new Error('Clipboard API unavailable');await navigator.clipboard.writeText(value);}
      catch{
        const textarea=el('textarea','clipboard-fallback');textarea.value=value;textarea.setAttribute('readonly','');document.body.append(textarea);
        try{textarea.select();if(!document.execCommand('copy'))throw new Error('Copy failed');}finally{textarea.remove();}
      }
      if(copyCell===cell)copyButton.textContent='已复制';
    }catch{if(copyCell===cell)copyButton.textContent='复制失败';}
  };
  function syncSelection(){
    const visible=materialPageIndexes(),pageCount=visible.reduce((n,index)=>n+Number(state.selected.has(index)),0),total=state.indexes.length,selected=state.selected.size;
    pageSelect.checked=visible.length>0&&pageCount===visible.length;pageSelect.indeterminate=pageCount>0&&pageCount<visible.length;pageSelect.disabled=state.busy||!visible.length;
    allSelect.checked=total>0&&selected===total;allSelect.indeterminate=selected>0&&selected<total;allSelect.disabled=state.busy||!total;
    if(headerSelect){headerSelect.checked=pageSelect.checked;headerSelect.indeterminate=pageSelect.indeterminate;headerSelect.disabled=pageSelect.disabled;}
    selectedLabel.textContent='已选择 '+selected.toLocaleString()+' / '+total.toLocaleString()+' 条';clearSelection.disabled=state.busy||selected===0;
    exportButton.textContent=state.exporting?'正在生成 XLSX…':selected?'导出选中内容':'导出耗材目录';
    importDepartments.disabled=state.busy||selected===0||!!globalThis.DepartmentImport?.isOpen();
    clearSelection.setAttribute('aria-busy',String(state.busy));
    importDepartments.setAttribute('aria-busy',String(state.busy||!!globalThis.DepartmentImport?.isRunning()));
    for(const [index,{checkbox,tr,statusClass}] of renderedSelection){checkbox.checked=state.selected.has(index);checkbox.disabled=state.busy;tr.className=[statusClass,checkbox.checked?'selected-row':''].filter(Boolean).join(' ');tr.setAttribute('aria-selected',String(checkbox.checked));}
  }
  pageSelect.onchange=()=>MaterialSelection.selectPage(pageSelect.checked);allSelect.onchange=()=>MaterialSelection.selectAll(allSelect.checked);clearSelection.onclick=()=>{if(!state.busy)clearMaterialSelection();};
  function notify(){state.refresh?.();}
  function syncLayoutStatus(){layoutStatus.textContent=state.layoutError;layoutStatus.hidden=!state.layoutError;}
  function sortResults(){
    if(state.data)state.indexes=MaterialData.sortedIndexes(state.data,state.indexes.sort((a,b)=>a-b),state.layout);
  }
  async function loadLayout(){
    if(state.layoutReady)return;
    const epoch=state.epoch;
    if(!state.layoutPromise)state.layoutPromise=api('/api/materials/layout');
    try{const saved=await state.layoutPromise;if(epoch!==state.epoch)return;state.layout=MaterialData.normalizeLayout(saved);state.layoutReady=true;state.layoutError='';sortResults();}
    catch(error){if(epoch!==state.epoch)return;if(error.status===401)showLogin(error.message);else state.layoutError='字段配置读取失败，请点击字段设置重试';}
    finally{if(epoch===state.epoch){state.layoutPromise=null;notify();}}
  }
  function changeLayout(layout,resetPage=false){
    const previous=state.layout;state.layout=MaterialData.normalizeLayout(layout);if(resetPage)state.page=1;
    if(previous.sort!==state.layout.sort||previous.direction!==state.layout.direction)sortResults();
    state.layoutError='';notify();
    const epoch=state.epoch,body=JSON.stringify(state.layout);
    state.layoutSave=state.layoutSave.then(async()=>{
      if(epoch!==state.epoch)return;
      try{await api('/api/materials/layout',{method:'PUT',body,keepalive:true});if(epoch===state.epoch){state.layoutError='';if(root.isConnected)syncLayoutStatus();else notify();}}
      catch(error){if(epoch!==state.epoch)return;if(error.status===401)showLogin(error.message);else{state.layoutError='字段配置保存失败，请重新设置后保存';if(root.isConnected)syncLayoutStatus();else notify();}}
    });
  }
  function sortColumn(column){
    if(!state.layoutReady||state.busy)return;
    const layout={...state.layout};
    if(layout.sort!==column){layout.sort=column;layout.direction='asc';}
    else if(layout.direction==='asc')layout.direction='desc';
    else{layout.sort=-1;layout.direction='';}
    changeLayout(layout,true);
  }
  function columnWidth(column,layout=state.layout){return layout.widths[column]||({7:220,8:200,15:200,16:220,17:180,18:210,21:150,22:150,23:150,24:160,25:180}[column]||120);}
  function moveColumn(layout,from,to){
    if(from===0||to===0||!layout.order.includes(from)||!layout.order.includes(to))return layout;
    const order=layout.order.filter(column=>column!==from);order.splice(layout.order.indexOf(to),0,from);
    return {...layout,order};
  }
  function showLayoutDialog(){
    if(!state.layoutReady||!state.data)return;
    let draft=MaterialData.normalizeLayout(state.layout);
    const dialog=el('dialog','material-dialog layout-dialog'),title=el('h2','','字段设置'),header=el('div','material-dialog-header'),list=el('div','layout-list'),footer=el('div','material-dialog-footer');
    const close=el('button','secondary','取消'),restore=el('button','secondary','恢复默认'),confirm=el('button','','确定');
    close.type=restore.type=confirm.type='button';title.id='material-layout-title';dialog.setAttribute('aria-labelledby',title.id);header.append(title);footer.append(restore,close,confirm);dialog.append(header,list,footer);root.append(dialog);
    const dismiss=()=>{dialog.close();dialog.remove();};dialog.addEventListener('cancel',e=>{e.preventDefault();dismiss();});close.onclick=dismiss;
    function draw(){
      list.replaceChildren();
      for(const [position,column] of draft.order.entries()){
        const row=el('div','layout-row'),label=el('label','selection-toggle'),check=el('input','selection-checkbox'),width=el('input','layout-width'),up=el('button','secondary','↑'),down=el('button','secondary','↓');
        const statusField=MaterialData.statusColumn(column);
        check.type='checkbox';check.checked=!draft.hidden.includes(column);check.disabled=statusField||(check.checked&&MaterialData.tableColumns(draft).length===1);
        if(statusField)label.title='通过行状态及 HIS 编码印章显示，导出时保留该字段';
        label.append(check,el('span','',state.data.columns[column]));width.type='number';width.min='80';width.max='800';width.step='1';width.value=String(columnWidth(column,draft));width.setAttribute('aria-label',state.data.columns[column]+'宽度（像素）');
        up.type=down.type='button';up.disabled=position<=1;down.disabled=position===0||position===draft.order.length-1;up.setAttribute('aria-label','上移'+state.data.columns[column]);down.setAttribute('aria-label','下移'+state.data.columns[column]);
        check.onchange=()=>{if(statusField)return;draft.hidden=check.checked?draft.hidden.filter(i=>i!==column):[...draft.hidden,column];draw();};
        width.onchange=()=>{const value=Math.min(800,Math.max(80,Math.round(Number(width.value)||columnWidth(column,draft))));draft.widths[column]=value;width.value=String(value);};
        up.onclick=()=>{if(up.disabled)return;draft=moveColumn(draft,column,draft.order[position-1]);draw();};down.onclick=()=>{if(down.disabled)return;draft=moveColumn(draft,column,draft.order[position+1]);draw();};
        row.append(label,width,el('span','muted','px'),up,down);list.append(row);
      }
    }
    restore.onclick=()=>{draft=MaterialData.defaultLayout();draw();};confirm.onclick=()=>{dismiss();changeLayout(draft,draft.sort!==state.layout.sort||draft.direction!==state.layout.direction);};draw();dialog.showModal();
  }
  layoutButton.onclick=async()=>{if(!state.layoutReady)await loadLayout();if(root.isConnected)showLayoutDialog();};
  async function showHistory(row,supplierID){
    const dialog=el('dialog','material-dialog material-history-dialog'),header=el('div','material-dialog-header'),title=el('h2','','变更记录 · '+row[0]+' '+row[7]),content=el('div','history-content'),status=el('div','muted','正在加载全部变更记录…'),footer=el('div','material-dialog-footer'),close=el('button','secondary','关闭');
    close.type='button';title.id='material-history-title';dialog.setAttribute('aria-labelledby',title.id);status.setAttribute('role','status');header.append(title);content.append(status);footer.append(close);dialog.append(header,content,footer);root.append(dialog);
    const dismiss=()=>{dialog.close();dialog.remove();};close.onclick=dismiss;dialog.addEventListener('cancel',e=>{e.preventDefault();dismiss();});dialog.showModal();
    const types={10:'是否启用',20:'是否采购',30:'是否临采',40:'采购模式',50:'是否收费',60:'是否激活',64:'原因备注修改',70:'产品信息审核是否提交',80:'HIS编码修改',81:'医保编码修改',90:'是否计入成本',100:'采购类型',110:'调价',120:'变更二级供应商',130:'变更供应商',140:'HRP编码修改',114:'阳光平台组件编码修改'};
    const modes={10:'低值',20:'高值',25:'高值',30:'办公用品',35:'捐赠物资',40:'手术包',50:'灭菌包',60:'试剂'};
    function format(type,value){if(value==null)return '';if(type===40)return modes[value]||String(value);if([64,80,81,110,114,120,130,140].includes(type)||!types[type])return String(value);return String(value)==='1'?'是':String(value)==='0'?'否':String(value);}
    try{
      const result=await api('/api/materials/history?'+new URLSearchParams({spd_id:row[0],supplier_id:supplierID}));
      if(!dialog.isConnected)return;
      const records=result.records;status.textContent=records.length?'共 '+records.length+' 条变更记录':'暂无变更记录';
      if(!records.length)return;
      const scroll=el('div','history-table-scroll'),table=el('table','history-table'),thead=el('thead'),head=el('tr'),body=el('tbody');
      for(const label of ['序号','操作时间','操作人','操作','原内容','变更后内容','备注'])head.append(el('th','',label));thead.append(head);table.append(thead,body);
      records.forEach((record,index)=>{const tr=el('tr'),type=Number(record.type);for(const value of [index+1,record.logDatetime,record.ename,types[type]||record.type,format(type,record.oldValue),format(type,record.newValue),record.remark])tr.append(el('td','',String(value??'')));body.append(tr);});
      scroll.append(table);content.append(scroll);
    }catch(error){if(error.status===401){dismiss();showLogin(error.message);}else if(dialog.isConnected){status.className='error-message';status.textContent=error.message;}}
  }
  function buildTableHeader(table,head,columns){
    const layoutWidths=new TableColumnWidths(table,tableArea),widths=new Map();
    for(const width of [76,48])layoutWidths.add(width);
    for(const column of columns)widths.set(column,layoutWidths.add(columnWidth(column),true));
    layoutWidths.addActionColumn();table.append(layoutWidths.group);
    let dragged=null;
    for(const column of columns){
      const name=state.data.columns[column],th=el('th','data-column'),button=el('button','column-sort',name),handle=el('span','column-resize');
      th.scope='col';button.type='button';button.disabled=!state.layoutReady||state.busy;button.title=name+(column===0?'（点击排序）':'（点击排序，拖动调整顺序）');
      if(state.layout.sort===column){button.append(el('span','sort-arrow',state.layout.direction==='asc'?'▲':'▼'));th.setAttribute('aria-sort',state.layout.direction==='asc'?'ascending':'descending');}else th.setAttribute('aria-sort','none');
      button.onclick=()=>sortColumn(column);th.draggable=column!==0&&state.layoutReady&&!state.busy;
      th.ondragstart=e=>{if(!th.draggable){e.preventDefault();return;}dragged=column;e.dataTransfer.effectAllowed='move';e.dataTransfer.setData('text/plain',String(column));};
      th.ondragover=e=>{if(column!==0&&dragged!==null&&dragged!==0&&dragged!==column){e.preventDefault();e.dataTransfer.dropEffect='move';th.classList.add('column-drop-target');}};
      th.ondragleave=()=>th.classList.remove('column-drop-target');th.ondragend=()=>{dragged=null;th.classList.remove('column-drop-target');};
      th.ondrop=e=>{e.preventDefault();th.classList.remove('column-drop-target');if(column!==0&&dragged!==null&&dragged!==0&&dragged!==column)changeLayout(moveColumn(state.layout,dragged,column));dragged=null;};
      handle.title='拖动调整列宽';handle.setAttribute('aria-hidden','true');
      handle.onpointerdown=e=>{
        if(!state.layoutReady||state.busy||e.button!==0)return;
        e.preventDefault();e.stopPropagation();th.draggable=false;handle.setPointerCapture(e.pointerId);
        const startX=e.clientX,startWidth=columnWidth(column);let width=startWidth;
        const preview=value=>{width=value;layoutWidths.resize(widths.get(column),width);};
        handle.onpointermove=event=>preview(Math.max(80,Math.min(800,Math.round(startWidth+event.clientX-startX))));
        const finish=commit=>{handle.onpointermove=handle.onpointerup=handle.onpointercancel=null;th.draggable=column!==0&&state.layoutReady&&!state.busy;if(commit&&width!==startWidth)changeLayout({...state.layout,widths:{...state.layout.widths,[column]:width}});else preview(startWidth);};
        handle.onpointerup=()=>finish(true);handle.onpointercancel=()=>finish(false);
      };
      th.append(button,handle);head.append(th);
    }
    return layoutWidths;
  }
  function applyLocal(resetPage=true,restoreSelection=false){
    state.error='';if(resetPage)state.page=1;
    const scope=JSON.stringify(Object.entries(state.draft).filter(([key,value])=>!['page','page_size'].includes(key)&&String(value).trim()!=='').sort(([a],[b])=>a.localeCompare(b)));
    if(scope!==state.selectionScope){state.selected.clear();state.selectionScope=scope;}
      try {
          let indexes = [];
          if (state.data && state.match) {
              const match = MaterialData.matchIndexes(state.data, state.match.ids);
              indexes = match.indexes;
              state.match.unmatched = match.unmatched;
          } else if (state.data) indexes = MaterialData.indexes(state.data, state.draft);
          state.indexes = state.data ? MaterialData.sortedIndexes(state.data, indexes, state.layout) : [];
      } catch (e) {
          state.indexes = [];
          state.error = e.message;
      }
    if(restoreSelection)restoreMaterialSelection();
    if(state.data)saveMaterialSelection();
    notify();
  }
  function update(){
    refreshButton.disabled=fullRefreshButton.disabled=state.busy||!state.data;reset.disabled=state.busy;refreshButton.textContent=state.busy?'正在加载…':'刷新';
      matchButton.disabled = clearMatch.disabled = state.busy;
      clearMatch.hidden = !state.match;
    exportButton.disabled=state.busy||state.exporting||!!state.error||!state.indexes.length;
    layoutButton.disabled=state.busy||!state.data||!!state.layoutPromise;syncLayoutStatus();
    for(const button of [refreshButton,fullRefreshButton,reset])button.setAttribute('aria-busy',String(state.busy));
    exportButton.setAttribute('aria-busy',String(state.busy||state.exporting));
      message.className = 'material-message' + (state.error ? ' error-message' : '');
      message.textContent = state.error || (state.busy ? '正在加载耗材，请稍候…' : state.note);
      message.hidden = !message.textContent;
    const total=state.indexes.length,size=Number(state.draft.page_size||50),pages=Math.max(1,Math.ceil(total/size));if(state.data)state.page=Math.min(state.page,pages);saveMaterialPreferences();
    summary.textContent=state.data?'查询结果 · '+total.toLocaleString()+' 条 / 缓存 '+state.data.rows.length.toLocaleString()+' 条':'查询结果';pager.update(state.page,total,state.busy||!state.data);pager.info.replaceChildren(cacheLabel,message);
      if (state.match) {
          const {ids, unmatched, invalidCells} = state.match;
          summary.textContent = '表格匹配 · 命中 ' + (ids.size - unmatched).toLocaleString() + ' 个 ID / ' + total.toLocaleString() + ' 条耗材 · 未匹配 ' + unmatched.toLocaleString() + ' 个 ID';
          if (invalidCells) summary.textContent += ' · 已跳过 ' + invalidCells.toLocaleString() + ' 个无效单元格';
      }
    const stamp=state.data?.fetched_at;cacheLabel.textContent=state.data?'全量缓存：'+(stamp?new Date(stamp).toLocaleString():'已加载')+(state.data.refreshed_at?'；范围刷新：'+new Date(state.data.refreshed_at).toLocaleString():''):'';

    const scrollLeft=tableArea.scrollLeft||0,scrollTop=tableArea.scrollTop||0;
    hideCellCopy();tableArea.replaceChildren();renderedSelection.clear();headerSelect=null;syncSelection();
    if(!state.data||!total){tableArea.append(el('div','table-empty',state.data?'没有找到符合条件的耗材':state.busy?'正在加载全量耗材…':'尚未加载耗材，请重试。'));if(!state.busy&&!state.data){const retry=el('button','','重新加载');retry.type='button';retry.onclick=()=>initialize(true);tableArea.append(retry);}return;}
    const table=el('table','material-table'),thead=el('thead'),head=el('tr'),selectHead=el('th','selection-column');selectHead.scope='col';headerSelect=el('input','selection-checkbox');headerSelect.type='checkbox';headerSelect.setAttribute('aria-label','选择本页全部耗材');headerSelect.onchange=()=>MaterialSelection.selectPage(headerSelect.checked);selectHead.append(headerSelect);const rowNumberHead=el('th','row-number-column','序号');rowNumberHead.scope='col';head.append(rowNumberHead,selectHead);const columns=MaterialData.tableColumns(state.layout);const layoutWidths=buildTableHeader(table,head,columns);const actionHead=el('th','material-action-column');actionHead.append(el('span','table-action-content','操作'));actionHead.scope='col';head.append(actionHead);thead.append(head);table.append(thead);
    const body=el('tbody');let rowNumber=(state.page-1)*size+1;
    for(const index of pager.rows(state.indexes)){
      const row=state.data.rows[index],temporary=row[6]==='是',stopped=row[5]==='否';
      const statusClass=[temporary?'temporary-row':'',stopped?'stopped-row':''].filter(Boolean).join(' ');
      const tr=el('tr',statusClass),selectCell=el('td','selection-column'),checkbox=el('input','selection-checkbox'),numberCell=el('td','row-number-column',String(rowNumber++));checkbox.type='checkbox';checkbox.setAttribute('aria-label','选择耗材 '+row[0]+' '+row[7]);checkbox.onchange=()=>MaterialSelection.setSelected(index,checkbox.checked);selectCell.append(checkbox);enableCellCopy(numberCell,numberCell.textContent);tr.append(numberCell,selectCell);renderedSelection.set(index,{checkbox,tr,statusClass});
      tr.oncontextmenu=event=>{if(!state.busy&&state.selected.has(index)){event.preventDefault();MaterialChange.openMenu(event,MaterialSelection.getSelectedRows());}};
      for(const i of columns){
        const value=row[i],td=el('td','',value);td.title=value;
        if(i===11||i===12)td.className='number-cell';
        if([3,4,14,19].includes(i))td.replaceChildren(el('span',value==='是'?'flag-yes':'flag-no',value));
        if((i===1&&temporary)||(i===2&&stopped)){
          td.className='status-stamp-cell '+(i===1?'stamp-temporary':'stamp-stopped');
          td.replaceChildren(el('span','stamp-code',value));
          td.setAttribute('aria-label',value+' '+(i===1?'临采':'停采'));
        }
        enableCellCopy(td,value);tr.append(td);
      }
      const actionCell=el('td','material-action-column'),history=el('button','material-history-button','变更记录');history.type='button';history.onclick=()=>showHistory(row,state.data.supplier_ids[index]);const actionContent=el('div','table-action-content');actionContent.append(history);actionCell.append(actionContent);tr.append(actionCell);
      body.append(tr);
    }
    table.append(body);tableArea.append(table);layoutWidths.observe();tableArea.scrollLeft=scrollLeft;tableArea.scrollTop=scrollTop;syncSelection();
  }
  async function saveCache(account,epoch){
    try{await MaterialData.save(account,state.data);}catch{if(epoch===state.epoch)state.note+=' 本地持久缓存不可用，本次页面内仍可筛选。';}
  }
  async function initialize(force=false){
    const account=currentUser?.username;if(!account)return;
    if(state.account===account&&state.data){applyLocal(false);return;}
    if(state.initializing)return;
    state.account=account;const epoch=state.epoch;state.busy=true;state.error='';notify();
    const job=(async()=>{
      if(!force){try{const cached=await MaterialData.load(account);if(epoch!==state.epoch)return;if(MaterialData.valid(cached)&&cached.complete){state.data=MaterialData.normalizeCodes(cached);state.note='已读取本地缓存；筛选与翻页不请求数据库。';return;}}catch{/* Memory-only fallback still supports automatic initial loading. */}}
      const fresh=await api('/api/materials/snapshot');if(epoch!==state.epoch)return;if(!MaterialData.valid(fresh))throw new Error('耗材数据不完整，请重试');
      state.data=MaterialData.normalizeCodes({...fresh,complete:true});state.note='全量耗材已缓存；筛选与翻页不请求数据库。';await saveCache(account,epoch);
    })();state.initializing=job;
    try{await job;}catch(e){if(epoch!==state.epoch)return;if(e.status===401)showLogin(e.message);else state.error=e.message;}
    finally{if(epoch===state.epoch){state.busy=false;state.initializing=null;if(state.data)applyLocal(false,true);else notify();}}
  }

    function applyFilters() {
        const filters = readFilters();
        if (state.match && Object.keys(filters).some(key => filters[key] !== state.draft[key])) {
            state.match = null;
            state.selected.clear();
        }
        state.draft = filters;
        applyLocal();
    }

    form.addEventListener('input', applyFilters);
    form.addEventListener('change', applyFilters);
  async function refreshMaterials(full=false){
      if (state.busy || !state.data) return;
      const filters = readFilters();
      full = full || !!state.match;
      if (!full) {
          try {
              MaterialData.predicate(filters);
          } catch (error) {
              state.error = error.message;
              notify();
              return;
          }
      }
    const epoch=state.epoch,account=state.account;state.draft=filters;state.busy=true;state.error='';notify();
      try {
          const queryFilters = full ? {} : filters;
          const fresh = await api('/api/materials/snapshot?' + new URLSearchParams({...queryFilters, refresh: '1'}));
          if (epoch !== state.epoch) return;
          state.data = MaterialData.merge(state.data, MaterialData.normalizeCodes(fresh), queryFilters);
          state.selected.clear();
          state.note = MaterialData.hasFilters(queryFilters) ? '已刷新当前条件范围，其他缓存保留。点击全量刷新可更新全量缓存。' : '全量缓存已刷新。';
          await saveCache(account, epoch);
      }
    catch(error){if(epoch!==state.epoch)return;if(error.status===401)showLogin(error.message);else state.error=error.message;}
    finally{if(epoch===state.epoch){state.busy=false;if(!state.error)applyLocal();else notify();}}
  }
  form.addEventListener('submit',e=>{e.preventDefault();return refreshMaterials();});
  refreshButton.onclick=()=>refreshMaterials();fullRefreshButton.onclick=()=>refreshMaterials(true);
    reset.onclick = () => {
        state.match = null;
        state.selected.clear();
        state.draft = MaterialData.defaults();
        for (const input of form.querySelectorAll('input')) input.value = '';
        for (const select of form.querySelectorAll('select')) select.value = state.draft[select.name] || '';
        supplier.reset();
        pageSize.value = '50';
        applyLocal();
    };
  exportButton.onclick=()=>{
    if(state.exporting||!state.data||state.busy)return;
    const dialog=el('dialog','material-dialog export-dialog'),header=el('div','material-dialog-header'),title=el('h2','','导出'),options=el('div','export-options'),footer=el('div','material-dialog-footer'),confirm=el('button','','确定'),close=el('button','secondary','×');
    const checks=[];
    for(const text of ['按设定排序导出','按选中字段导出','按默认模板导出']){
      const label=el('label','selection-toggle'),checkbox=el('input','selection-checkbox');checkbox.type='checkbox';label.append(checkbox,el('span','',text));options.append(label);checks.push(checkbox);
    }
    const [sort,fields,standard]=checks;standard.checked=true;sort.disabled=fields.disabled=!state.layoutReady;
    for(const checkbox of checks)checkbox.onchange=()=>{
      if(checkbox.checked){if(checkbox===standard)sort.checked=fields.checked=false;else standard.checked=false;}
      confirm.disabled=!checks.some(check=>check.checked);
    };
    confirm.type=close.type='button';title.id='material-export-title';dialog.setAttribute('aria-labelledby',title.id);close.setAttribute('aria-label','关闭导出');header.append(title,close);footer.append(confirm);dialog.append(header,options,footer);root.append(dialog);
    const dismiss=()=>{dialog.close();dialog.remove();};close.onclick=dismiss;dialog.addEventListener('cancel',e=>{e.preventDefault();dismiss();});
    confirm.onclick=()=>{const sorted=sort.checked,visible=fields.checked;dismiss();return exportMaterials(sorted,visible);};dialog.showModal();
  };
  async function exportMaterials(sorted,visible){
    if(state.exporting||!state.data||state.busy)return;
    const epoch=state.epoch,indexes=state.selected.size?state.indexes.filter(i=>state.selected.has(i)):[...state.indexes];
    if(!sorted)indexes.sort((a,b)=>a-b);
    const rows=indexes.map(i=>state.data.rows[i]),payload={rows};if(visible)payload.columns=MaterialData.visibleColumns(state.layout);
    state.exporting=true;state.error='';notify();
    const controller=new AbortController(),timer=setTimeout(()=>controller.abort(),380000);
    try{const response=await fetch('/api/materials/export-local',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify(payload),signal:controller.signal});if(!response.ok){let errorPayload;try{errorPayload=await response.json();}catch{errorPayload={message:'导出失败，请稍后重试'};}throw Object.assign(new Error(errorPayload.message),{status:response.status});}
      const blob=await response.blob();if(epoch!==state.epoch)return;const url=URL.createObjectURL(blob),a=el('a');a.href=url;const now=new Date(),pad=n=>String(n).padStart(2,'0');a.download='耗材导出表('+rows.length+'条)_'+now.getFullYear()+pad(now.getMonth()+1)+pad(now.getDate())+'_'+pad(now.getHours())+pad(now.getMinutes())+pad(now.getSeconds())+'.xlsx';document.body.append(a);a.click();a.remove();setTimeout(()=>URL.revokeObjectURL(url),1000);
    }catch(error){if(epoch!==state.epoch)return;if(error.status===401)showLogin(error.message);else state.error=error.message||'导出失败';}
    finally{clearTimeout(timer);if(epoch===state.epoch){state.exporting=false;notify();}}
  }
  state.selectionRefresh=()=>{if(root.isConnected)syncSelection();};state.refresh=()=>{if(root.isConnected)update();};update();supplier.load();loadLayout();initialize();globalThis.DepartmentImport?.resume();
}
