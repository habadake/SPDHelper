'use strict';

const purchaseOrderStatuses = {
  '-10': '错误', 0: '提交未确认', 4: '补货待修改', 5: '补货待审核', 10: '已保存',
  11: '已初审', 12: '已初审', 13: '已初审', 15: '已审核', 20: '已提交',
  30: '部分确认', 40: '全部确认', 50: '部分收货', 60: '已完成', 70: '已关闭'
};
const purchaseLineStatuses = {0: '未确认', 10: '已确认', 15: '部分发货', 16: '全部发货', 20: '已收货', 30: '已关闭'};
const purchaseOrderModes = {10: '低值采购', 20: '高值采购', 30: '办公用品', 40: '手术包', 50: '灭菌包', 60: '试剂'};
const closablePurchaseOrderStatuses = new Set(['20', '30', '40', '50']);
const purchaseCloseBatchSize = 50;
const purchaseCloseStreamType = 'application/x-ndjson';

const purchaseOrderFields = [
  ['billId', '采购单号', 165, true], ['status', '状态', 100, true],
  ['extDatetime2', '截止时间', 166], ['purMode', '采购方式', 106],
  ['recStocName', '收货库房', 150], ['provName', '供应商', 205],
  ['sumAmount', '总金额', 105], ['fillterName', '制单人', 100],
  ['fillDate', '制单时间', 166], ['auditor', '审核人', 100],
  ['auditDate', '审核时间', 166], ['remark', '备注', 180]
];
const purchaseOrderDetailFields = [
    ['hosGoodsId', '耗材ID', 100, true], ['lineStatus', '明细状态', 100, true],
    ['rowNumber', '行号', 80], ['hosGoodsName', '名称', 190],
  ['goodsGg', '规格', 170], ['hosPrice', '单价', 95],
  ['hosPkgQty', '采购单元', 100], ['pkgPerQty', '单元含量', 100],
    ['hosPurQty', '采购数量', 100], ['receiveHosQty', '已收货数量', 110], ['hosUnit', '单位', 80],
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
      statusCode: String(row.status),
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

function confirmPurchaseOrderClose(row, onClosed, line = null) {
    const path = '/api/purchase-orders/' + encodeURIComponent(row.billId) +
        (line ? '/lines/' + encodeURIComponent(line.id) : '') + '/close';
    const details = line ? [
        el('p', '', '仅关闭第 ' + (line.rowNumber || line.id) + ' 行 · ' + line.hosGoodsName),
        el('p', 'muted', [line.goodsGg, '采购数量 ' + line.hosPurQty + line.hosUnit, '已收货 ' + line.receiveHosQty + line.hosUnit].filter(Boolean).join(' · '))
    ] : [];
    showPurchaseCloseDialog({
        titleText: (line ? '关闭明细 · ' : '整单关闭 · ') + row.billId,
        details,
        progress: line ? '正在关闭明细…' : '正在关闭采购单…',
        supplierSignIn: !line,
        submitClose: closingReason => api(path, {method: 'POST', body: JSON.stringify({closingReason})}),
        onClosed: result => onClosed(result.status)
    });
}

async function submitPurchaseBatchClose(billIds, closingReason, onProgress) {
    const confirmed = [];
    let skipped = 0;
    let reader;
    try {
        const response = await fetch('/api/purchase-orders/batch-close', {
            method: 'POST',
            credentials: 'same-origin',
            headers: {'Content-Type': 'application/json', Accept: purchaseCloseStreamType},
            body: JSON.stringify({billIds, closingReason})
        });
        if (!response.ok) {
            const error = await response.json().catch(() => ({}));
            throw Object.assign(new Error(error.message || '批量关闭请求失败'), {status: response.status});
        }
        if (response.headers.get('Content-Type')?.split(';')[0] !== purchaseCloseStreamType) {
            const result = await response.json();
            if (Array.isArray(result.closedBillIds)) return result;
            throw new Error('批量关闭结果无效');
        }

        reader = response.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';
        while (true) {
            const {done, value} = await reader.read();
            if (done) break;
            buffer += decoder.decode(value, {stream: true});
            const lines = buffer.split('\n');
            buffer = lines.pop();
            for (const line of lines) {
                const {progress, result, error} = JSON.parse(line);
                if (error) throw Object.assign(new Error(error.message), {status: error.status});
                if (result) return result;
                if (progress) {
                    confirmed.push(...(progress.closedBillIds || []));
                    skipped = progress.skipped;
                    onProgress(progress, confirmed.length);
                }
            }
        }
    } catch (error) {
        if (error.status) throw error;
    } finally {
        if (reader) await reader.cancel().catch(() => {
        });
    }
    return {
        closedBillIds: confirmed, skipped,
        issue: '批量关闭结果未完整返回，请重新查询采购单状态后再操作。'
    };
}

function showPurchaseCloseDialog({
                                     titleText,
                                     details,
                                     progress,
                                     showBatchProgress,
                                     supplierSignIn,
                                     submitClose,
                                     onClosed
                                 }) {
    const dialog = el('dialog', 'material-dialog');
    const header = el('div', 'material-dialog-header');
    const title = el('h2', '', titleText);
    title.id = 'purchase-order-close-title';
    dialog.setAttribute('aria-labelledby', title.id);
    header.append(title);

    const form = el('form');
    const body = el('div', 'material-change-body');
    const field = el('label', 'material-change-field', '关闭原因（选填）');
    const reason = el('textarea');
    reason.rows = 3;
    reason.maxLength = 500;
    field.append(reason);
    const message = el('p', 'muted');
    message.setAttribute('role', 'status');
    message.hidden = true;
    body.append(...details, field);
    const batchProgress = showBatchProgress ? el('progress', 'material-change-progress') : null;
    if (batchProgress) {
        batchProgress.setAttribute('aria-label', '采购单批次关闭进度');
        batchProgress.hidden = true;
        body.append(batchProgress);
    }
    body.append(message);

    const footer = el('div', 'material-dialog-footer');
    const cancel = el('button', 'secondary', '取消');
    cancel.type = 'button';
    cancel.onclick = () => dialog.close();
    const signIn = el('button', 'secondary', '打开 SPD 供应商平台');
    signIn.type = 'button';
    signIn.hidden = true;
    signIn.onclick = () => {
        dialog.close();
        openPage(pageDirectory.get('spd-supplier').moduleIndex, 'spd-supplier');
    };
    const submit = el('button', '', '确认关闭');
    submit.type = 'submit';
    footer.append(signIn, cancel, submit);
    form.append(body, footer);
    dialog.append(header, form);
    dialog.oncancel = event => {
        if (submit.disabled) event.preventDefault();
    };
    dialog.onclose = () => dialog.remove();
    form.onsubmit = async event => {
        event.preventDefault();
        if (submit.disabled) return;
        const closingReason = reason.value.trim();
        submit.disabled = cancel.disabled = reason.disabled = true;
        signIn.hidden = true;
        message.hidden = false;
        message.className = 'muted';
        message.textContent = progress;
        if (batchProgress) batchProgress.hidden = false;
        let result;
        try {
            result = await submitClose(closingReason, (update, closedCount) => {
                batchProgress.max = update.totalBatches;
                batchProgress.value = update.batch - 1;
                message.textContent = `正在关闭第 ${update.batch} / ${update.totalBatches} 批（本批 ${update.batchSize} 张），` +
                    `已关闭 ${closedCount} / ${update.totalOrders} 张，已跳过 ${update.skipped} 张。`;
            });
        } catch (error) {
            if (batchProgress) {
                batchProgress.hidden = true;
                batchProgress.removeAttribute('value');
            }
            message.className = 'error-message';
            message.textContent = error.message;
            signIn.hidden = !supplierSignIn || error.status !== 428;
            submit.disabled = cancel.disabled = reason.disabled = false;
            return;
        }
        dialog.close();
        onClosed(result);
    };
    document.body.append(dialog);
    dialog.showModal();
}

async function showPurchaseOrder(row, onStatusChange) {
    const dialog = el('dialog', 'material-dialog bill-dialog purchase-order-dialog');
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
      ['关闭明细', line => confirmPurchaseOrderClose(row, () => loadDetail(line), line),
          line => line.canClose]
  ], {
      pinnedColumns: 2, showSelectAll: false,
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

    async function loadDetail(closedLine) {
        if (closedLine) {
            status.hidden = false;
            status.textContent = '明细已关闭，正在刷新…';
            grid.root.hidden = info.hidden = true;
        }
        try {
            const detail = await api('/api/purchase-orders/' + encodeURIComponent(row.billId));
            const order = detail.header;
            onStatusChange(order.status);
            if (!dialog.isConnected) return;
            info.replaceChildren();
            renderPurchaseOrderHeader(info, order);
            info.hidden = grid.root.hidden = false;
            grid.setRows(detail.purchaseList.map(line => ({
                ...line, lineStatus: purchaseLineStatuses[line.status] ?? line.status,
                hosGoodsId: String(line.hosGoodsId ?? '').match(/\d+$/)?.[0] ?? ''
            })), null, grid.pagination.page);
            status.textContent = [closedLine && '已关闭明细 · ' + closedLine.hosGoodsName, detail.receiptWarning].filter(Boolean).join('。');
            status.className = detail.receiptWarning ? 'error-message' : 'muted';
            status.hidden = !status.textContent;
        } catch (error) {
            status.className = 'error-message';
            status.textContent = (closedLine ? '明细已关闭，刷新失败，请重新查询。' : '') + error.message;
        }
    }

    await loadDetail();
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
      const control = Array.isArray(type) ? el('select', 'full-width-select') : el('input');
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
    let resultStatus = '';

    function updateStatus(billId, statusCode) {
        if (!grid.rows.some(order => order.billId === billId && order.statusCode !== statusCode)) return;
        const rows = grid.rows.map(order => order.billId === billId ? {
            ...order, statusCode, status: purchaseOrderStatuses[statusCode] ?? statusCode
        } : order);
        grid.setRows(resultStatus ? rows.filter(order => order.statusCode === resultStatus) : rows, null, grid.pagination.page);
    }

    const batchClose = el('button', 'secondary', '批量关闭');
    batchClose.type = 'button';
  const grid = new LayoutTable('purchase-orders', purchaseOrderFields, [
      ['查看', row => showPurchaseOrder(row, code => updateStatus(row.billId, code))],
      ['整单关闭', row => confirmPurchaseOrderClose(row, closedStatus => {
          updateStatus(row.billId, closedStatus);
          status.className = 'muted';
          status.textContent = '采购单 ' + row.billId + ' 已关闭';
      }), undefined, 'secondary', row => !closablePurchaseOrderStatuses.has(row.statusCode)]
  ], {pinnedColumns: 2, selectionButton: batchClose, filename: () => purchaseExportFilename('采购单管理', grid)});
    grid.clearSelection.after(batchClose);
  content.append(panel, grid.root);

    batchClose.onclick = () => {
        const selected = [...grid.selected];
        if (!selected.length) return;
        const targets = selected.filter(row => row.statusCode !== '60' && row.statusCode !== '70');
        const skippedInTable = selected.length - targets.length;
        if (!targets.length) {
            status.className = 'muted';
            status.textContent = '所选采购单均为已完成或已关闭，已跳过 ' + skippedInTable + ' 张。';
            return;
        }
        const billIds = [...new Set(targets.map(row => row.billId))];
        const details = [el('p', '', '将向供应商平台提交 ' + billIds.length + ' 张采购单的关闭请求，每批最多 ' + purchaseCloseBatchSize + ' 张。')];
        if (skippedInTable) {
            details.push(el('p', 'muted', '已跳过 ' + skippedInTable + ' 张已完成或已关闭的采购单。'));
        }
        showPurchaseCloseDialog({
            titleText: '批量关闭采购单',
            details,
            progress: '正在提交批量关闭请求…',
            showBatchProgress: true,
            supplierSignIn: true,
            submitClose: (closingReason, onProgress) => submitPurchaseBatchClose(billIds, closingReason, (update, closedCount) => {
                onProgress({...update, skipped: update.skipped + skippedInTable}, closedCount);
            }),
            onClosed: ({closedBillIds, skipped, issue, remaining}) => {
                const closed = new Set(closedBillIds);
                if (closed.size) {
                    const keepSelected = [...grid.selected].filter(row => !closed.has(row.billId));
                    for (const row of grid.rows) {
                        if (closed.has(row.billId)) {
                            row.statusCode = '70';
                            row.status = purchaseOrderStatuses[70];
                        }
                    }
                    const rows = resultStatus ? grid.rows.filter(row => row.statusCode === resultStatus) : grid.rows;
                    grid.setRows(rows, null, grid.pagination.page);
                    for (const row of keepSelected) grid.selected.add(row);
                    grid.render();
                }
                status.className = issue ? 'error-message' : 'muted';
                const summary = ['已关闭 ' + closed.size + ' 张，已跳过 ' + (skipped + skippedInTable) + ' 张。'];
                if (issue) summary.push(issue);
                if (remaining) summary.push('还有 ' + remaining + ' 张采购单尚未提交。');
                status.textContent = summary.join(' ');
            }
        });
    };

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
        resultStatus = input.status;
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
