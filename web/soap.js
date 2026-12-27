'use strict';

function renderSOAP(content) {
  const form = el('form', 'panel logistics-panel soap-panel');
  const heading = el('div', 'panel-heading');
  const submit = el('button', '', '调用');
  submit.type = 'submit';
  submit.disabled = true;
  heading.append(el('h2', '', 'SPD / HRP 接口'), submit);

  const filters = el('fieldset', 'logistics-filters');
  const select = el('select');
  select.append(new Option('选择接口', ''));
  select.disabled = true;
  const interfaceLabel = el('label', 'filter-field');
  interfaceLabel.append(el('span', '', '接口'), select);
  filters.append(interfaceLabel);
  const details = el('fieldset', 'soap-details');
  const detailRows = el('div');
  const add = el('button', 'secondary', '添加明细');
  add.type = 'button';
  details.append(el('legend', '', '计费明细'), detailRows, add);
  details.hidden = true;
  const status = el('p', 'error');
  status.hidden = true;
  status.setAttribute('role', 'alert');
  form.append(heading, filters, details, status);

  let interfaces = [];
  let selected;
  let inputs = new Map();
  const items = new Map();
  const grid = new LayoutTable(null, [], [], {
    showSelectAll: false,
    showFieldSettings: false,
    paginationMode: 'local',
    exportAll(fields) {
      const values = grid.sorted().map(row => fields.map(field => row[field.key] ?? ''));
      const sheet = XLSX.utils.aoa_to_sheet([fields.map(field => field.label), ...values]);
      const book = XLSX.utils.book_new();
      XLSX.utils.book_append_sheet(book, sheet, '接口结果');
      const timestamp = new Date().toLocaleString('sv-SE').replaceAll(/[-:]/g, '').replace(' ', '_');
      XLSX.writeFile(book, `${selected.id}_${values.length}条_${timestamp}.xlsx`);
    }
  });
  content.append(form, grid.root);

  function message(text = '') {
    status.textContent = text;
    status.hidden = !text;
  }

  function parameterFields(container, fields) {
    const controls = new Map();
    for (const field of fields) {
      const group = el('label', 'filter-field');
      const input = el('input');
      input.type = field.type === 'quantity' ? 'number' : field.type || 'text';
      if (input.type === 'number') input.step = 'any';
      if (input.type === 'datetime-local') input.step = '1';
      input.required = !!field.required;
      input.name = field.key;
      input.autocomplete = 'off';
      group.append(el('span', '', field.label), input);
      container.append(group);
      controls.set(field.key, input);
    }
    return controls;
  }

  function addItem() {
    const row = el('div', 'logistics-filters');
    items.set(row, parameterFields(row, selected.items));
    const remove = el('button', 'secondary', '删除明细');
    remove.type = 'button';
    remove.onclick = () => {
      row.remove();
      items.delete(row);
      if (!items.size) addItem();
    };
    row.append(remove);
    detailRows.append(row);
  }

  function showRows(rows) {
    const keysInRows = new Set();
    for (const row of rows) {
      for (const key of Object.keys(row)) keysInRows.add(key);
    }
    const columns = (selected?.columns || []).filter(({key}) => !rows.length || keysInRows.has(key));
    columns.forEach(({key}) => keysInRows.delete(key));
    for (const key of [...keysInRows].sort()) columns.push({key, label: key});
    grid.setFields(columns.map(({key, label}) => {
      const width = Math.max(120, Math.min(300, label.length * 15 + 36));
      return [key, label, width];
    }));
    // Row values stay as strings to retain identifiers and exact decimal values.
    grid.setRows(rows.map(row => Object.assign(Object.create(null), row)));
    grid.wrap.scrollTop = 0;
    grid.wrap.scrollLeft = 0;
    grid.error.textContent = '';
  }

  add.onclick = addItem;
  select.onchange = () => {
    selected = interfaces.find(item => item.id === select.value);
    filters.replaceChildren(interfaceLabel);
    inputs = parameterFields(filters, selected?.fields || []);
    items.clear();
    detailRows.replaceChildren();
    details.hidden = !selected?.items?.length;
    if (!details.hidden) addItem();
    submit.disabled = !selected;
    submit.textContent = selected?.id === 'SPI103' ? '提交计费' : '查询';
    message();
    showRows([]);
  };

  form.onsubmit = async event => {
    event.preventDefault();
    if (!selected || submit.disabled) return;
    const values = controls => Object.fromEntries([...controls].map(([key, input]) => [key, input.value.trim()]));
    const params = values(inputs);
    if (params.start_date && params.start_date > params.end_date) {
      message('结束日期不能早于开始日期');
      return;
    }
    if (selected.id === 'SPI103' && !confirm(`确认向 SPD 提交 ${items.size} 条计费明细？`)) return;
    const label = submit.textContent;
    const body = JSON.stringify({interface: selected.id, params, items: [...items.values()].map(values)});
    message();
    showRows([]);
    filters.disabled = details.disabled = submit.disabled = true;
    submit.setAttribute('aria-busy', 'true');
    submit.textContent = '正在调用…';
    grid.pagination.update(1, 0, true);
    try {
      const result = await api('/api/soap/call', {method: 'POST', body, timeoutMs: 630000});
      if (content.isConnected) showRows(result.rows);
    } catch (error) {
      if (!content.isConnected) return;
      if (error.status === 401) showLogin(error.message);
      else message(error.message);
    } finally {
      filters.disabled = details.disabled = submit.disabled = false;
      submit.removeAttribute('aria-busy');
      submit.textContent = label;
      grid.pagination.update(grid.pagination.page, grid.pagination.total);
    }
  };

  api('/api/soap/interfaces').then(result => {
    if (!content.isConnected) return;
    interfaces = result;
    for (const item of interfaces) select.append(new Option(item.label, item.id));
    select.disabled = false;
    if (interfaces.length) {
      select.value = interfaces[0].id;
      select.onchange();
    }
  }).catch(error => {
    if (!content.isConnected) return;
    if (error.status === 401) showLogin(error.message);
    else message(error.message);
  });
}
