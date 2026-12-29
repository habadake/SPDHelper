'use strict';

function createSupplierPicker({prefix='', initial='', load, onChange, allowAll=true}) {
  let suppliers=[];
  const supplierGroup=el('div','filter-field'),supplierCombo=el('div','supplier-combo'),supplierInput=el('input'),supplierValue=el('input');
  supplierInput.id=prefix+'filter-supplier';
  supplierInput.placeholder='输入供应商名称搜索';
  supplierInput.autocomplete='off';
  supplierInput.maxLength=500;
  supplierInput.disabled=true;
  supplierInput.setAttribute('role','combobox');
  supplierInput.setAttribute('aria-autocomplete','list');
  supplierInput.setAttribute('aria-expanded','false');
  supplierInput.setAttribute('aria-controls',prefix+'supplier-options');
  supplierValue.type='hidden';supplierValue.name='supplier_id';supplierValue.value=initial||'';
  const supplierClear=el('button','supplier-clear','×');
  supplierClear.type='button';
  supplierClear.setAttribute('aria-label',allowAll?'清空供应商筛选':'清空供应商选择');
  supplierClear.disabled=true;
  const supplierPopup=el('div','supplier-popup'),supplierCount=el('div','supplier-count'),supplierOptions=el('div','supplier-options');
  supplierPopup.hidden=true;
  supplierOptions.id=prefix+'supplier-options';
  supplierOptions.setAttribute('role','listbox');
  supplierOptions.setAttribute('aria-label','供应商');
  supplierPopup.append(supplierCount,supplierOptions);
  const supplierLabel=el('label','','供应商（加载中...）');
  supplierLabel.htmlFor=supplierInput.id;
  const supplierHint=el('span','muted'),supplierRetry=el('button','secondary','重新加载');
  supplierRetry.type='button';
  supplierRetry.hidden=true;
  supplierCombo.append(supplierInput,supplierClear,supplierPopup,supplierValue);supplierGroup.append(supplierLabel,supplierCombo,supplierHint,supplierRetry);
  let supplierMatches=[],activeSupplier=-1;
  function selectedSupplierName() {
    if(!supplierValue.value)return '';
    const current=suppliers.find(item=>item.id===supplierValue.value);
    return current ? current.name||current.id : '原选供应商';
  }
  function closeSupplier() {
    supplierPopup.hidden=true;
    supplierInput.setAttribute('aria-expanded','false');
    supplierInput.removeAttribute('aria-activedescendant');
    supplierInput.value=selectedSupplierName();
  }
  function chooseSupplier(supplier) {
    supplierValue.value=supplier.id;
    closeSupplier();
    onChange?.();
  }
  function drawSuppliers(query='') {
    const word=query.trim().toLocaleLowerCase();
    const matches=suppliers.filter(item=>!word||((item.name||'')+' '+item.id).toLocaleLowerCase().includes(word));
    supplierCount.textContent='匹配 '+matches.length+' / '+suppliers.length+' 个供应商';
    supplierMatches=allowAll?[{id:'',name:'全部供应商'},...matches]:matches;
    if(activeSupplier>=supplierMatches.length)activeSupplier=-1;
    supplierOptions.replaceChildren();
    supplierMatches.forEach((supplier,index)=>{
      const option=el('button','supplier-option'+(index===activeSupplier?' highlighted':''));
      option.type='button';
      option.tabIndex=-1;
      option.id=prefix+'supplier-option-'+index;
      option.setAttribute('role','option');
      option.setAttribute('aria-selected',String(supplierValue.value===supplier.id));
      option.append(el('span','',supplier.name||supplier.id));
      if(supplier.id)option.append(el('small','',supplier.id));
      option.onmousedown=e=>e.preventDefault();
      option.onclick=()=>chooseSupplier(supplier);
      supplierOptions.append(option);
    });
    if(!matches.length&&word)supplierOptions.append(el('div','supplier-empty','没有匹配的供应商'));
    supplierPopup.hidden=false;
    supplierInput.setAttribute('aria-expanded','true');
    if(activeSupplier>=0)supplierInput.setAttribute('aria-activedescendant',prefix+'supplier-option-'+activeSupplier);
    else supplierInput.removeAttribute('aria-activedescendant');
  }
  supplierInput.addEventListener('focus',()=>{activeSupplier=-1;drawSuppliers();supplierInput.select();});
  supplierInput.addEventListener('input',e=>{e.stopPropagation();activeSupplier=-1;drawSuppliers(supplierInput.value);});
  supplierInput.addEventListener('change',e=>e.stopPropagation());
  supplierInput.addEventListener('blur',closeSupplier);
  supplierInput.addEventListener('keydown',e=>{
    if(e.isComposing||!['Escape','ArrowDown','ArrowUp','Enter'].includes(e.key))return;
    e.preventDefault();
    e.stopPropagation();
    if(e.key==='Escape'){closeSupplier();return;}
    if(e.key==='ArrowDown'||e.key==='ArrowUp'){
      if(supplierPopup.hidden)drawSuppliers();
      activeSupplier=Math.max(0,Math.min(supplierMatches.length-1,activeSupplier+(e.key==='ArrowDown'?1:-1)));
      drawSuppliers(supplierInput.value===selectedSupplierName()?'':supplierInput.value);
      supplierOptions.children[activeSupplier]?.scrollIntoView({block:'nearest'});
      return;
    }
    if(supplierPopup.hidden){drawSuppliers();return;}
    const first=allowAll?1:0;
    if(supplierMatches[activeSupplier])chooseSupplier(supplierMatches[activeSupplier]);
    else if(supplierMatches[first])chooseSupplier(supplierMatches[first]);
    else if(allowAll&&!supplierInput.value.trim())chooseSupplier(supplierMatches[0]);
  });
  supplierClear.onclick=()=>{chooseSupplier({id:''});supplierInput.focus();};

  async function loadSuppliers() {
    supplierLabel.textContent='供应商（加载中...）';
    supplierHint.textContent='';
    supplierInput.disabled=supplierClear.disabled=true;
    supplierClear.setAttribute('aria-busy','true');
    supplierRetry.hidden=true;
    try {
      suppliers=await load();
      if(!supplierGroup.isConnected)return;
      supplierLabel.textContent='供应商';
      supplierInput.value=selectedSupplierName();
      supplierInput.disabled=supplierClear.disabled=false;
    } catch(error) {
      if(!supplierGroup.isConnected)return;
      if(error.status===401)showLogin(error.message);
      else {
        supplierLabel.textContent='供应商';
        supplierHint.textContent='供应商加载失败';
        supplierRetry.hidden=false;
      }
    } finally {supplierClear.setAttribute('aria-busy','false');}
  }
  supplierRetry.onclick=loadSuppliers;
  return {group:supplierGroup, get value(){return supplierValue.value;}, get selectedName(){return selectedSupplierName();}, reset(){supplierValue.value='';closeSupplier();}, load:loadSuppliers};
}

function createReportDepartmentField(id,onChange,title='科室',loadOptions=()=>api('/api/dept-import/departments')) {
  const departments=createDepartmentPicker({dropdown:true,onChange});
  const group=el('div','logistics-departments'),label=el('label','',title);
  label.htmlFor=departments.toggle.id=id;
  const retry=el('button','secondary','重新加载科室');
  retry.type='button';
  retry.hidden=true;
  group.append(label,departments.picker,retry);
  async function load() {
    retry.hidden=true;
    departments.toggle.disabled=true;
    try {
      const data=await loadOptions();
      if(!group.isConnected)return;
      departments.setOptions(data.departments);
      departments.toggle.disabled=false;
    } catch(e) {
      if(!group.isConnected)return;
      if(e.status===401)showLogin(e.message);
      else {retry.hidden=false;retry.title=e.message;}
    }
  }
  retry.onclick=load;
  return {...departments,group,load};
}

function createDepartmentPicker({
                                    dropdown = false,
                                    floating = false,
                                    single = false,
                                    id,
                                    allowAll = false,
                                    emptyLabel = '全部科室（可多选）',
                                    onChange
                                } = {}) {
    if (single) return createSingleDepartmentPicker({id, allowAll, onChange});
  const chosen=new Set();
  let options=null, matches=[], disabled=false;
  const picker=el('div','dept-picker'),toggle=el('button','dept-picker-toggle','请选择科室（可多选）');
  toggle.type='button';
    toggle.setAttribute('aria-expanded', String(!dropdown));
  const popup=el('div','dept-picker-popup'),search=el('input');
  search.placeholder='输入科室名称或编码缩小范围';
  search.maxLength=200;
  search.setAttribute('aria-label','搜索科室');
  const selectionTools=el('div','dept-picker-tools'),all=el('input','selection-checkbox'),allLabel=el('label','selection-toggle'),count=el('span','muted'),clear=el('button','secondary','清空');
  all.type='checkbox';
  clear.type='button';
  allLabel.append(all,el('span','','全选当前列表'));
  selectionTools.append(allLabel,count,clear);
  const list=el('div','dept-picker-list');
  list.setAttribute('role','group');
  list.setAttribute('aria-label','科室列表');
  popup.append(search,selectionTools,list);
  picker.append(toggle,popup);
    if (floating) {
        popup.popover = 'auto';
        toggle.popoverTargetElement = popup;
        search.autofocus = true;
        popup.addEventListener('beforetoggle', event => {
            toggle.setAttribute('aria-expanded', String(event.newState === 'open'));
        });
    }
  function expand(open) {
      if (floating) {
          popup.togglePopover(open);
          return;
      }
    popup.hidden=!open;
    toggle.setAttribute('aria-expanded',String(open));
  }
  function sync() {
    search.disabled=disabled||!options;
    all.disabled=disabled||!matches.length;
    clear.disabled=disabled||!chosen.size;
    const selected=matches.filter(item=>chosen.has(item.id)).length;
    all.checked=matches.length>0&&selected===matches.length;
    all.indeterminate=selected>0&&selected<matches.length;
    toggle.textContent='请选择科室（已选 '+chosen.size+' 个）';
    if(dropdown) {
      const names=(options||[]).filter(item=>chosen.has(item.id)).map(item=>item.name);
      toggle.title=names.join('、');
        toggle.textContent = names.length > 1 ? '已选 ' + names.length + ' 个科室' : names[0] || emptyLabel;
    }
  }
  function renderList() {
    const word=search.value.trim().toLocaleLowerCase();
    matches=(options||[]).filter(item=>!word||[item.name,item.code,item.id].join(' ').toLocaleLowerCase().includes(word));
    count.textContent='匹配 '+matches.length+' / '+(options||[]).length+' 个科室';
    list.replaceChildren();
    for(const department of matches) {
      const label=el('label','dept-picker-option'),checkbox=el('input','selection-checkbox');
      checkbox.type='checkbox';
      checkbox.checked=chosen.has(department.id);
      checkbox.disabled=disabled;
      checkbox.onchange=()=>{
        if(checkbox.checked)chosen.add(department.id);
        else chosen.delete(department.id);
        sync();
        onChange?.();
      };
      label.append(checkbox,el('span','',department.name),el('small','',department.code||department.id));
      list.append(label);
    }
    if(!matches.length)list.append(el('div','supplier-empty',options?'没有匹配的科室':'正在读取科室目录…'));
    sync();
  }

    if (!floating) toggle.onclick = () => {
        expand(popup.hidden);
        if (dropdown && !popup.hidden) search.focus();
    };
  search.addEventListener('input',renderList);
  all.onchange=()=>{
    for(const department of matches){
      if(all.checked)chosen.add(department.id);
      else chosen.delete(department.id);
    }
    renderList();
    onChange?.();
  };
  clear.onclick=()=>{chosen.clear();renderList();onChange?.();};
  if(dropdown) {
    picker.addEventListener('keydown',event=>{
        if (!floating && event.key === 'Escape') {
            expand(false);
            toggle.focus();
        }
      if(event.key==='Enter'&&event.target===search)event.preventDefault();
    });
      if (!floating) {
          expand(false);
          picker.addEventListener('focusout', () => {
              setTimeout(() => {
                  if (!picker.contains(document.activeElement)) expand(false);
              }, 0);
          });
      }
  }
  renderList();
  return {
    picker, toggle, chosen, close:()=>expand(false),
    setOptions(items){options=items;renderList();},
    setSelected(ids,selected){
      if(disabled)return;
      for(const id of ids){
        if(selected)chosen.add(id);
        else chosen.delete(id);
      }
      renderList();
      onChange?.();
    },
    setDisabled(value,busy=false){
      clear.setAttribute('aria-busy',String(busy));
      if(disabled!==value){disabled=value;renderList();}
    },
    reset(){search.value='';chosen.clear();renderList();expand(!dropdown);onChange?.();}
  };
}

function createSingleDepartmentPicker({id, allowAll, onChange}) {
    const picker = el('div', 'supplier-combo department-combo');
    const input = el('input');
    input.id = id;
    input.type = 'text';
    input.autocomplete = 'off';
    input.placeholder = allowAll ? '全部科室 · 输入名称或编码' : '输入科室名称或编码';
    input.setAttribute('role', 'combobox');
    input.setAttribute('aria-autocomplete', 'list');
    input.setAttribute('aria-expanded', 'false');
    const popup = el('div', 'supplier-popup');
    popup.hidden = true;
    const list = el('div', 'supplier-options');
    list.id = id + '-options';
    list.setAttribute('role', 'listbox');
    list.setAttribute('aria-label', '科室');
    input.setAttribute('aria-controls', list.id);
    popup.append(list);
    picker.append(input, popup);

    let options = [], matches = [], value = '', active = -1;

    function close() {
        popup.hidden = true;
        input.setAttribute('aria-expanded', 'false');
        input.removeAttribute('aria-activedescendant');
        input.value = options.find(item => item.id === value)?.name || value;
    }

    function select(id) {
        const changed = id !== value;
        value = id;
        close();
        if (changed) onChange?.();
    }

    function highlight(index) {
        list.children[active]?.classList.remove('highlighted');
        active = index;
        const option = list.children[active];
        if (option) {
            option.classList.add('highlighted');
            input.setAttribute('aria-activedescendant', option.id);
            option.scrollIntoView({block: 'nearest'});
        } else input.removeAttribute('aria-activedescendant');
    }

    function open(query = '') {
        const word = query.trim().toLocaleLowerCase();
        matches = options.filter(item => [item.name, item.code, item.id].join(' ').toLocaleLowerCase().includes(word));
        if (allowAll && !word) matches.unshift({id: '', name: '全部科室'});
        list.replaceChildren();
        matches.forEach((item, index) => {
            const option = el('button', 'supplier-option');
            option.type = 'button';
            option.tabIndex = -1;
            option.id = list.id + '-' + index;
            option.setAttribute('role', 'option');
            option.setAttribute('aria-selected', String(item.id === value));
            option.append(el('span', '', item.name || item.id));
            if (item.id) option.append(el('small', '', [item.code, item.id].filter(Boolean).join(' · ')));
            option.onmousedown = event => event.preventDefault();
            option.onclick = () => select(item.id);
            list.append(option);
        });
        if (!matches.length) list.append(el('div', 'supplier-empty', '没有匹配的科室'));
        highlight(-1);
        popup.hidden = false;
        input.setAttribute('aria-expanded', 'true');
    }

    input.onfocus = () => {
        open();
        input.select();
    };
    input.onclick = () => {
        if (popup.hidden) {
            open();
            input.select();
        }
    };
    input.onblur = close;
    input.oninput = () => open(input.value);
    input.onkeydown = event => {
        if (event.isComposing || !['ArrowDown', 'ArrowUp', 'Enter', 'Escape'].includes(event.key)) return;
        if (event.key === 'Escape' && popup.hidden) return;
        event.preventDefault();
        event.stopPropagation();
        if (event.key === 'Escape') close();
        else if (event.key === 'Enter') {
            if (popup.hidden) open();
            else if (matches.length) select(matches[active < 0 ? 0 : active].id);
        } else {
            if (popup.hidden) open();
            if (!matches.length) return;
            const index = event.key === 'ArrowDown' ? active + 1 : (active < 0 ? matches.length - 1 : active - 1);
            highlight(Math.max(0, Math.min(index, matches.length - 1)));
        }
    };

    return {
        picker, input,
        get value() {
            return value;
        },
        setValue(id) {
            value = options.some(item => item.id === id) ? id : '';
            close();
        },
        setOptions(items, id = value) {
            options = items;
            this.setValue(id);
        }
    };
}
