'use strict';

class TableColumnWidths {
  constructor(table, container) {
    this.table = table;
    this.container = container;
    this.group = el('colgroup');
    this.fixedWidth = 0;
    this.flexible = new Map();
  }
  add(width, flexible = false) {
    const col = el('col');
    col.style.width = width + 'px';
    this.group.append(col);
    if (flexible) this.flexible.set(col, width);
    else this.fixedWidth += width;
    return col;
  }
  resize(col, width) {
    this.flexible.set(col, width);
    this.fit();
  }
  addActionColumn() {
    this.actionColumn = this.add(0);
  }
  fit() {
    let actionWidth = 0;
    if (this.actionColumn) {
      const contents = this.table.querySelectorAll('.table-action-content');
      actionWidth = Math.ceil(Math.max(24, ...Array.from(contents, content => content.getBoundingClientRect().width)) + 12);
      this.actionColumn.style.width = actionWidth + 'px';
    }
    const dataWidth = [...this.flexible.values()].reduce((total, width) => total + width, 0);
    const totalWidth = this.fixedWidth + dataWidth + actionWidth;
    const extra = Math.max(0, (this.container.clientWidth || 0) - totalWidth);
    let distributed = 0, configured = 0;
    for (const [col, width] of this.flexible) {
      configured += width;
      const next = Math.round(extra * configured / dataWidth);
      col.style.width = (width + next - distributed) + 'px';
      distributed = next;
    }
    if (this.pinnedCount) {
      let left = 0;
      for (let i = 0; i < this.pinnedCount; i++) {
        this.table.style.setProperty(`--pin-${i}`, left + "px");
        left += parseFloat(this.group.children[i].style.width);
      }
    }
    this.table.style.width = (totalWidth + distributed) + 'px';
  }
  observe() {
    this.fit();
    if (typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(() => {
      if (!this.table.isConnected) observer.disconnect();
      else this.fit();
    });
    observer.observe(this.container);
    observer.observe(this.table);
  }
}

class TablePagination {
  constructor({mode = 'local', pageSize = 50, onChange = () => {}} = {}) {
    this.mode = mode;
    this.page = 1;
    this.total = 0;
    this.onChange = onChange;
    this.root = el('div','pagination');
    this.info = el('div','muted');
    this.pageSize = el('select');
    this.pageSize.setAttribute('aria-label','每页条数');
    for (const size of [20,50,100,200]) this.pageSize.append(new Option(size+' 条 / 页',String(size)));
    this.pageSize.value = String(pageSize);
    this.first = el('button','secondary','首页');
    this.prev = el('button','secondary','上一页');
    this.label = el('span','page-label');
    this.next = el('button','secondary','下一页');
    this.last = el('button','secondary','末页');
    for (const button of [this.first,this.prev,this.next,this.last]) button.type='button';
    this.first.onclick=()=>this.go(1);
    this.prev.onclick=()=>this.go(this.page-1);
    this.next.onclick=()=>this.go(this.page+1);
    this.last.onclick=()=>this.go(this.pages);
    this.pageSize.onchange=()=>this.go(1);
    this.root.append(this.info);
    if(mode!=='all') this.root.append(this.pageSize,this.first,this.prev,this.label,this.next,this.last);
    this.update(1,0);
  }
  get size() { return Number(this.pageSize.value)||50; }
  get pages() { return this.mode==='all'?1:Math.max(1,Math.ceil(this.total/this.size)); }
  update(page,total,busy=false) {
    this.total=total;
    this.page=Math.max(1,Math.min(page,this.pages));
    this.busy=busy;
    this.label.textContent=this.page+' / '+this.pages+' 页';
    this.info.textContent='共 '+total.toLocaleString()+' 条';
    this.first.disabled=this.prev.disabled=busy||this.page<=1;
    this.next.disabled=this.last.disabled=busy||this.page>=this.pages;
    this.pageSize.disabled=busy;
  }
  go(page) {
    if(this.busy)return;
    this.onChange(Math.max(1,Math.min(page,this.pages)),this.size);
  }
  rows(rows) {
    return this.mode==='local'?rows.slice((this.page-1)*this.size,this.page*this.size):rows;
  }
}

// Align the decimal strings returned by SQL before adding, including signed returns.
function addDecimalStrings(left, right) {
    if (left === '' && right === '') return '';
    const [a, af] = decimalParts(left);
    const [b, bf] = decimalParts(right);
    const scale = Math.max(af.length, bf.length);
    const sum = BigInt(a + af.padEnd(scale, '0')) + BigInt(b + bf.padEnd(scale, '0'));
    if (!scale) return String(sum);
    const digits = String(sum < 0n ? -sum : sum).padStart(scale + 1, '0');
    const fraction = digits.slice(-scale).replace(/0+$/, '');
    return (sum < 0n ? '-' : '') + digits.slice(0, -scale) + (fraction ? '.' + fraction : '');
}

function decimalParts(value) {
    const [coefficient, exponent = '0'] = (value || '0').toLowerCase().split('e');
    const [whole, fraction = ''] = coefficient.split('.');
    const sign = whole.startsWith('-') ? '-' : '';
    const digits = whole.slice(sign.length) + fraction;
    const point = whole.length - sign.length + Number(exponent);
    if (point <= 0) return [sign + '0', '0'.repeat(-point) + digits];
    return [sign + digits.slice(0, point).padEnd(point, '0'), digits.slice(point)];
}

class LayoutTable {
    constructor(id, fields, actions = [], {
        showSelectAll = true,
        selectPageOnly = false,
        selectAcrossPages = false,
        showFieldSettings = true,
        showExport = true,
        selectionButton = null,
        primaryButton = null,
        filename = "表格数据.xlsx",
        exportRowNumbers = false,
        summaryExports = [],
        paginationMode = "local",
        pageSize = 50,
        loadPage = null,
        pinnedColumns = 0,
      lockedColumns = pinnedColumns,
        orderMigration = null,
        sortable = true,
        exportAll = null,
        onPageRows = null
    } = {}) {
    this.id = id;
        this.orderMigration = orderMigration;
    this.setFields(fields);
    this.actions = actions;
    this.pinnedColumns = pinnedColumns;
      this.lockedCount = Math.max(1, pinnedColumns, lockedColumns);
    this.rows = [];
    this.root = el('div', 'panel layout-table');
    this.showSelectAll = showSelectAll;
        this.selectPageOnly = selectPageOnly;
    this.filename = filename;
    this.exportRowNumbers = exportRowNumbers;
    this.selected = new Set();
    this.controls = el('div', 'material-selection-bar');
    this.selectAll = el('input', 'selection-checkbox');
    this.selectAll.type = 'checkbox';
    this.selectAll.onchange = () => {
        if (this.selectPageOnly) {
            for (const row of this.selectableRows()) {
                if (this.selectAll.checked) this.selected.add(row);
                else this.selected.delete(row);
            }
        } else this.selected = new Set(this.selectAll.checked ? this.rows : []);
      this.render();
    };
    const selection = el('label', 'selection-toggle');
        selection.append(this.selectAll, el('span', '', selectPageOnly ? '全选本页' : '全选'));
        if (showSelectAll) this.controls.append(selection);
        if (showSelectAll && selectPageOnly && selectAcrossPages) {
            const allRowsSelection = el('label', 'selection-toggle');
            this.selectAllRows = el('input', 'selection-checkbox');
            this.selectAllRows.type = 'checkbox';
            this.selectAllRows.title = '选择当前筛选结果的全部记录（跨页）';
            this.selectAllRows.onchange = () => {
                for (const row of this.rows) {
                    if (this.selectAllRows.checked) this.selected.add(row);
                    else this.selected.delete(row);
                }
                this.render();
            };
            allRowsSelection.append(this.selectAllRows, el('span', '', '全选全部'));
            this.controls.append(allRowsSelection);
        }
    this.selectionSummary = el('span', 'selection-summary');
    this.clearSelection = el('button', 'secondary', '清空选择');
    this.clearSelection.type = 'button';
    this.clearSelection.onclick = () => { this.selected.clear(); this.render(); };
    const settings = el('button', 'secondary', '字段设置');
    settings.type = 'button';
    settings.onclick = async () => { await this.ready; this.showSettings(); };
    this.error = el('span', 'error-message');
        if (showSelectAll) this.controls.append(this.selectionSummary, this.clearSelection);
    this.controls.append(el('span', 'layout-toolbar-spacer'));
        this.selectionButton = selectionButton;
        if (selectionButton) this.controls.append(selectionButton);
    if (showFieldSettings) this.controls.append(settings);
        this.summaryButtons = [];
        if (showExport) {
            for (const summary of summaryExports) {
                const label = summary.label ?? '导出汇总';
                const button = el('button', 'export-button', label);
                button.type = 'button';
                button.onclick = () => this.runExport(button, summary);
                this.summaryButtons.push({button, label});
                this.controls.append(button);
            }
    }
        if (showExport && !primaryButton) {
      this.exportButton = el('button', 'export-button', '导出');
      this.exportButton.type = 'button';
      this.exportButton.onclick = () => this.runExport(this.exportButton);
    }
        if (primaryButton || this.exportButton) this.controls.append(primaryButton || this.exportButton);
        this.controls.append(this.error);
    this.wrap = el('div', 'material-table-area layout-scroll');
    this.wrap.tabIndex = 0;
    this.loadPage = loadPage;
    this.sortable = sortable;
    this.exportAll = exportAll;
        this.onPageRows = onPageRows;
    this.loadedPageSize = pageSize;
    this.pagination = new TablePagination({mode:paginationMode,pageSize,onChange:(page,size)=>this.changePage(page,size)});
    this.root.append(this.controls, this.wrap, this.pagination.root);
    this.ready = this.id ? this.restore() : Promise.resolve();
    this.render();
  }
  setFields(fields) {
    this.fields = fields.map(([key, label, width, required, display = {type:"normal"}]) => ({key, label, width, required, display}));
    this.order = this.columnKeys();
    this.hidden = [];
    this.widths = {};
    this.sort = null;
  }
  columnKeys() { return this.fields.filter(f => f.display.column !== false).map(f => f.key); }
  async restore() {
    try {
      const saved = await api('/api/table-layout/' + this.id);
      if (!saved) return;
      const keys = this.columnKeys();
      this.order = [...new Set([...keys.slice(0, this.lockedCount), ...(Array.isArray(saved.order) ? saved.order.filter(k => keys.includes(k)) : []), ...keys])].filter(k=>keys.includes(k));
        if (this.orderMigration && (saved.orderVersion ?? 0) < this.orderMigration.version) {
            this.order = this.orderMigration.apply(this.order, saved.orderVersion ?? 0);
        }
      this.hidden = this.fields.filter(f => !f.required && saved.hidden?.includes(f.key)).map(f => f.key);
      this.widths = Object.fromEntries(this.fields.filter(f => Number.isFinite(saved.widths?.[f.key])).map(f => [f.key, Math.max(80, Math.min(800, saved.widths[f.key]))]));
      this.sort = this.sortable && keys.includes(saved.sort) ? saved.sort : null;
      this.direction = saved.direction === -1 ? -1 : 1;
      this.render();
    } catch (e) { this.error.textContent = e.message; }
  }
  save() {
    if (!this.id) return;
      const body = JSON.stringify({
          order: this.order, hidden: this.hidden, widths: this.widths, sort: this.sort, direction: this.direction,
          orderVersion: this.orderMigration?.version
      });
    this.pending = (this.pending || Promise.resolve()).catch(()=>{}).then(()=>api('/api/table-layout/'+this.id,{method:'PUT',body})).catch(e=>{this.error.textContent = e.message;});
  }
  visible() { return this.order.filter(k=>!this.hidden.includes(k)).map(k=>this.fields.find(f=>f.key===k)); }
  sorted() {
      if (!this.sort) return this.rows;
    const rows = [...this.rows];
      rows.sort((a, b) => {
      const x=a[this.sort], y=b[this.sort];
      const order=typeof x==='number' && typeof y==='number' ? x-y : String(x??'').localeCompare(String(y??''),'zh-CN',{numeric:true});
      return order*(this.direction||1);
    });
    return rows;
  }

    selectableRows() {
        return this.selectPageOnly ? this.pagination.rows(this.sorted()) : this.rows;
    }
  setRows(rows, total = null, page = 1) {
    this.rows = Array.isArray(rows) ? rows : [];
    this.selected.clear();
    this.pagination.update(page,total ?? this.rows.length);
    this.render();
  }
  async changePage(page = 1, size = this.pagination.size) {
    if(this.pagination.mode !== "server") {
      this.pagination.update(page,this.rows.length);
      this.render();
      return;
    }
    if(this.pagination.busy || !this.loadPage)return;
    const previousSize=this.loadedPageSize || this.pagination.size;
    this.pagination.update(this.pagination.page,this.pagination.total,true);
    this.error.textContent="";
    try {
      const result=await this.loadPage(page,size);
      this.loadedPageSize=size;
      this.setRows(result.rows,result.total,page);
    } catch(e) {
      this.error.textContent=e.message;
      this.pagination.pageSize.value=String(previousSize);
      this.pagination.update(this.pagination.page,this.pagination.total);
    }
  }
  updateToolbar() {
      const selectable = this.selectableRows();
      const count = this.selectPageOnly ? selectable.filter(row => this.selected.has(row)).length : this.selected.size;
      this.selectAll.checked = selectable.length > 0 && count === selectable.length;
      this.selectAll.indeterminate = count > 0 && count < selectable.length;
      this.selectAll.disabled = !selectable.length;
      if (this.selectAllRows) {
          const selectedCount = this.rows.filter(row => this.selected.has(row)).length;
          this.selectAllRows.checked = this.rows.length > 0 && selectedCount === this.rows.length;
          this.selectAllRows.indeterminate = selectedCount > 0 && selectedCount < this.rows.length;
          this.selectAllRows.disabled = !this.rows.length;
      }
    this.selectionSummary.textContent = '已选 ' + this.selected.size + ' 条';
    this.clearSelection.disabled = !this.selected.size;
      if (this.selectionButton) this.selectionButton.disabled = !this.selected.size;
      const exportDisabled = !this.hasExportRows() || !!this.exporting;
    if (this.exportButton) {
      this.exportButton.disabled = exportDisabled;
      this.exportButton.textContent = this.exporting === this.exportButton ? '正在导出…' : this.selected.size ? '导出选中内容' : '导出';
    }
      for (const {button, label} of this.summaryButtons) {
          button.disabled = exportDisabled;
          button.textContent = this.exporting === button ? '正在导出…' : label;
    }
  }
  showSettings() {
    let draft = {order:[...this.order], hidden:[...this.hidden], widths:{...this.widths}};
    const dialog = el('dialog','material-dialog layout-dialog'), header = el('div','material-dialog-header'), list = el('div','layout-list'), footer = el('div','material-dialog-footer');
    header.append(el('h2','','字段设置'));
    const reset = el('button','secondary','恢复默认'), cancel = el('button','secondary','取消'), confirm = el('button','','确定');
    footer.append(reset,cancel,confirm);dialog.append(header,list,footer);document.body.append(dialog);
    dialog.onclose = () => dialog.remove();
    cancel.onclick = () => dialog.close();
    const draw = () => {
      list.replaceChildren();
      for (const [index,key] of draft.order.entries()) {
        const field = this.fields.find(f=>f.key===key), row = el('div','layout-row'), label = el('label','selection-toggle'), check = el('input','selection-checkbox');
        check.type = 'checkbox';check.checked = !draft.hidden.includes(key);
        check.disabled = !!field.required || (check.checked && draft.order.length-draft.hidden.length===1);
        check.onchange = () => { draft.hidden = check.checked ? draft.hidden.filter(k=>k!==key) : [...draft.hidden,key]; draw(); };
        label.append(check,el('span','',field.label));
        const width = el('input','layout-width');width.type='number';width.min=80;width.max=800;width.value=draft.widths[key]||field.width;
        width.onchange=()=>{draft.widths[key]=Math.max(80,Math.min(800,Math.round(Number(width.value)||field.width)));width.value=draft.widths[key];};
        row.append(label,width,el('span','muted','px'));
        for (const [offset,title] of [[-1,'↑'],[1,'↓']]) {
          const button=el('button','secondary',title);button.disabled=index<this.lockedCount||index+offset<this.lockedCount||index+offset>=draft.order.length;
          button.onclick=()=>{if(button.disabled)return;[draft.order[index],draft.order[index+offset]]=[draft.order[index+offset],draft.order[index]];draw();};row.append(button);
        }
        list.append(row);
      }
    };
    reset.onclick=()=>{draft={order:this.columnKeys(),hidden:[],widths:{}};draw();};
    confirm.onclick=()=>{Object.assign(this,draft);this.save();this.render();dialog.close();};
    draw();dialog.showModal();
  }
  render() {
    this.updateToolbar();
    const table=el('table','material-table layout-grid'+(this.showSelectAll?' has-selection':'')),head=el('thead'),header=el('tr'),body=el('tbody');
    const widths = new TableColumnWidths(table, this.wrap);
    const fields=this.visible();
    const firstData = this.showSelectAll ? 2 : 1;
    const pinned = new Map(this.order.slice(0, this.pinnedColumns)
        .filter(key => !this.hidden.includes(key))
        .map((key, index) => [key, firstData + index]));
    widths.pinnedCount = pinned.size ? firstData + pinned.size : 0;
    const pin = (cell, field) => {
      const index = pinned.get(field.key);
      if (index === undefined) return;
      cell.style.position = "sticky";
      cell.style.left = `var(--pin-${index})`;
      cell.style.zIndex = cell.tagName === "TH" ? 3 : 1;
    };
    widths.add(76);header.append(el('th','row-number-column','序号'));
    if(this.showSelectAll){widths.add(48);header.append(el('th','selection-column','选择'));}
    let dragged=null;
    for(const field of fields){
      const startWidth=this.widths[field.key]||field.width,col=widths.add(startWidth,true);
        const sortable = this.sortable && field.display.sortable !== false;
        const th = el('th', 'data-column'), button = el(sortable ? 'button' : 'span', 'column-sort', field.label),
            handle = el('span', 'column-resize');
      if(this.sort===field.key)button.append(el('span','sort-arrow',this.direction===-1?'▼':'▲'));
        if (sortable) button.onclick = () => {
            this.direction = this.sort === field.key ? -(this.direction || 1) : 1;
            this.sort = field.key;
            this.save();
            this.render();
        };
      const movable=!!this.id && this.order.indexOf(field.key)>=this.lockedCount;
      th.draggable=movable;
      th.ondragstart=e=>{if(!movable){e.preventDefault();return;}dragged=field.key;e.dataTransfer.setData('text/plain',field.key);};
      th.ondragover=e=>{if(movable&&dragged&&dragged!==field.key&&dragged!==this.order[0]){e.preventDefault();th.classList.add('column-drop-target');}};
      th.ondragleave=()=>th.classList.remove('column-drop-target');
      th.ondragend=()=>{dragged=null;th.classList.remove('column-drop-target');};
      th.ondrop=e=>{e.preventDefault();if(movable&&dragged&&dragged!==field.key&&dragged!==this.order[0]){const target=this.order.indexOf(field.key);this.order.splice(this.order.indexOf(dragged),1);this.order.splice(target,0,dragged);this.save();this.render();}};
      handle.title='拖动调整列宽';
      handle.onpointerdown=e=>{
        if(e.button!==0)return;
        e.preventDefault();e.stopPropagation();th.draggable=false;handle.setPointerCapture(e.pointerId);
        const x=e.clientX;let width=startWidth;
        handle.onpointermove=event=>{width=Math.max(80,Math.min(800,Math.round(startWidth+event.clientX-x)));widths.resize(col,width);};
        handle.onpointerup=()=>{this.widths[field.key]=width;this.save();this.render();};
        handle.onpointercancel=()=>this.render();
      };
      pin(th, field);
      th.append(button);
      if (this.id) th.append(handle);
      header.append(th);
    }
    if(this.actions.length){widths.addActionColumn();const th=el('th','material-action-column');th.append(el('span','table-action-content','操作'));header.append(th);}
    head.append(header);
      const pageRows = this.pagination.rows(this.sorted());
      for (const [index, row] of pageRows.entries()) {
      const tr=el('tr',this.selected.has(row)?'selected-row':'');
      tr.append(el('td','row-number-column',String((this.pagination.page-1)*this.pagination.size+index+1)));
      if(this.showSelectAll){
        const td=el('td','selection-column'),check=el('input','selection-checkbox');check.type='checkbox';check.checked=this.selected.has(row);
        check.onchange=()=>{if(check.checked)this.selected.add(row);else this.selected.delete(row);tr.classList.toggle('selected-row',check.checked);this.updateToolbar();};
        td.append(check);tr.append(td);
      }
      const cells = new Map();
      for (const field of fields) {
        const value = String(row[field.key] ?? '');
        const td = el('td', '', value);
          if (field.display.editor) td.replaceChildren(field.display.editor(row));
          else td.title = value;
        pin(td, field);
        cells.set(field.key, td);
        tr.append(td);
      }
      for (const field of this.fields) {
        const display = field.display;
        if (display.type !== 'stamp') continue;
        const config = display.stamp;
        const value = String(row[field.key] ?? '');
        const appearance = config.values[value];
        const target = config.target || field.key;
        const cell = cells.get(target);
        if (!cell || !Object.hasOwn(config.values, value) || !appearance) continue;
        const stamp = createTableStamp(appearance, config.direction);
        if (target === field.key) {
          cell.replaceChildren(stamp);
          cell.classList.add('table-stamp-only');
        } else {
          cell.classList.add('table-stamp-target');
          const position = config.position || 'top';
          stamp.classList.add('table-stamp-' + position);
          if (position === 'after') {
            const content = el('span', 'table-stamp-content', cell.textContent);
            const wrapper = el('span', 'table-stamp-inline');
            wrapper.append(content, stamp);
            cell.replaceChildren(wrapper);
            cell.title += ' ' + appearance.text;
            continue;
          }
          cell.append(stamp);
        }
      }
      if(this.actions.length){
        const td=el('td','material-action-column'), actionContent=el('div','table-action-content');
        for(const [label,action,visible=()=>true,buttonClass='secondary',disabled] of this.actions){
          if(!visible(row))continue;
          const b=el('button',buttonClass+' material-history-button',label);
          b.type='button';
          if (disabled) b.disabled = disabled(row);
          b.onclick=()=>action(row,b);
          actionContent.append(b);
        }
        td.append(actionContent);tr.append(td);
      }
      body.append(tr);
    }
    table.append(widths.group,head,body);this.wrap.replaceChildren(table);
    widths.observe();
    if(!this.rows.length)this.wrap.append(el('p','muted layout-empty','暂无数据'));
      this.onPageRows?.(pageRows);
  }

    hasExportRows() {
        return this.rows.length > 0 || Boolean(this.exportAll && this.selected.size);
  }
  async runExport(button, summary) {
      if (this.exporting || !this.hasExportRows()) return;
    this.exporting = button;
    this.error.textContent = '';
    button.setAttribute('aria-busy', 'true');
    this.updateToolbar();
    try { await this.export(summary); }
    catch (e) { this.error.textContent = e.message; }
    finally {
      this.exporting = null;
      button.setAttribute('aria-busy', 'false');
      this.updateToolbar();
    }
  }
  async export(summary) {
      if (summary?.download) return summary.download();
    let fields = this.visible();
    if(this.exportAll)return this.exportAll(fields);
    for (const field of this.fields) {
      if (field.display.column === false && field.display.type === 'stamp') {
        const targetIndex = fields.findIndex(f => f.key === field.display.stamp.target);
        if (targetIndex !== -1) fields.splice(targetIndex + 1, 0, field);
      }
    }
    let rows = this.sorted();
    if (this.selected.size) rows = rows.filter(r => this.selected.has(r));
    if (summary) ({fields, rows} = summary.prepare(fields, rows));
    const columns = fields.map(f=>f.label);
    if(this.exportRowNumbers) columns.unshift('序号');
    const body = JSON.stringify({columns,rows:rows.map((r,index)=>{
      const cells=fields.map(f=>String(r[f.key]??''));
      if(this.exportRowNumbers) cells.unshift(String(index+1));
      return cells;
    })});
    const filename = summary?.filename ?? this.filename;
    const downloadName = typeof filename === 'function' ? filename() : filename;
    const response=await fetch('/api/table-export',{method:'POST',headers:{'Content-Type':'application/json'},body});
    if(!response.ok)throw new Error('导出失败');
      await downloadTableWorkbook(response, downloadName);
  }
}

async function downloadTableWorkbook(response, filename) {
    const url = URL.createObjectURL(await response.blob());
    const link = el('a');
    link.href = url;
    link.download = filename;
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function createTableStamp({text, color, engraving}, direction = 'straight') {
  const stamp = el('span', 'table-stamp' + (direction === 'diagonal' ? ' table-stamp-diagonal' : ''));
  stamp.setAttribute('role', 'img');
  stamp.setAttribute('aria-label', text);
  const width = Math.max(44, Array.from(text).length * 14 + 12);
  const escaped = text.replace(/[&<>]/g, char => ({'&':'&amp;', '<':'&lt;', '>':'&gt;'})[char]);
  const label = (fill) => `<text x="${width / 2}" y="16" text-anchor="middle" font-family="Microsoft YaHei, sans-serif" font-size="14" fill="${fill}">${escaped}</text>`;
  const artwork = engraving === 'intaglio'
    ? `<mask id="cut"><rect width="${width}" height="22" fill="white"/>${label('black')}</mask><rect width="${width}" height="22" fill="${color}" mask="url(#cut)"/>`
    : `<rect x=".75" y=".75" width="${width - 1.5}" height="20.5" fill="none" stroke="${color}" stroke-width="1.5"/>${label(color)}`;
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="22" viewBox="0 0 ${width} 22">${artwork}</svg>`;
  stamp.style.width = width + 'px';
  stamp.style.backgroundImage = 'url("data:image/svg+xml,' + encodeURIComponent(svg) + '")';
  return stamp;
}

const billStatusDisplay = {
  type: 'stamp',
  column: false,
  stamp: {
    target: 'id',
    position: 'after',
    direction: 'straight',
    values: {
      '保存': {text:'保存', color:'#f5c400', engraving:'relief'},
      '提交': {text:'提交', color:'#f5c400', engraving:'relief'},
      '生效': {text:'生效', color:'#25843b', engraving:'intaglio'},
      '驳回': {text:'驳回', color:'#c62828', engraving:'relief'}
    }
  }
};
const billFields=[['id','单据ID',240,true],['maintainStatus','产品信息维护',190],['status','状态',100,false,billStatusDisplay],['fillDate','制单日期',180],['fillName','制单人',120],['reviewerUser','审核人',120],['review','审核意见',180],['validationDate','生效日期',180]];
const detailFields=[['hosGoodsId','耗材ID',160,true],['hosGoodsName','商品名称',220],['hosGoodsGg','规格型号',180],['oldValue','变更前',160],['newValue','变更后',160],['remark','备注',220],['unit','单位',80],['price','价格',100],['cname','供应商',200],['mfrsName','生产厂家',200],['certificateCode','注册证号',180]];
const transitFields=[['hosGoodsId','耗材ID',160,true],['hosGoodsName','耗材名称',220],['hosGoodsGg','规格型号',180],['billId','在途订单号',180,true],['explain','在途类型',120],['deptId','库存所在科室',180]];
const billStatuses={10:'保存',20:'提交',30:'生效',40:'驳回'};
// 原版 productKeyInfoMgr 的 PRODUCT_KEY_INFO_MGR_OPTIONS，分组本身不是单据类型。
const changeTypeGroups = {
  '商品信息': [
    [10,'商品启用'], [11,'商品停用'], [20,'商品启用临采'], [21,'商品停用临采'],
    [30,'商品启用采购'], [31,'商品停止采购'], [40,'商品启用计费'], [41,'商品停用计费'],
    [50,'低值耗材'], [51,'高值耗材'], [52,'检验试剂'], [56,'捐赠物资'],
    [53,'E码管理'], [54,'原厂码管理'], [55,'UDI管理'], [90,'JDE编码修改'], [91,'包装数'],
    [60,'HIS编码修改'], [61,'医保编码修改'], [62,'医保规格修改'], [63,'医保型号修改'],
    [69,'医保型号/规格/编码修改'], [64,'原因备注修改'],
    [70,'商品启用计入成本'], [71,'商品停用计入成本'], [92,'默认结算方式'],
    [100,'启用RFID标签管理'], [101,'停用RFID标签管理'],
    [102,'阳采ID'], [103,'阳采编码'], [104,'阳光采购单价'], [105,'是否线上采购'],
    [106,'HRP编码修改'], [107,'产品分类修改'], [108,'医保单件名称修改'],
    [109,'招标编码修改'], [110,'院内招标时间修改'],
    [111,'合规天数计算规则修改'], [112,'合规天数计算值修改'], [113,'是否植入性耗材修改'],
    [114,'阳光平台组件编码修改'], [115,'是否骨科不备货'],
    [116,'配套设备编码修改'], [117,'配套设备名称修改'], [118,'商品子类']
  ],
  '拓展字段': [
    [251,'带量采购'], [252,'重点监管'], [254,'危险属性变更'], [255,'采购类别'],
    [256,'线上采购类别'], [257,'18类具体项'], [258,'费用小类'], [259,'限制请购'],
    [260,'是否手工核销结算'], [261,'收费分类'], [262,'赠送分类'], [263,'是否设备配套'],
    [264,'准入方式'], [265,'是否18类管控耗材'], [266,'是否GCP'], [267,'是否专项资金'],
    [268,'分类方式'], [269,'病案归并'], [270,'费用类别'], [271,'医保分类'],
    [272,'物资编码'], [273,'集采项目名称']
  ]
};
const changeTypes = {
  ...Object.fromEntries(Object.values(changeTypeGroups).flat()),
  // 原版按医院配置追加的类型，兼容历史单据显示。
  65:'27位医保编码修改', 66:'20位医保编码修改', 67:'特殊高值标记'
};
function changeBillRow(row) {
  return {
    ...row,
    validationDate: row.expiredDate,
    status: billStatuses[row.status] || row.status,
    maintainStatus: Object.hasOwn(changeTypes, row.maintainStatus) ? changeTypes[row.maintainStatus] : row.maintainStatus
  };
}

function changeBillDetailRow(row) {
    const id = String(row.hosGoodsId ?? '').trim();
    return {...row, fullGoodsId: id, hosGoodsId: id.match(/\d+$/)?.[0] ?? id};
}

function transitSelection(selected) {
    return Array.from(selected, ({billId, explain, fullGoodsId}) => ({billId, explain, hosGoodsId: fullGoodsId}));
}

function renderTransitResults(panel, results) {
    const counts = {成功: 0, 跳过: 0, 失败: 0};
    const list = el('ul', 'material-change-results');
    for (const result of results) {
        counts[result.status]++;
        const goods = changeBillDetailRow(result).hosGoodsId;
        const label = [result.status, result.billId, goods && '物资 ' + goods, result.message].filter(Boolean).join(' · ');
        list.append(el('li', result.status === '失败' ? 'error-message' : '', label));
    }
    const summary = Object.entries(counts).map(([key, value]) => key + ' ' + value).join('　');
    panel.replaceChildren(el('summary', '', summary + '　查看处理结果'), list);
    panel.open = counts.失败 > 0;
    panel.hidden = false;
}
async function showChangeBill(row, {transit=false, audit=false, onChanged=()=>{}} = {}) {
  const dialog=el('dialog','material-dialog bill-dialog'),header=el('div','material-dialog-header'),footer=el('div','material-dialog-footer'),status=el('p','muted','正在加载…');
  header.append(el('h2','',(transit?'在途单据':audit?'审核申请单':'申请单明细')+' · '+row.id));
    const baseURL = '/api/change-bills/' + encodeURIComponent(row.id);
    const closeTransit = transit ? el('button', 'bill-danger-button', '关闭在途单') : null;
    const results = el('details', 'transit-results');
    results.hidden = true;
    const grid = new LayoutTable(transit ? 'change-transit' : 'change-detail', transit ? transitFields : detailFields, [], {
        selectionButton: closeTransit,
        filename: transit ? '在途单据.xlsx' : '申请单明细.xlsx',
        paginationMode: 'all'
    });
  const close=el('button','secondary','关闭');
  close.type='button';close.onclick=()=>dialog.close();footer.append(close);
  const review=el('textarea','bill-review-input'),reviewLabel=el('label','bill-review-label');
  review.placeholder='请输入审批意见（驳回必填）';
  review.rows=3;
  reviewLabel.append(el('span','','审批意见'),review);
  const approve=el('button','bill-approve-button','审核'),reject=el('button','bill-danger-button','驳回');
  approve.type=reject.type='button';
  approve.disabled=reject.disabled=true;
  let bill=null,processing=false;
  async function submit(mode){
    if(processing||!bill)return;
    if(mode==='reject'&&!review.value.trim()){status.hidden=false;status.className='error-message';status.textContent='驳回时需填写审批意见！';review.focus();return;}
    processing=true;
    approve.disabled=reject.disabled=close.disabled=review.disabled=true;
    status.hidden=false;status.className='muted';status.textContent='正在处理单据…';
    try{
      await api('/api/change-bills/'+encodeURIComponent(row.id)+'/'+mode,{method:'POST',body:JSON.stringify({version:bill.version,review:review.value})});
      dialog.close();
      await onChanged();
    }catch(e){
      status.className='error-message';status.textContent=e.message;
      if(e.status===409)bill=null;
    }finally{
      processing=false;
      close.disabled=review.disabled=false;
      approve.disabled=reject.disabled=!bill;
    }
  }
  approve.onclick=()=>submit('approve');
  reject.onclick=()=>submit('reject');
    dialog.append(header, status);
    if (transit) {
        dialog.append(results);
        closeTransit.type = 'button';
        closeTransit.onclick = async () => {
            if (processing || !grid.selected.size) return;
            const rows = transitSelection(grid.selected);
            processing = close.disabled = closeTransit.disabled = grid.root.inert = true;
            results.hidden = true;
            status.hidden = false;
            status.className = 'muted';
            status.textContent = '正在核对并处理 ' + rows.length + ' 条在途记录…';
            let error = '';
            try {
                const data = await api(baseURL + '/transit-close', {
                    method: 'POST', body: JSON.stringify({rows}), timeoutMs: 1800000
                });
                renderTransitResults(results, data);
            } catch (e) {
                error = e.status ? e.message : '未能确认全部关闭结果，请核对单据状态。';
            }
            grid.setRows([]);
            status.textContent = '正在刷新在途单…';
            try {
                const data = await api(baseURL + '/transit');
                grid.setRows((data || []).map(changeBillDetailRow));
            } catch (e) {
                error += ' 刷新失败，请重新打开在途单。' + e.message;
            } finally {
                status.textContent = error;
                status.className = 'error-message';
                status.hidden = !error;
                processing = close.disabled = grid.root.inert = false;
            }
        };
    }
    dialog.append(grid.root);
  if(audit){dialog.append(reviewLabel);footer.append(approve,reject);}
  dialog.append(footer);document.body.append(dialog);
  dialog.oncancel=e=>{if(processing)e.preventDefault();};
  dialog.onclose=()=>dialog.remove();dialog.showModal();
  try{
      const data = await api(baseURL + '/' + (transit ? 'transit' : 'detail'));
    await grid.ready;
    if(!dialog.isConnected)return;
      grid.setRows(((transit ? data : data.subList) || []).map(changeBillDetailRow));
      status.hidden = true;
    if(audit){
      review.value=data.review??'';
      if(String(data.status)==='20'&&data.version!=null){
        bill=data;approve.disabled=reject.disabled=false;
      }else{
        status.hidden=false;status.className='error-message';status.textContent='单据状态或版本已变化，请关闭窗口并刷新后重试';
      }
    }
  }catch(e){status.className='error-message';status.textContent=e.message;}
}
function renderChangeBills(content) {
  const filters=el('form','bill-filters');
  const inputs={};
    for (const [key, label] of [['id', '单据ID'], ['keyword', '物资ID、名称、规格'], ['fillName', '制单人'], ['status', '状态'], ['maintainStatus', '变更类型'], ['sFillDate', '开始日期'], ['eFillDate', '结束日期']]) {
    const isSelect=key==='status'||key==='maintainStatus';
    const input=el(isSelect?'select':'input');
    if(isSelect){
      input.append(new Option('全部',''));
      if(key==='maintainStatus'){
        input.className='bill-change-type';
        for(const [label,types] of Object.entries(changeTypeGroups)){
          const group=el('optgroup');
          group.label=label;
          for(const [value,name] of types)group.append(new Option(name,String(value)));
          input.append(group);
        }
      }else{
        for(const [value,name] of Object.entries(billStatuses))input.append(new Option(name,value));
      }
    } else if (key.endsWith('Date')) input.type = 'date'; else input.placeholder = key === 'keyword' ? '输入关键词模糊查询' : label;
    const l=el('label');l.append(el('span','',label),input);filters.append(l);inputs[key]=input;
  }
  const search=el('button','','查询');search.type='submit';filters.append(search);
  let query={};
  const refresh=async(deleted=false)=>{
    const page=deleted?Math.min(grid.pagination.page,Math.max(1,Math.ceil((grid.pagination.total-1)/grid.pagination.size))):grid.pagination.page;
    await grid.changePage(page);
  };
  let deleting=false;
  async function deleteBill(row,button){
    if(deleting||grid.pagination.busy||!confirm('确认删除单据 '+row.id+' 吗？'))return;
    deleting=true;button.disabled=true;
    try{
      await api('/api/change-bills/'+encodeURIComponent(row.id)+'/delete',{method:'POST',body:JSON.stringify({version:row.version})});
      await refresh(true);
    }catch(e){grid.error.textContent=e.message;}
    finally{deleting=false;button.disabled=false;}
  }
  const grid=new LayoutTable('change-bills',billFields,[
    ['查看申请单',r=>showChangeBill(r)],
    ['查看在途单',r=>showChangeBill(r,{transit:true})],
    ['删除',deleteBill,r=>['保存','驳回'].includes(r.status),'bill-danger-button'],
    ['审核',r=>showChangeBill(r,{audit:true,onChanged:refresh}),r=>r.status==='提交','bill-approve-button']
  ], {
    filename:'产品变更单.xlsx',
    paginationMode:'server',
    loadPage:async(page,rows)=>{
      search.disabled=true;
      try {
        const result=await api('/api/change-bills',{method:'POST',body:JSON.stringify({page,rows,queryObject:query})});
        return {total:Number(result.total)||0,rows:(result.data||[]).map(changeBillRow)};
      } finally {search.disabled=false;}
    }
  });
  content.append(filters,grid.root);
  filters.onsubmit=e=>{
    e.preventDefault();
    if(grid.pagination.busy)return;
      query = Object.fromEntries(Object.entries(inputs).filter(([, v]) => v.value.trim()).map(([k, v]) => [k, v.value.trim()]));
    grid.changePage(1);
  };
  grid.ready.then(()=>grid.changePage(1));
}

function renderChangeDetails(content) {
    const form = el('form', 'bill-filters'), inputs = {};
    for (const [key, label, options] of [
        ['kind', '维护类型', changeTypes], ['keyword', '产品ID、名称、规格'],
        ['start', '生效开始日期'], ['end', '生效结束日期'], ['bill', '变更单号'], ['status', '状态', billStatuses]
    ]) {
        const input = el(options ? 'select' : 'input');
        if (options) {
            input.append(new Option('全部', ''));
            for (const [value, name] of Object.entries(options)) input.append(new Option(name, value));
            if (key === 'kind') input.className = 'bill-change-type';
        } else if (key === 'start' || key === 'end') input.type = 'date';
        else input.placeholder = key === 'keyword' ? '输入关键词模糊查询' : label;
        const field = el('label');
        field.append(el('span', '', label), input);
        form.append(field);
        inputs[key] = input;
    }
    const search = el('button', '', '查询'), reset = el('button', 'secondary', '重置');
    search.type = 'submit';
    reset.type = 'reset';
    form.append(search, reset);
    const url = '/api/change-details';
    let applied = {types: changeTypes}, pending = null;
    const grid = new LayoutTable('change-details', [
        ['bill', '变更单ID', 130, true], ['goods', '耗材ID', 110, true], ['name', '名称', 210, true], ['spec', '规格', 170, true],
        ['his', 'HIS编码', 140], ['platform', '省平台编码', 155], ['unit', '单位', 75], ['price', '价格', 110],
        ['status', '状态', 85], ['kind', '维护类型', 180], ['before', '变更前', 180], ['after', '变更后', 180],
        ['remark', '备注', 220], ['created', '制单时间', 175], ['effective', '生效时间', 175],
        ['maker', '制单人', 110], ['reviewer', '审核人', 110], ['manufacturer', '厂家', 220], ['certificate', '注册证', 200]
    ], [], {
        showSelectAll: false, pinnedColumns: 4, sortable: false, paginationMode: 'server',
        async loadPage(page, size) {
            const query = pending || applied;
            pending = null;
            search.disabled = reset.disabled = true;
            try {
                const data = await api(url, {method: 'POST', body: JSON.stringify({...query, page, size})});
                applied = query;
                grid.wrap.scrollTop = 0;
                return data;
            } finally {
                search.disabled = reset.disabled = false;
            }
        },
        async exportAll(fields) {
            const body = JSON.stringify({...applied, fields: fields.map(f => f.key)});
            const stamp = new Date().toLocaleString('sv-SE').replace(/[-: ]/g, '');
            await exportReportWithProgress(grid, url + '/export', body, `产品变更明细_${grid.pagination.total}条_${stamp}.xlsx`);
        }
    });
    form.onsubmit = e => {
        e.preventDefault();
        if (grid.pagination.busy) return;
        pending = {types: changeTypes};
        for (const [key, input] of Object.entries(inputs)) pending[key] = input.value.trim();
        grid.changePage(1);
    };
    form.onreset = () => queueMicrotask(() => form.requestSubmit());
    content.append(form, grid.root);
    grid.ready.then(() => grid.changePage(1));
}
