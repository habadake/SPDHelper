'use strict';

function defaultStockClassificationMonth(now = new Date()) {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit'
  }).formatToParts(now);
  const date = Object.fromEntries(parts.map(({ type, value }) => [type, value]));
  return new Date(Date.UTC(Number(date.year), Number(date.month) - (Number(date.day) < 11 ? 2 : 1), 1))
    .toISOString().slice(0, 7);
}

function renderStockClassification(content) {
  const title = '物资入库分类汇总三';
  const endpoint = '/api/reports/stock-classification';
  const form = el('form', 'panel logistics-panel');
  const heading = el('div', 'panel-heading');
  const search = el('button', '', '查询');
  const download = el('button', 'secondary', '导出 XLSX');
  search.type = 'submit';
  download.type = 'button';
    heading.append(el('h2', '', title), download);
    const fields = el('fieldset', 'logistics-filters stock-classification-filters');
  const monthField = el('div', 'filter-field');
  const label = el('label', '', '结算月份');
  const month = el('input');
  month.id = 'stock-classification-month';
  month.type = 'month';
  month.required = true;
  month.value = defaultStockClassificationMonth();
  label.htmlFor = month.id;
  monthField.append(label, month);
  const supplier = createSupplierPicker({
    prefix: 'stock-classification-',
    load: async () => (await api(endpoint + '/suppliers')).suppliers
  });
    fields.append(monthField, supplier.group, search);
  const error = el('p', 'error');
  error.setAttribute('role', 'alert');
  error.hidden = true;
  form.append(heading, fields, error);

  const panel = el('div', 'panel stock-classification-results');
  const wrap = el('div', 'table-wrap stock-classification-table');
  const table = el('table');
  const head = el('thead'), body = el('tbody'), foot = el('tfoot');
  table.append(head, body, foot);
  wrap.append(table);
  const pager = el('div', 'stock-classification-pager');
  const previous = el('button', 'secondary', '上一页');
  const next = el('button', 'secondary', '下一页');
  previous.type = next.type = 'button';
  const status = el('span', 'muted');
  status.setAttribute('role', 'status');
  pager.append(previous, status, next);
  panel.append(wrap, pager);
    content.classList.add('stock-classification-page');
  content.append(form, panel);

  const pageSize = 50;
  let report = null, resultMonth = '', page = 0;
  function appendRow(section, values, tag) {
    const row = el('tr');
    for (const value of values) row.append(el(tag, '', value));
    section.append(row);
  }
  function draw() {
    const count = report?.rows.length ?? 0;
    const pages = Math.max(1, Math.ceil(count / pageSize));
    wrap.hidden = !report;
    panel.hidden = !report;
    download.disabled = !count;
    previous.disabled = page === 0;
    next.disabled = page + 1 >= pages;
    status.textContent = count ? `第 ${page + 1} / ${pages} 页，共 ${count} 条` : '暂无数据';
    head.replaceChildren();
    body.replaceChildren();
    foot.replaceChildren();
    if (!report) return;
    appendRow(head, report.columns, 'th');
    for (const row of report.rows.slice(page * pageSize, (page + 1) * pageSize)) appendRow(body, row, 'td');
    if (report.total.length) appendRow(foot, report.total, 'td');
  }
  previous.onclick = () => { page--; draw(); wrap.scrollTop = 0; };
  next.onclick = () => { page++; draw(); wrap.scrollTop = 0; };
  form.onsubmit = async event => {
    event.preventDefault();
    if (search.disabled) return;
    const filters = { month: month.value, supplier_id: supplier.value };
    search.disabled = fields.disabled = true;
    search.setAttribute('aria-busy', 'true');
    search.textContent = '查询中…';
    error.hidden = true;
    report = null;
    page = 0;
    draw();
    try {
      report = await api(endpoint, { method: 'POST', body: JSON.stringify(filters) });
      resultMonth = filters.month;
      draw();
      wrap.scrollTop = wrap.scrollLeft = 0;
    } catch (e) {
      if (!content.isConnected) return;
      if (e.status === 401) showLogin(e.message);
      else { error.textContent = e.message; error.hidden = false; }
    } finally {
      search.disabled = fields.disabled = false;
      search.removeAttribute('aria-busy');
      search.textContent = '查询';
    }
  };
  download.onclick = () => {
    const rows = report.rows.concat(report.total.length ? [report.total] : []);
    const values = rows.map(([name, ...amounts]) => [name, ...amounts.map(amount => Number(amount))]);
    const sheet = XLSX.utils.aoa_to_sheet([report.columns, ...values]);
    rows.forEach((row, r) => row.slice(1).forEach((amount, c) => {
      sheet[XLSX.utils.encode_cell({ r: r + 1, c: c + 1 })].z = amount === '0.0' ? '0.0' : '0.00';
    }));
    const book = XLSX.utils.book_new();
    XLSX.utils.book_append_sheet(book, sheet, title);
      writeExportWorkbook(book, `${title}_${resultMonth}`);
  };
  draw();
  supplier.load();
}
