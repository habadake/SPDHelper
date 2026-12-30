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
    const kind = field('kind', '分类', el('select', 'full-width-select')),
        flag = field('flag', '是否启用', el('select'));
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
    const create = el('button', '', '新增'), importExcel = el('button', 'secondary', 'Excel导入');
    create.onclick = () => openCatalogEditor(content, null, kinds, () => reload(refresh, null, '新增成功'));
    importExcel.onclick = () => openCatalogImport(content, kinds, message => reload(refresh, null, message));
    grid.controls.prepend(create, importExcel);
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
    const creating = id === null;
    const url = creating ? catalogInsertURL : '/api/logistics/catalog/' + encodeURIComponent(id);
  const dialog=el('dialog','material-dialog catalog-editor'),form=el('form');
    const header = el('div', 'material-dialog-header'),
        title = el('h2', '', creating ? '新增后勤物资' : '编辑后勤物资');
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
    try {
        draft = creating ? {name: '', spec: '', unit: '', manufacturer: '', kind: '', quotes: []} : await api(url);
    }
  catch(error){showError(error);return;}
  if(!dialog.open||!content.isConnected)return;

  function field(parent,key,label,control,value,required=false,limit=null) {
      const group = el('div', 'filter-field'), caption = el('label', '', label + (creating && required ? ' *' : ''));
    caption.htmlFor=control.id='catalog-edit-'+key;
    control.value=value;
    control.required=required;
    if(limit)control.maxLength=limit;
    group.append(caption,control);
    parent.append(group);
    return control;
  }

    const details = el('div', 'catalog-edit-fields'), kind = el('select', 'full-width-select');
  const parents=new Set(kinds.map(k=>k.parent));
  kind.append(new Option('请选择物资分类',''));
    for (const item of creating ? catalogLeaves(kinds) : kinds) {
        const option = new Option(creating ? item.label : (item.parent ? '　' : '') + item.name, item.id);
    option.disabled=parents.has(item.id);
    kind.append(option);
  }
    if (!creating) field(details, 'id', '物资编号', el('input'), id).readOnly = true;
    field(details, 'kind', creating ? '分类' : '物资分类', kind, draft.kind, true);
  const name=field(details,'name','名称',el('input'),draft.name,true,500);
  const spec=field(details,'spec','规格',el('input'),draft.spec,true,500);
  const unit=field(details,'unit','单位',el('input'),draft.unit,true,36);
    const manufacturer = creating ? field(details, 'manufacturer', '厂家', el('input'), '') : null;
    const brand = creating ? null : field(details, 'brand', '品牌', el('input'), draft.brand, false, 128);
    const remark = creating ? null : field(details, 'remark', '备注', el('textarea'), draft.remark, false, 255);
    if (remark) remark.rows = 2;

  const scroll=el('div','catalog-quote-scroll'),table=el('table','history-table');
  const head=el('thead'),tr=el('tr'),list=el('tbody');
    for (const label of ['供应商名称', creating ? '价格 *' : '供应商报价', '操作']) tr.append(el('th', '', label));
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

    const price = field(addLine, 'price', creating ? '价格 *' : '报价', priceInput(), '');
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
        if (creating && !quotes.length) throw new Error('请添加供应商并填写价格');
      const update={
          kind: kind.value, name: name.value, spec: spec.value, unit: unit.value,
          ...(creating ? {manufacturer: manufacturer.value} : {
              revision: draft.revision,
              brand: brand.value,
              remark: remark.value
          }),
        quotes:quotes.map(q=>({supplier_id:q.supplier_id,is_default:q.is_default,price:String(Number(q.price))}))
      };
      saving=body.disabled=cancel.disabled=submit.disabled=true;
      submit.setAttribute('aria-busy','true');
      submit.textContent='提交中…';
      notice.textContent='';
        const result = await api(url, {method: 'POST', body: JSON.stringify(update)});
        if (creating && !result?.success) throw new Error('新增结果未知，请刷新目录核对');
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

const catalogInsertURL = '/api/logistics/catalog/items/new';
const catalogHeaders = ['名称*', '规格*', '厂家', '单位*', '分类*', '默认供应商*', '价格*'];

function catalogLeaves(kinds) {
    const parents = new Set(kinds.map(k => k.parent)), byId = new Map(kinds.map(k => [k.id, k]));
    return kinds.filter(k => !parents.has(k.id)).map(k => {
        const path = [k.name], seen = new Set([k.id]);
        for (let p = byId.get(k.parent); p && !seen.has(p.id); p = byId.get(p.parent)) {
            seen.add(p.id);
            path.unshift(p.name);
        }
        return {...k, label: path.join(' / ')};
    });
}

function catalogImportRows(bytes) {
    const book = XLSX.read(bytes, {type: 'array'});
    const [header, ...rows] = XLSX.utils.sheet_to_json(book.Sheets[book.SheetNames[0]], {
        header: 1,
        defval: '',
        blankrows: true
    });
    if (!header || catalogHeaders.some((h, i) => String(header[i]).trim().replace(/\*$/, '') !== h.replace(/\*$/, '')))
        throw new Error('表头不匹配，请按下载模板填写');
    const result = [];
    rows.forEach((row, i) => {
        const values = catalogHeaders.map((_, j) => String(row[j] ?? '').trim());
        if (values.some(Boolean)) result.push({line: i + 2, values});
    });
    if (!result.length) throw new Error('模板中没有物资数据');
    return result;
}

// 仅在展开时填充完整选项，避免每行复制整份供应商目录。
function catalogChoiceFactory(items) {
    const matches = new Map(), labels = new Map();
    for (const item of items) {
        for (const key of new Set([item.name.trim(), item.label || item.name.trim()]))
            matches.set(key, matches.has(key) ? null : item.id);
        labels.set(item.id, item.label || item.name);
    }
    for (const [id, label] of labels) if (!matches.get(label)) labels.set(id, label + '（' + id + '）');
    return value => {
        const select = el('select'), id = value && matches.get(value);
        select.required = true;
        select.append(new Option(value && !id ? '待确认：' + value : '请选择', ''));
        if (id) select.append(new Option(labels.get(id), id, true, true));
        select.onfocus = () => {
            select.onfocus = null;
            for (const [key, label] of labels) if (key !== id) select.append(new Option(label, key));
        };
        return select;
    };
}

async function openCatalogImport(content, kinds, onSaved) {
    const dialog = el('dialog', 'material-dialog catalog-editor catalog-import');
    const header = el('div', 'material-dialog-header'), body = el('fieldset', 'catalog-edit-body');
    const download = el('button', 'secondary', '下载模板'), upload = el('button', '', '上传'), file = el('input');
    file.type = 'file';
    file.accept = '.xls,.xlsx';
    file.hidden = true;
    const scroll = el('div', 'history-table-scroll'), table = el('table', 'history-table');
    const head = el('thead'), titles = el('tr'), list = el('tbody');
    for (const h of ['行号', ...catalogHeaders, '结果']) titles.append(el('th', '', h));
    head.append(titles);
    table.append(head, list);
    scroll.append(table);
    const footer = el('div', 'material-dialog-footer'), notice = el('span', 'muted', '正在读取供应商…');
    const cancel = el('button', 'secondary', '取消'), submit = el('button', '', '确定');
    notice.setAttribute('role', 'status');
    header.append(el('h2', '', '后勤物资 Excel导入'));
    body.append(download, upload, file, el('span', 'muted', '分类填写末级名称，供应商填写全称。带 * 的列必填。'), scroll);
    footer.append(notice, cancel, submit);
    dialog.append(header, body, footer);
    content.append(dialog);
    dialog.showModal();
    let rows = [], saving = false;
    submit.disabled = upload.disabled = true;

    function close() {
        if (!saving) {
            dialog.close();
            dialog.remove();
        }
    }

    cancel.onclick = close;
    dialog.oncancel = e => {
        e.preventDefault();
        close();
    };
    download.onclick = () => {
        const book = XLSX.utils.book_new(), sheet = XLSX.utils.aoa_to_sheet([catalogHeaders]);
        sheet['!cols'] = [24, 20, 28, 10, 24, 36, 14].map(wch => ({wch}));
        XLSX.utils.book_append_sheet(book, sheet, '后勤物资');
        writeExportWorkbook(book, '后勤物资导入模板');
    };
    const category = catalogChoiceFactory(catalogLeaves(kinds));
    let supplier;
    try {
        supplier = catalogChoiceFactory((await api('/api/logistics/suppliers')).suppliers);
    } catch (error) {
        notice.textContent = error.message;
        return;
    }
    notice.textContent = '上传后可直接修改表格，确定后逐行新增';
    upload.disabled = false;
    upload.onclick = () => file.click();

    function draw({line, values}) {
        const tr = el('tr'), result = el('td');
        tr.append(el('td', '', String(line)));
        const controls = values.map((value, i) => {
            const td = el('td'), input = i === 4 ? category(value) : i === 5 ? supplier(value) : el('input');
            if (i !== 4 && i !== 5) input.value = value;
            input.required = i !== 2;
            input.setAttribute('aria-label', '第' + line + '行' + catalogHeaders[i]);
            td.append(input);
            tr.append(td);
            return input;
        });
        tr.append(result);
        list.append(tr);

        function validate() {
            const [name, spec, manufacturer, unit, kind, supplier_id, price] = controls.map(c => c.value.trim());
            const bad = controls.find(c => c.required && !c.value.trim());
            const message = bad ? '请补全' + catalogHeaders[controls.indexOf(bad)] :
                name.length > 500 || spec.length > 500 || unit.length > 36 ? '名称、规格或单位过长' :
                    !/^\d+(\.\d{1,4})?$/.test(price) || Number(price) > 1e9 ? '价格须为 0 至 10 亿，最多四位小数' : '';
            result.textContent = message;
            result.className = message ? 'error-message' : '';
            if (message) return null;
            return {
                name,
                spec,
                manufacturer,
                unit,
                kind,
                quotes: [{supplier_id, price: String(Number(price)), is_default: true}]
            };
        }

        tr.oninput = validate;
        validate();
        return {controls, result, validate};
    }

    file.onchange = async () => {
        const chosen = file.files[0];
        if (!chosen) return;
        file.value = '';
        upload.disabled = submit.disabled = true;
        notice.textContent = '正在读取文件…';
        list.replaceChildren();
        rows = [];
        try {
            rows = catalogImportRows(await chosen.arrayBuffer()).map(draw);
            notice.textContent = chosen.name + ' · 共 ' + rows.length + ' 条';
            submit.disabled = false;
        } catch (error) {
            notice.textContent = '读取失败，' + error.message;
        } finally {
            upload.disabled = false;
        }
    };
    submit.onclick = async () => {
        if (saving) return;
        const pending = rows.filter(row => !row.done);
        const data = pending.map(row => row.validate());
        const invalid = data.indexOf(null);
        if (invalid >= 0) {
            notice.textContent = '请先修正表格中标记的问题';
            pending[invalid].result.scrollIntoView({block: 'nearest'});
            return;
        }
        saving = body.disabled = cancel.disabled = submit.disabled = true;
        submit.setAttribute('aria-busy', 'true');
        let success = 0, failed = 0, interrupted = false;
        for (const [i, row] of pending.entries()) {
            notice.textContent = '正在新增 ' + (i + 1) + ' / ' + pending.length;
            row.result.textContent = '提交中…';
            try {
                const response = await api(catalogInsertURL, {method: 'POST', body: JSON.stringify(data[i])});
                if (!response?.success) throw new Error('结果未知');
                row.done = true;
                for (const control of row.controls) control.disabled = true;
                row.result.textContent = '新增成功';
                success++;
            } catch (error) {
                failed++;
                row.result.className = 'error-message';
                row.result.textContent = error.message;
                if (!error.status || error.status === 401 || error.message.includes('未能确认')) {
                    interrupted = true;
                    row.result.textContent += '，请先核对目录';
                    for (const rest of pending.slice(i + 1)) rest.result.textContent = '未提交';
                    break;
                }
            }
        }
        const remaining = pending.length - success;
        notice.textContent = '本次成功 ' + success + ' 条，失败或待核对 ' + failed + ' 条，未提交 ' + (remaining - failed) + ' 条'
            + (interrupted ? '。提交已暂停，请先核对目录。' : '');
        saving = body.disabled = cancel.disabled = false;
        cancel.textContent = '关闭';
        submit.textContent = remaining ? '重试未完成行' : '确定';
        submit.disabled = !remaining || interrupted;
        submit.setAttribute('aria-busy', 'false');
        if (success && content.isConnected) onSaved(notice.textContent);
    };
}
