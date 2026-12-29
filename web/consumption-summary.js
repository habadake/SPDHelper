'use strict';

const consumptionCodeColumns = [['platform_code', '省平台编码', 155], ['his_code', 'HIS编码', 140]];
const consumptionColumnOrderMigration = {
    version: 1,
    apply(order) {
        const codes = consumptionCodeColumns.map(([key]) => key);
        return order.filter(key => !codes.includes(key)).flatMap(key => key === 'icd_code' ? [key, ...codes] : [key]);
    }
};

function previousFinancialMonth(today = new Date()) {
  // The 10th is still in progress. Its financial month closes at midnight.
  const year = today.getFullYear(), month = today.getMonth() - (today.getDate() <= 10 ? 1 : 0);
  const format = date => [date.getFullYear(),date.getMonth()+1,date.getDate()].map(n=>String(n).padStart(2,'0')).join('-');
  return [format(new Date(year,month-1,11)), format(new Date(year,month,10))];
}

function consumptionSummaryFilename(now = new Date(), detail = false) {
  const digits = values => values.map(n=>String(n).padStart(2,'0')).join('');
  const date = digits([now.getFullYear(),now.getMonth()+1,now.getDate()]);
  const time = digits([now.getHours(),now.getMinutes(),now.getSeconds()]);
  return (detail?'SPD消耗明细表_':'SPD消耗汇总表_')+date+'_'+time+'.xlsx';
}

function consumptionSummaryTotals(rows) {
  // SQL returns each group rounded to two places. Add integer hundredths.
  let qty=0, amount=0;
  for(const row of rows) {
    qty+=Math.round(row.qty*100);
    amount+=Math.round(row.amount*100);
  }
  const format=new Intl.NumberFormat('zh-CN',{minimumFractionDigits:2,maximumFractionDigits:2});
  return '数量合计 '+format.format(qty/100)+'　总金额 '+format.format(amount/100)+' 元';
}

function renderConsumptionSummary(content) {
  renderConsumptionReport(content,false);
}

function renderConsumptionReport(content,detail) {
  const prefix=detail?'detail-':'summary-';
  const form=el('form','panel logistics-panel filter-panel');
  const heading=el('div','panel-heading'), actions=el('div','filter-actions');
  heading.tabIndex=0;
  const submit=el('button','','查询'), reset=el('button','secondary','重置');
  submit.type='submit';
  reset.type='button';
  actions.append(submit);
  heading.append(el('h2','','筛选条件'),actions,createFilterLock(form,detail?'spdhelper_detail_filter_locked':'spdhelper_summary_filter_locked'),reset);
  const fields=el('fieldset','material-filters logistics-filters summary-filters'+(detail?' detail-filters':''));
  const error=el('p','error');
  error.setAttribute('role','alert');
  error.hidden=true;
  form.append(heading,fields,error);

  let departmentRequest;
  const loadDepartments=()=>departmentRequest??=api('/api/dept-import/departments').catch(e=>{departmentRequest=null;throw e;});
  const stock=detail?createReportDepartmentField('detail-stock',null,'库存科室',loadDepartments):null;
  const departments=createReportDepartmentField(prefix+'departments',null,detail?'计费科室':'科室',loadDepartments);
  if(stock)fields.append(stock.group);
  fields.append(departments.group);

  const dates=el('div','filter-field summary-dates'), dateLabel=el('label','','消耗时间');
  const range=el('div','summary-date-range'), start=el('input'), end=el('input');
  dateLabel.htmlFor=start.id=prefix+'start';
  start.type=end.type='date';
  start.required=end.required=true;
  start.name='start_date';
  end.name='end_date';
  start.setAttribute('aria-label','消耗开始日期');
  end.setAttribute('aria-label','消耗结束日期');
  const previous=el('button','secondary','上个完整财务月');
  previous.type='button';
  previous.onclick=()=>{[start.value,end.value]=previousFinancialMonth();};
  range.append(start,el('span','muted','至'),end,previous);
  dates.append(dateLabel,range);
  fields.append(dates);

  function field(name,title,placeholder,choices) {
    const group=el('div','filter-field'), label=el('label','',title);
    const control=el(choices?'select':'input');
    label.htmlFor=control.id=prefix+name;
    control.name=name;
    if(choices) {
      control.append(new Option('全部',''));
      for(const [value,text] of choices)control.append(new Option(text,value));
    } else {
      control.placeholder=placeholder;
      control.maxLength=500;
    }
    group.append(label,control);
    fields.append(group);
    return control;
  }
  const goods=field('goods','产品信息','输入产品 ID、名称或规格');
  const supplier=createSupplierPicker({prefix,load:async()=>(await api('/api/materials/suppliers')).suppliers});
  fields.append(supplier.group);
  const manufacturer=field('manufacturer','厂家','输入厂家名称');
  const mode=field('pur_mode','采购模式','',[['16','单元包'],['20','高值'],['60','试剂']]);
  const yesNo=[['1','是'],['0','否']];
  const charging=field('charging','是否收费','',yesNo);
  const volume=field('volume','是否带量','',yesNo);

  const bill=detail?field('bill','单据号','输入单据号'):null;
  let queryID='';
  const grid=detail?createConsumptionDetailGrid(()=>queryID):new LayoutTable('consumption-summary',[
    ['dept','科室',170,true],['goods_id','产品ID',110,true],['name','产品名称',220],
    ['spec','规格',170],['unit','单位',80],['price','单价',110],['qty','数量',100],
    ['amount','总金额',120],['mode','采购模式',110],['charging','是否计费',100],
    ['second_kind','产品二级分类',170],['third_kind','产品三级分类',170],
    ['supplier','供应商',220],['certificate','注册证号',205],['icd_code','医保编码(27位)',245],
      ...consumptionCodeColumns,
    ['manufacturer','生产厂家',220],['kind18','是否十八类管控耗材',170],
    ['kind18_content','十八类具体项',165],['volume','是否带量',100],['finance_classify','分类方式',130]
  ], [], {
      showSelectAll: false,
      filename: consumptionSummaryFilename,
      exportRowNumbers: true,
      orderMigration: consumptionColumnOrderMigration
  });
  const rangeLabel=el('span','muted'), totals=el('span','result-summary');
  totals.setAttribute('role','status');
  grid.controls.prepend(rangeLabel,totals);
  content.append(form,grid.root);

  function clearResults() {
    queryID='';
    grid.error.textContent=rangeLabel.textContent=totals.textContent='';
    grid.setRows([]);
  }
  function resetFilters() {
    [start.value,end.value]=logisticsDates();
    goods.value=manufacturer.value=mode.value=charging.value=volume.value='';
    if(bill)bill.value='';
    stock?.reset();
    departments.reset();
    supplier.reset();
    error.hidden=true;
  }
  reset.onclick=()=>{if(!grid.pagination.busy){resetFilters();clearResults();}};
  form.onsubmit=async event=>{
    event.preventDefault();
    if(submit.disabled||grid.pagination.busy)return;
    if(!start.value||!end.value||start.value>end.value) {
      error.textContent='请选择有效的消耗时间，结束日期不能早于开始日期';
      error.hidden=false;
      return;
    }
    const filters={...Object.fromEntries(new FormData(form)),department_ids:[...departments.chosen]};
    if(stock) {
      filters.stock_department_ids=[...stock.chosen];
      stock.close();
    }
    departments.close();
    error.hidden=true;
    fields.disabled=reset.disabled=submit.disabled=true;
    submit.setAttribute('aria-busy','true');
    submit.textContent='查询中…';
    clearResults();
    try {
      if(detail)grid.pagination.update(1,0,true);
      const data=detail?await loadConsumptionDetail({filters,page:1,page_size:grid.pagination.size}):
        await api('/api/reports/consumption-summary',{method:'POST',body:JSON.stringify(filters)});
      await grid.ready;
      if(!content.isConnected)return;
      grid.sort=null;
      if(detail) {
        queryID=data.query_id;
        grid.loadedPageSize=grid.pagination.size;
      }
      grid.setRows(data.rows,data.total);
      rangeLabel.textContent=filters.start_date+' 至 '+filters.end_date;
      totals.textContent=detail?'按计费科室、产品 ID 升序':consumptionSummaryTotals(data.rows);
      grid.wrap.scrollTop=0;
    } catch(e) {
      if(!content.isConnected)return;
      if(e.status===401)showLogin(e.message);
      else {error.textContent=e.message;error.hidden=false;}
    } finally {
      if(detail&&grid.pagination.busy)grid.pagination.update(1,0);
      fields.disabled=reset.disabled=submit.disabled=false;
      submit.setAttribute('aria-busy','false');
      submit.textContent='查询';
    }
  };
  resetFilters();
  stock?.load();
  departments.load();
  supplier.load();
}

async function loadConsumptionDetail(request) {
  return api('/api/reports/consumption-detail',{method:'POST',body:JSON.stringify(request)});
}

function createConsumptionDetailGrid(queryID) {
  const grid=new LayoutTable('consumption-detail',[
    ['dept','计费科室',150,true],['record_no','病案号',115,true],
    ['patient_name','病人姓名',105,true],['stock_dept','库存科室',150,true],
    ['goods_id','产品ID',105,true],['name','产品名称',220],['spec','规格',170],
    ['used_at','消耗时间',175],['price','单价',110],['qty','数量',100],['unit','单位',80],
    ['amount','总金额',120],['bill','单据号',205],['supplier','供应商',220],
    ['manufacturer','生产厂家',220],['second_kind','产品二级分类',170],['third_kind','产品三级分类',170],
    ['mode','采购模式',110],['charging','是否收费',100],['expiry','有效期',120],['batch','批号',135],
      ['certificate', '注册证号', 205], ['icd_code', '医保编码(27位)', 255], ...consumptionCodeColumns,
      ['delivery', '配送单号', 175], ['volume', '是否带量', 105]
  ],[],{
    showSelectAll:false,pinnedColumns:4,sortable:false,paginationMode:'server',
      orderMigration: consumptionColumnOrderMigration,
    async loadPage(page,page_size) {
      const query_id=queryID();
      if(!query_id)return {rows:[],total:0};
      try {
        const data=await loadConsumptionDetail({query_id,page,page_size});
        grid.wrap.scrollTop=0;
        return data;
      } catch(e) {
        if(e.status===401)showLogin(e.message);
        throw e;
      }
    },
    async exportAll(fields) {
      const body=JSON.stringify({query_id:queryID(),fields:fields.map(f=>f.key)});
      await exportReportWithProgress(grid,'/api/reports/consumption-detail/export',body,consumptionSummaryFilename(new Date(),true));
    }
  });
  grid.pagination.pageSize.append(new Option('500 条 / 页','500'));
  return grid;
}

async function exportReportWithProgress(grid,url,body,filename) {
  const id=Date.now().toString(36)+'-'+Math.random().toString(36).slice(2);
  const status=el('span','muted');status.setAttribute('role','status');
  const progressBar=el('progress','report-export-progress');progressBar.max=grid.pagination.total||1;progressBar.value=0;progressBar.setAttribute('aria-label','报表导出进度');
  status.textContent='正在准备导出…';grid.controls.prepend(progressBar,status);
  let finished=false,timer;
  const poll=async()=>{
    if(finished)return;
    try {
      const progress=await api('/api/reports/export-progress/'+id);
      if(!finished&&progress.total>0){progressBar.max=progress.total;progressBar.value=progress.completed;status.textContent=`已读取 ${progress.completed} / ${progress.total} 条（${Math.floor(progress.completed/progress.total*100)}%）`;}
    }catch{}finally{if(!finished)timer=setTimeout(poll,500);}
  };
  timer=setTimeout(poll,500);
  try {
    const response=await fetch(url,{method:'POST',headers:{'Content-Type':'application/json','X-Report-Progress':id},body});
    if(!response.ok){const message=(await response.json().catch(()=>null))?.message||'报表导出失败';if(response.status===401)showLogin(message);throw new Error(message);}
    progressBar.value=progressBar.max;status.textContent='正在下载文件…';
    const download=URL.createObjectURL(await response.blob()),link=el('a');
    link.href=download;link.download=filename;document.body.append(link);link.click();link.remove();setTimeout(()=>URL.revokeObjectURL(download),1000);
  }finally{finished=true;clearTimeout(timer);status.remove();progressBar.remove();}
}

function renderStockReport(content,direction) {
  const id='stock-'+direction, endpoint='/api/reports/stock/'+direction;
  const title=direction==='in'?'入库':'出库';
  const form=el('form','panel logistics-panel filter-panel'),heading=el('div','panel-heading'),actions=el('div','filter-actions');
  heading.tabIndex=0;
  const submit=el('button','','查询'),reset=el('button','secondary','重置');submit.type='submit';reset.type='button';actions.append(submit);
  heading.append(el('h2','','筛选条件'),actions,createFilterLock(form,'spdhelper_'+id+'_filter_locked'),reset);
  const fields=el('fieldset','material-filters logistics-filters summary-filters stock-filters'),error=el('p','error');error.hidden=true;error.setAttribute('role','alert');form.append(heading,fields,error);
  const department=createReportDepartmentField(id+'-departments',null,'目标科室',()=>api('/api/dept-import/departments'));
  fields.append(department.group);
  const dates=el('div','filter-field summary-dates'),label=el('label','','记账时间'),range=el('div','summary-date-range'),start=el('input'),end=el('input');
  label.htmlFor=start.id=id+'-start';start.type=end.type='date';start.required=end.required=true;start.name='start_date';end.name='end_date';start.setAttribute('aria-label','记账开始日期');end.setAttribute('aria-label','记账结束日期');
  const previous=el('button','secondary','上个完整财务月');previous.type='button';previous.onclick=()=>{[start.value,end.value]=previousFinancialMonth();};range.append(start,el('span','muted','至'),end,previous);dates.append(label,range);fields.append(dates);
  function field(name,title,placeholder){const group=el('div','filter-field'),label=el('label','',title),input=el('input');label.htmlFor=input.id=id+'-'+name;input.name=name;input.placeholder=placeholder;group.append(label,input);fields.append(group);return input;}
  const goods=field('goods','耗材信息','输入耗材 ID、名称或规格');
  const supplier=createSupplierPicker({prefix:id+'-',load:async()=>(await api('/api/materials/suppliers')).suppliers});fields.append(supplier.group);
  const manufacturer=field('manufacturer','厂家','输入厂家名称');
  const columns=[['bill','单号',210],['kind','类型',155],['account_date','记账时间',180],['dept',title+'科室',170]];
  if(direction==='out')columns.push(['target','目标科室',170]);
  columns.push(['goods_id','耗材ID',110],['name','名称',220],['spec','规格',170],['manufacturer','厂家',220],['supplier','供应商',220],['mode','物资类型',110],['qty','数量',100],['epc','唯一码',280],['price','单价',110],['unit','单位',80],['amount','总金额',120],['filler','制单人',105],['auditor','审核人',105],['status','状态',100],['batch','批号',135],['expiry','效期',120],['certificate','注册证号',205],['icd_code','医保编码',255]);
  let queryID="";
  const grid=new LayoutTable(id,columns,[],{showSelectAll:false,showFieldSettings:false,sortable:false,paginationMode:'server',
    async loadPage(page,page_size){if(!queryID)return {rows:[],total:0};try{return await api(endpoint,{method:'POST',body:JSON.stringify({query_id:queryID,page,page_size})});}catch(e){if(e.status===401)showLogin(e.message);throw e;}},
    async exportAll(){const stamp=consumptionSummaryFilename(new Date(),true).replace('消耗明细表',title+'明细表');await exportReportWithProgress(grid,endpoint+'/export',JSON.stringify({query_id:queryID}),stamp);}
  });
  grid.lockedCount=columns.length;grid.pagination.pageSize.append(new Option('500 条 / 页','500'));
  const rangeLabel=el('span','muted');grid.controls.prepend(rangeLabel);content.append(form,grid.root);
  function resetFilters(){[start.value,end.value]=logisticsDates();goods.value=manufacturer.value='';department.reset();supplier.reset();error.hidden=true;queryID="";rangeLabel.textContent='';grid.setRows([]);}
  reset.onclick=()=>{if(!grid.pagination.busy)resetFilters();};
  form.onsubmit=async event=>{
    event.preventDefault();if(grid.pagination.busy||submit.disabled)return;
    if(!start.value||!end.value||start.value>end.value){error.textContent='请选择有效的记账时间';error.hidden=false;return;}
    const query={...Object.fromEntries(new FormData(form)),department_ids:[...department.chosen]};department.close();error.hidden=true;
    fields.disabled=reset.disabled=submit.disabled=true;submit.setAttribute('aria-busy','true');submit.textContent='查询中…';grid.pagination.update(1,0,true);queryID="";rangeLabel.textContent='';grid.rows=[];grid.render();
    try{const data=await api(endpoint,{method:'POST',body:JSON.stringify({filters:query,page:1,page_size:grid.pagination.size})});await grid.ready;queryID=data.query_id;grid.loadedPageSize=grid.pagination.size;grid.setRows(data.rows,data.total);rangeLabel.textContent=query.start_date+' 至 '+query.end_date;grid.wrap.scrollTop=0;}
    catch(e){if(e.status===401)showLogin(e.message);else{error.textContent=e.message;error.hidden=false;}grid.pagination.update(1,grid.rows.length);}
    finally{fields.disabled=reset.disabled=submit.disabled=false;submit.setAttribute('aria-busy','false');submit.textContent='查询';}
  };
  resetFilters();department.load();supplier.load();
}
