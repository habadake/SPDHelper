'use strict';

function logisticsDates(today = new Date()) {
  const year=today.getFullYear(), month=today.getMonth();
  const day=Math.min(today.getDate(),new Date(year,month,0).getDate());
  const format=date=>[date.getFullYear(),date.getMonth()+1,date.getDate()].map(n=>String(n).padStart(2,'0')).join('-');
  return [format(new Date(year,month-1,day)),format(today)];
}

function createLogisticsSupplierPicker(prefix,options={}) {
  return createSupplierPicker({
    prefix,...options,
    load:async()=>(await api('/api/logistics/suppliers')).suppliers
  });
}

// Align the decimal strings returned by SQL before adding, including signed returns.
function addLogisticsDecimals(left, right) {
  if (left === '' && right === '') return '';
  const [a, af = ''] = (left || '0').split('.');
  const [b, bf = ''] = (right || '0').split('.');
  const scale = Math.max(af.length, bf.length);
  const sum = BigInt(a + af.padEnd(scale, '0')) + BigInt(b + bf.padEnd(scale, '0'));
  if (!scale) return String(sum);
  const digits = String(sum < 0n ? -sum : sum).padStart(scale + 1, '0');
  const fraction = digits.slice(-scale).replace(/0+$/, '');
  return (sum < 0n ? '-' : '') + digits.slice(0, -scale) + (fraction ? '.' + fraction : '');
}

function prepareLogisticsSummary(fields, rows) {
  const columns = fields.filter(f => !['id', 'in_stock_kind', 'audit_date'].includes(f.key));
  if (!columns.length) throw new Error('请在字段设置中勾选至少一个汇总字段');
  const groups = new Map();
  for (const row of rows) {
    const price = addLogisticsDecimals('', String(row.in_price ?? ''));
    const key = JSON.stringify([row.dept_name, row.receiver ?? '', row.goods_id, price, row.prov_name]);
    let total = groups.get(key);
    if (!total) {
      total = {...row, in_price:price, qty:'', amount:''};
      groups.set(key, total);
    }
    total.qty = addLogisticsDecimals(total.qty, String(row.qty ?? ''));
    total.amount = addLogisticsDecimals(total.amount, String(row.amount ?? ''));
  }
  return {fields:columns, rows:[...groups.values()]};
}

function renderLogistics(content) {
  const form = el('form', 'panel logistics-panel filter-panel');
  const heading=el('div','panel-heading'),hint=el('span','muted');
  const submit=el('button','','查询'),reset=el('button','secondary','重置');
  submit.type='submit';
  reset.type='button';
  heading.append(el('h2', '', '后勤报表'), hint, createFilterLock(form, 'spdhelper_logistics_filter_locked'), submit, reset);
  const fields=el('fieldset','logistics-filters'),error=el('p','error');
  error.setAttribute('role','alert');
  error.hidden=true;
  form.append(heading,fields,error);

  function field(name,title,control) {
    const group=el('div','filter-field'),label=el('label','',title);
    control.id='logistics-'+name;
    control.name=name;
    label.htmlFor=control.id;
    group.append(label,control);
    fields.append(group);
    return control;
  }
  function select(name,title,items) {
    const control=field(name,title,el('select'));
    control.append(new Option('全部',''));
    for(const [value,label] of items)control.append(new Option(label,value));
    return control;
  }
  const kind=select('kind','出入库类型',[['1','实入'],['2','实出']]);
  const type=select('stock_kind','单据类型',[
    ['10','采购入库'],['30','手工入库'],['-10','退货出库'],
    ['-20','领用出库'],['-21','领用出库（无请领）'],['40','退还入库']
  ]);
    type.className = 'logistics-document-type';
  const start=field('start_date','开始日期',el('input')),end=field('end_date','结束日期',el('input'));
  start.type=end.type='date';
  start.required=end.required=true;
  const departments=createReportDepartmentField('logistics-departments',updateHint);
  const supplier=createLogisticsSupplierPicker('logistics-');
  fields.append(departments.group,supplier.group);
  const bill=field('bill_id','单号',el('input')),goods=field('goods','产品信息',el('input'));
  bill.placeholder='输入单号';
  goods.placeholder='输入产品 ID、名称或规格';
  const grid=new LayoutTable('logistics',[
    ['id','单号',190,true],['in_stock_kind','类型',152],['dept_name','科室',170],['receiver','领用人',110],['audit_date','出入库时间',175],
    ['goods_id','产品 ID',135],['goods_name','产品名称',180],['goods_gg','规格',150],['unit','单位',80],
    ['kind_name','分类',120],['prov_name','供应商',220],['qty','数量',100],['in_price','单价',110],['amount','金额',125]
  ],[],{
    showSelectAll: false, pinnedColumns: 3, lockedColumns: 4, paginationMode: 'local', filename: '后勤报表.xlsx',
    summaryExport:{filename:'后勤报表汇总.xlsx',prepare:prepareLogisticsSummary}
  });
  content.append(form,grid.root);

  function updateHint() {
    if(!departments.chosen.size)hint.textContent='按审核时间查询，审核时间为空时取填单时间';
    else if(kind.value==='1'||!['','-20','-21'].includes(type.value))
      hint.textContent='当前类型不支持按科室查询，请清空科室或选择领用出库';
    else hint.textContent='已选科室，仅统计领用出库（含无请领）';
  }
  kind.onchange=type.onchange=updateHint;
  function resetFilters() {
    kind.value=type.value=bill.value=goods.value='';
    [start.value,end.value]=logisticsDates();
    supplier.reset();
    departments.reset();
    error.hidden=true;
  }
  reset.onclick=()=>{resetFilters();grid.setRows([]);};
  form.onsubmit=async event=>{
    event.preventDefault();
    if(submit.disabled)return;
    if(!start.value||!end.value||start.value>end.value) {
      error.textContent='请选择有效的时间范围，结束日期不能早于开始日期';
      error.hidden=false;
      return;
    }
    const filters={
      kind:kind.value,stock_kind:type.value,start_date:start.value,end_date:end.value,
      department_ids:[...departments.chosen],supplier_id:supplier.value,bill_id:bill.value.trim(),goods:goods.value.trim()
    };
    departments.close();
    error.hidden=true;
    fields.disabled=reset.disabled=submit.disabled=true;
    submit.setAttribute('aria-busy','true');
    submit.textContent='查询中…';
    grid.setRows([]);
    try {
      const data=await api('/api/logistics/query',{method:'POST',body:JSON.stringify(filters)});
      await grid.ready;
      if(!content.isConnected)return;
      grid.sort=null;
      grid.setRows(data.rows);
      grid.wrap.scrollTop=0;
    } catch(e) {
      if(!content.isConnected)return;
      if(e.status===401)showLogin(e.message);
      else {error.textContent=e.message;error.hidden=false;}
    } finally {
      fields.disabled=reset.disabled=submit.disabled=false;
      submit.setAttribute('aria-busy','false');
      submit.textContent='查询';
    }
  };
  resetFilters();
  departments.load();
  supplier.load();
}
