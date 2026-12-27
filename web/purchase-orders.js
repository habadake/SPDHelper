'use strict';

const purchaseOrderStatuses = {
  '-10': '错误', 0: '提交未确认', 4: '补货待修改', 5: '补货待审核', 10: '已保存',
  11: '已初审', 12: '已初审', 13: '已初审', 15: '已审核', 20: '已提交',
  30: '部分确认', 40: '全部确认', 50: '部分收货', 60: '已完成', 70: '已关闭'
};
const purchaseOrderModes = {10: '低值采购', 20: '高值采购', 30: '办公用品', 40: '手术包', 50: '灭菌包', 60: '试剂'};

const purchaseOrderFields = [
  ['billId', '采购单号', 165, true], ['status', '状态', 100, true],
  ['extDatetime2', '截止时间', 166], ['purMode', '采购方式', 106],
  ['recStocName', '收货库房', 150], ['provName', '供应商', 205],
  ['sumAmount', '总金额', 105], ['fillterName', '制单人', 100],
  ['fillDate', '制单时间', 166], ['auditor', '审核人', 100],
  ['auditDate', '审核时间', 166], ['remark', '备注', 180]
];
const purchaseOrderDetailFields = [
  ['hosGoodsId', '耗材ID', 100, true], ['hosGoodsName', '名称', 190],
  ['goodsGg', '规格', 170], ['hosPrice', '单价', 95],
  ['hosPkgQty', '采购单元', 100], ['pkgPerQty', '单元含量', 100],
  ['hosPurQty', '采购数量', 100], ['hosUnit', '单位', 80],
  ['confirmQty', '确认数量', 100], ['purAmount', '采购金额', 110],
  ['mfrsName', '厂家', 180]
];

const purchaseTimestamp = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
  hour: '2-digit', minute: '2-digit', second: '2-digit'
});

function formatPurchaseDate(value) {
  if (value == null || value === '') return '';
  const plain = typeof value === 'string' && /^(\d{4}-\d{2}-\d{2})(?:[ T](\d{2}:\d{2}:\d{2})(?:\.\d+)?)?$/.exec(value);
  if (plain) return plain[2] ? plain[1] + ' ' + plain[2] : plain[1];
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? String(value) : purchaseTimestamp.format(date);
}

function purchaseExportFilename(title, grid) {
  const [date, time] = purchaseTimestamp.format(new Date()).split(' ');
  return title + '(' + (grid.selected.size || grid.rows.length) + '条)_' +
    date.replaceAll('-', '') + '_' + time.replaceAll(':', '') + '.xlsx';
}

function purchaseOrderRow(row) {
  return {
    ...row,
    status: purchaseOrderStatuses[row.status] ?? row.status,
    purMode: purchaseOrderModes[row.purMode] ?? row.purMode,
    extDatetime2: formatPurchaseDate(row.extDatetime2),
    fillDate: formatPurchaseDate(row.fillDate),
    auditDate: formatPurchaseDate(row.auditDate)
  };
}

function renderPurchaseOrderHeader(container, order) {
  const kinds = {0: '手工采购', 1: '请购采购', 2: '补货采购'};
  const settlements = {0: '正常消耗点结算', 1: '入中心库结算', 2: '不结算', 3: '建德结算', 4: '边仓结算'};
  const fields = [
    ['采购单号', order.billId], ['采购类型', kinds[order.purKind] ?? order.purKind],
    ['供应商', order.provName, true],
    ['请购机构', order.purchaseOrg], ['请购科室', order.purchaseDept], ['收货科室', order.receiveDept, true],
    ['制单时间', formatPurchaseDate(order.fillDate)], ['制单人', order.fillterName],
    ['二级供应商', order.subProvName, true],
    ['数量', order.quantity], ['金额', order.sumAmount], ['备注', order.remark, true],
    ['状态', purchaseOrderStatuses[order.status] ?? order.status], ['截止时间', formatPurchaseDate(order.extDatetime2)],
    ['结算方式', settlements[order.settlement] ?? order.settlement, true]
  ];
  for (const [label, value, wide] of fields) {
    const field = el('div', wide ? 'purchase-order-info-wide' : '');
    field.append(el('dt', '', label), el('dd', '', value || '—'));
    container.append(field);
  }
}

async function showPurchaseOrder(row) {
  const dialog = el('dialog', 'material-dialog bill-dialog');
  const header = el('div', 'material-dialog-header');
  const title = el('h2', '', '采购单明细 · ' + row.billId);
  title.id = 'purchase-order-detail-title';
  dialog.setAttribute('aria-labelledby', title.id);
  header.append(title);
  const status = el('p', 'muted', '正在加载采购单明细…');
  status.setAttribute('role', 'status');
  const info = el('dl', 'purchase-order-info');
  info.hidden = true;
  const grid = new LayoutTable('purchase-order-detail', purchaseOrderDetailFields, [
    ['关闭明细', () => {}, undefined, 'secondary', () => true]
  ], {
    showSelectAll: false,
    filename: () => purchaseExportFilename('采购单明细_' + row.billId, grid)
  });
  grid.root.hidden = true;
  const footer = el('div', 'material-dialog-footer');
  const close = el('button', 'secondary', '关闭');
  close.type = 'button';
  close.onclick = () => dialog.close();
  footer.append(close);
  dialog.append(header, status, info, grid.root, footer);
  dialog.onclose = () => dialog.remove();
  document.body.append(dialog);
  dialog.showModal();
  try {
    const detail = await api('/api/purchase-orders/' + encodeURIComponent(row.billId));
    if (!dialog.isConnected) return;
    renderPurchaseOrderHeader(info, detail.header);
    info.hidden = false;
    grid.root.hidden = false;
    grid.setRows(detail.purchaseList.map(line => ({
      ...line, hosGoodsId: String(line.hosGoodsId ?? '').match(/\d+$/)?.[0] ?? ''
    })));
    status.hidden = true;
  } catch (error) {
    status.className = 'error-message';
    status.textContent = error.message;
  }
}

function renderPurchaseOrders(content) {
  const panel = el('section', 'panel filter-panel purchase-order-filters');
  const heading = el('div', 'panel-heading');
  heading.tabIndex = 0;
  const actions = el('div', 'filter-actions');
  const form = el('form', 'material-filters');
  form.id = 'purchase-order-filters';
  const supplier = createSupplierPicker({
    prefix: 'purchase-order-',
    load: async () => (await api('/api/purchase-orders/suppliers')).suppliers
  });
  const fields = [
    ['billId', '采购单号', 'text'], ['supplier'],
    ['purMode', '物资类型', [[20, '高值'], [10, '低值'], [60, '试剂']]],
    ['status', '状态', [4, 5, 10, 11, 15, 20, 30, 40, 50, 60, 70].map(code => [code, purchaseOrderStatuses[code]])],
    ['startDate', '制单时间起', 'date'], ['endDate', '制单时间止', 'date'],
    ['goodsName', '产品ID／名称', 'text'], ['goodsGg', '规格型号', 'text']
  ];
  const inputs = {};
  for (const [name, label, type] of fields) {
    if (name === 'supplier') {
      form.append(supplier.group);
      continue;
    }
    const wrapper = el('div', 'filter-field');
    const labelNode = el('label', '', label);
    const control = el(Array.isArray(type) ? 'select' : 'input');
    control.id = 'purchase-order-filter-' + name;
    labelNode.htmlFor = control.id;
    if (Array.isArray(type)) {
      control.append(new Option('全部', ''));
      for (const [value, text] of type) control.append(new Option(text, value));
    } else {
      control.type = type;
      if (type === 'text') control.maxLength = 200;
    }
    inputs[name] = control;
    wrapper.append(labelNode, control);
    form.append(wrapper);
  }
  const query = el('button', '', '查询');
  query.type = 'submit';
  query.setAttribute('form', form.id);
  const reset = el('button', 'secondary', '重置');
  reset.type = 'reset';
  reset.setAttribute('form', form.id);
  const status = el('span', 'muted');
  status.setAttribute('role', 'status');
  actions.append(query, reset);
  heading.append(el('h2', '', '筛选条件'), actions, status, createFilterLock(panel, 'spdhelper_purchase_order_filter_locked'));
  panel.append(heading, form);
  const grid = new LayoutTable('purchase-orders', purchaseOrderFields, [
    ['查看', showPurchaseOrder],
    ['整单关闭', () => {}, undefined, 'secondary', () => true]
  ], {pinnedColumns: 2, filename: () => purchaseExportFilename('采购单管理', grid)});
  content.append(panel, grid.root);

  async function search() {
    if (query.disabled) return;
    const input = Object.fromEntries(Object.entries(inputs).map(([key, control]) => [key, control.value.trim()]));
    input.provId = supplier.value;
    const invalidRange = input.startDate && input.endDate && input.startDate > input.endDate;
    status.className = invalidRange ? 'error-message' : 'muted';
    status.textContent = invalidRange ? '制单开始日期不能晚于结束日期' : '正在加载采购单…';
    if (invalidRange) return;
    query.disabled = reset.disabled = true;
    query.setAttribute('aria-busy', 'true');
    grid.setRows([]);
    try {
      const rows = await api('/api/purchase-orders', {method: 'POST', body: JSON.stringify(input)});
      if (content.isConnected) grid.setRows(rows.map(purchaseOrderRow));
      status.textContent = '';
    } catch (error) {
      status.className = 'error-message';
      status.textContent = error.message;
    } finally {
      query.disabled = reset.disabled = false;
      query.removeAttribute('aria-busy');
    }
  }
  form.onsubmit = event => { event.preventDefault(); search(); };
  form.onreset = event => {
    event.preventDefault();
    for (const control of Object.values(inputs)) control.value = control.defaultValue ?? '';
    supplier.reset();
    search();
  };
  const now = new Date();
  inputs.startDate.defaultValue = purchaseTimestamp.format(new Date(now - 30 * 86400000)).slice(0, 10);
  inputs.endDate.defaultValue = purchaseTimestamp.format(now).slice(0, 10);
  supplier.load();
  search();
}
