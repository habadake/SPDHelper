'use strict';

function catalogRows(data) {
  const kinds=new Map(data.kinds.map(k=>[k.id,k]));
  return data.rows.map(row=>{
    const ancestors=new Set();
    for(let id of row.kinds) {
      while(id&&!ancestors.has(id)) {
        ancestors.add(id);
        id=kinds.get(id)?.parent;
      }
    }
    return {
      ...row,ancestors,
      category:row.kinds.map(id=>kinds.get(id)?.name||id).join('、'),
      status:row.flag==='1'?'启用':row.flag==='0'?'停用':'未维护',
      defaultLabel:row.is_default==='1'?'是':row.link_id?'否':''
    };
  });
}

function filterCatalog(rows,keyword,supplier,kind,flag) {
  const word=keyword.trim().toLocaleLowerCase();
  return rows.filter(row=>
    (!supplier||row.supplier_id===supplier)&&
    (!kind||row.ancestors.has(kind))&&
    (!flag||row.flag===flag)&&
    (!word||[row.id,row.name,row.spec].some(value=>value.toLocaleLowerCase().includes(word)))
  );
}

function renderLogisticsCatalog(content) {
  const form=el('form','panel logistics-panel'),heading=el('div','panel-heading');
  const hint=el('span','muted'),refresh=el('button','','刷新'),reset=el('button','secondary','重置');
  hint.setAttribute('role','status');
  refresh.type=reset.type='button';
  heading.append(el('h2','','筛选条件'),hint,refresh,reset);
  const fields=el('fieldset','logistics-filters'),error=el('p','error');
  error.setAttribute('role','alert');
  error.hidden=true;
  form.append(heading,fields,error);
  function field(name,title,control) {
    const group=el('div','filter-field'),label=el('label','',title);
    label.htmlFor=control.id='catalog-'+name;
    group.append(label,control);
    fields.append(group);
    return control;
  }
  const keyword=field('keyword','物资名称',el('input'));
  keyword.placeholder='输入物资 ID、名称或规格';
  const supplier=createLogisticsSupplierPicker('catalog-',{onChange:()=>apply()});
  fields.append(supplier.group);
  const kind=field('kind','分类',el('select')),flag=field('flag','是否启用',el('select'));
  kind.append(new Option('全部',''));
  flag.append(new Option('全部',''),new Option('是','1'),new Option('否','0'));

  let rows=[],kinds=[],busy=false;
  const grid=new LayoutTable('logistics-catalog',[
    ['id','物资编号',115,true],['name','名称',180],['spec','规格',150],['supplier','供应商',250,true],
    ['defaultLabel','是否默认供应商',100,false,{type:'stamp',column:false,stamp:{
      target:'supplier',position:'after',values:{'是':{text:'默认',color:'#25843b',engraving:'intaglio'}}
    }}],
    ['unit','单位',80],['price','单价',100],['category','分类',140],
    ['created','创建时间',175],['status','状态',85]
  ],[
    ['编辑',row=>openCatalogEditor(content,row.id,kinds,()=>reload(refresh,null,'保存成功'))],
    ['启用',(row,b)=>change(row,b,'enable'),row=>row.flag==='0','bill-approve-button'],
    ['停用',(row,b)=>change(row,b,'disable'),row=>row.flag==='1'],
    ['移除供应商',(row,b)=>change(row,b,'remove'),undefined,'bill-danger-button',row=>!row.link_id]
  ],{showSelectAll:false,pinnedColumns:1,filename:'后勤物资目录.xlsx'});
  content.append(form,grid.root);

  function apply(page=1) {
    grid.setRows(filterCatalog(rows,keyword.value,supplier.value,kind.value,flag.value),null,page);
    if(page===1)grid.wrap.scrollTop=0;
  }
  keyword.oninput=kind.onchange=flag.onchange=()=>apply();
  form.onsubmit=e=>{e.preventDefault();apply();};
  reset.onclick=()=>{
    keyword.value=kind.value=flag.value='';
    supplier.reset();
    apply();
  };
  function setBusy(value,button) {
    busy=fields.disabled=refresh.disabled=reset.disabled=grid.root.inert=value;
    button.setAttribute('aria-busy',String(value));
    if(button!==refresh)button.disabled=value;
  }
  async function reload(button=refresh,operation=null,message='') {
    if(busy)return;
    setBusy(true,button);
    error.hidden=true;
    try {
      if(operation) {
        hint.textContent='正在提交…';
        await api('/api/logistics/catalog',{method:'POST',body:JSON.stringify(operation)});
        message=button.textContent+'成功';
      }
      hint.textContent='正在读取目录…';
      const data=await api('/api/logistics/catalog');
      await grid.ready;
      if(!content.isConnected)return;
      const selected=kind.value;
      kind.replaceChildren(new Option('全部',''));
      kinds=data.kinds;
      for(const item of kinds)kind.append(new Option((item.parent?'　':'')+item.name,item.id));
      if(kinds.some(k=>k.id===selected))kind.value=selected;
      rows=catalogRows(data);
      apply(message?grid.pagination.page:1);
      hint.textContent=message||'条件即时筛选，刷新可重新读取目录';
    } catch(e) {
      if(!content.isConnected)return;
      if(e.status===401){showLogin(e.message);return;}
      if(message) {rows=[];apply();}
      hint.textContent=message;
      error.textContent=(message?'目录刷新失败，请重新刷新。':'')+e.message;
      error.hidden=false;
    } finally {setBusy(false,button);}
  }
  function change(row,button,action) {
    if(busy||button.disabled)return;
    const title='【'+row.id+'】'+row.name+(row.spec?'（'+row.spec+'）':'');
    const operation={id:row.id,action};
    let question='确定'+button.textContent+'物资 '+title+'？\n同一物资的所有供应商行都会同步更新状态。';
    if(action==='remove') {
      operation.link_id=row.link_id;
      operation.supplier_id=row.supplier_id;
      question='确定从物资 '+title+' 移除'+(row.is_default==='1'?'默认':'')+'供应商“'+row.supplier+'”？\n仅解除这一条供应商关联。';
    }
    if(window.confirm(question))return reload(button,operation);
  }
  refresh.onclick=()=>{supplier.load();reload();};
  supplier.load();
  reload();
}

async function openCatalogEditor(content,id,kinds,onSaved) {
  const url='/api/logistics/catalog/'+encodeURIComponent(id);
  const dialog=el('dialog','material-dialog catalog-editor'),form=el('form');
  const header=el('div','material-dialog-header'),title=el('h2','','编辑后勤物资');
  title.id='catalog-edit-title';
  dialog.setAttribute('aria-labelledby',title.id);
  const cancel=el('button','secondary','取消'),submit=el('button','','提交');
  cancel.type='button';
  submit.type='submit';
  submit.disabled=true;
  const body=el('fieldset','catalog-edit-body'),footer=el('div','material-dialog-footer');
  const notice=el('span','muted','正在读取物资资料…');
  notice.setAttribute('role','status');
  header.append(title);
  footer.append(notice,cancel,submit);
  body.hidden=true;
  form.append(header,body,footer);
  dialog.append(form);
  content.append(dialog);
  let saving=false;
  function close() {dialog.close();dialog.remove();}
  cancel.onclick=close;
  dialog.oncancel=e=>{e.preventDefault();if(!saving)close();};
  dialog.showModal();

  function showError(error) {
    if(!dialog.open)return;
    if(error.status===401){close();showLogin(error.message);return;}
    notice.className='error-message';
    notice.textContent=error.message;
  }
  let draft;
  try {draft=await api(url);}
  catch(error){showError(error);return;}
  if(!dialog.open||!content.isConnected)return;

  function field(parent,key,label,control,value,required=false,limit=null) {
    const group=el('div','filter-field'),caption=el('label','',label);
    caption.htmlFor=control.id='catalog-edit-'+key;
    control.value=value;
    control.required=required;
    if(limit)control.maxLength=limit;
    group.append(caption,control);
    parent.append(group);
    return control;
  }
  const details=el('div','catalog-edit-fields'),kind=el('select');
  const parents=new Set(kinds.map(k=>k.parent));
  kind.append(new Option('请选择物资分类',''));
  for(const item of kinds) {
    const option=new Option((item.parent?'　':'')+item.name,item.id);
    option.disabled=parents.has(item.id);
    kind.append(option);
  }
  field(details,'id','物资编号',el('input'),id).readOnly=true;
  field(details,'kind','物资分类',kind,draft.kind,true);
  const name=field(details,'name','名称',el('input'),draft.name,true,500);
  const spec=field(details,'spec','规格',el('input'),draft.spec,true,500);
  const unit=field(details,'unit','单位',el('input'),draft.unit,true,36);
  const brand=field(details,'brand','品牌',el('input'),draft.brand,false,128);
  const remark=field(details,'remark','备注',el('textarea'),draft.remark,false,255);
  remark.rows=2;

  const scroll=el('div','catalog-quote-scroll'),table=el('table','history-table');
  const head=el('thead'),tr=el('tr'),list=el('tbody');
  for(const label of ['供应商名称','供应商报价','操作'])tr.append(el('th','',label));
  head.append(tr);
  table.append(head,list);
  scroll.append(table);
  const addLine=el('div','catalog-quote-add');
  const picker=createLogisticsSupplierPicker('catalog-edit-',{allowAll:false});
  addLine.append(picker.group);
  function priceInput() {
    const input=el('input');
    input.type='number';
    input.min='0';
    input.max='1000000000';
    input.step='0.0001';
    input.placeholder='请输入报价';
    return input;
  }
  const price=field(addLine,'price','报价',priceInput(),'');
  const add=el('button','secondary','添加');
  add.type='button';
  addLine.append(add);
  body.append(details,el('h3','','供应商列表'),scroll,addLine);
  const quotes=draft.quotes;
  function drawQuotes() {
    list.replaceChildren();
    if(!quotes.length) {
      const row=el('tr'),empty=el('td','muted','暂无供应商');
      empty.colSpan=3;
      row.append(empty);
      list.append(row);
    }
    quotes.forEach((quote,index)=>{
      const row=el('tr'),company=el('td'),amount=el('td'),actions=el('td');
      const label=quote.name||quote.supplier_id;
      company.append(el('span','',label));
      if(quote.is_default)company.append(createTableStamp({text:'默认',color:'#25843b',engraving:'intaglio'}));
      const input=priceInput();
      input.required=true;
      input.value=quote.price;
      input.setAttribute('aria-label',label+'的报价');
      input.oninput=()=>{quote.price=input.value;};
      amount.append(input);
      const remove=el('button','secondary','删除');
      remove.type='button';
      remove.onclick=()=>{quotes.splice(index,1);drawQuotes();};
      actions.append(remove);
      if(!quote.is_default) {
        const choose=el('button','secondary','设为默认');
        choose.type='button';
        choose.onclick=()=>{for(const item of quotes)item.is_default=item===quote;drawQuotes();};
        actions.append(choose);
      }
      row.append(company,amount,actions);
      list.append(row);
    });
  }
  function addQuote() {
    if(!picker.value)throw new Error('请选择供应商');
    if(quotes.some(q=>q.supplier_id===picker.value))throw new Error('该供应商已添加');
    if(!price.value||!price.checkValidity())throw new Error('请填写有效报价，最多四位小数');
    quotes.push({supplier_id:picker.value,name:picker.selectedName,price:price.value,is_default:false});
    price.value='';
    picker.reset();
    drawQuotes();
    scroll.scrollTop=scroll.scrollHeight;
    notice.textContent='';
  }
  add.onclick=()=>{try {addQuote();} catch(error){showError(error);}};
  form.addEventListener('keydown',event=>{
    if(event.key!=='Enter'||event.isComposing||event.target.tagName!=='INPUT')return;
    event.preventDefault();
    if(event.target===price)add.click();
  });
  form.onsubmit=async event=>{
    event.preventDefault();
    if(saving)return;
    try {
      if(picker.value||price.value)addQuote();
      const update={
        revision:draft.revision,kind:kind.value,name:name.value,spec:spec.value,
        unit:unit.value,brand:brand.value,remark:remark.value,
        quotes:quotes.map(q=>({supplier_id:q.supplier_id,is_default:q.is_default,price:String(Number(q.price))}))
      };
      saving=body.disabled=cancel.disabled=submit.disabled=true;
      submit.setAttribute('aria-busy','true');
      submit.textContent='提交中…';
      notice.textContent='';
      await api(url,{method:'POST',body:JSON.stringify(update)});
      close();
      if(content.isConnected)onSaved();
    } catch(error){showError(error);}
    finally {
      saving=body.disabled=cancel.disabled=submit.disabled=false;
      submit.setAttribute('aria-busy','false');
      submit.textContent='提交';
    }
  };
  drawQuotes();
  body.hidden=submit.disabled=false;
  notice.textContent='';
  picker.load();
  name.focus();
}
