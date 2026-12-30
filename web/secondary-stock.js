'use strict';

function renderSecondaryStock(content) {
    const form = el('form', 'panel logistics-panel');
    const heading = el('div', 'panel-heading');
    const search = el('button', '', '查询'), reset = el('button', 'secondary', '重置');
    search.type = 'submit';
    reset.type = 'button';
    const status = el('span', 'muted'), error = el('p', 'error');
    status.setAttribute('role', 'status');
    error.setAttribute('role', 'alert');
    error.hidden = true;
    heading.append(el('h2', '', '筛选条件'), status, search, reset);
    const filters = el('fieldset', 'logistics-filters secondary-stock-filters');
    form.append(heading, filters, error);

    function field(label, control, id, wrapper = control) {
        const group = el('div', 'filter-field'), title = el('label', '', label);
        if (id) control.id = 'secondary-stock-' + id;
        title.htmlFor = control.id;
        group.append(title, wrapper);
        filters.append(group);
    }

    let options, loadedParams;
    const department = createDepartmentPicker({single: true, allowAll: true, id: 'secondary-stock-dept'});
    field('科室', department.input, '', department.picker);
    const keyword = el('input'), mode = el('select'), temporary = el('select');
    const maker = el('input'), certificate = el('input'), uniqueCode = el('input');
    field('物资ID / 名称 / 规格', keyword, 'keyword');
    mode.append(new Option('全部', ''), new Option('高值', '20'), new Option('低值', '10'));
    field('物资类型', mode, 'mode');
    temporary.append(new Option('全部', ''), new Option('是', 'yes'), new Option('否', 'no'));
    field('是否临采', temporary, 'temporary');
    const supplier = createSupplierPicker({prefix: 'secondary-stock-', load: async () => options.suppliers});
    filters.append(supplier.group);
    field('厂家', maker, 'maker');
    field('注册证号', certificate, 'certificate');
    field('高值唯一码', uniqueCode, 'unique-code');
    for (const input of [keyword, maker, certificate, uniqueCode]) input.maxLength = 500;

    const grid = new LayoutTable('secondary-stock', [
        ['goods_id', '物资ID', 105, true], ['name', '名称', 200], ['spec', '规格', 165],
        ['maker', '厂家', 200], ['department', '库存科室', 150], ['qty', '库存数量', 105], ['batch', '批号', 120],
        ['supplier', '供应商', 200], ['price', '价格', 90], ['amount', '总金额', 105],
        ['production_date', '生产日期', 115], ['expiry', '有效期', 115], ['in_time', '入库时间', 165],
        ['temporary', '是否临采', 95],
        ['volume', '是否带量', 95], ['certificate', '注册证号', 175], ['icd_code', '医保编码27位', 235],
        ['his_code', 'HIS编码', 110], ['platform_code', '省平台编码', 135], ['unique_code', '高值唯一码', 150],
        ['mode', '物资类型', 95], ['financial_kind', '财务分类', 140]
    ], [], {
        pinnedColumns: 1,
        summaryExports: [{
            label: '盘点表导出',
            async download() {
                const response = await fetch('/api/secondary-stock/inventory?' + loadedParams);
                if (!response.ok) {
                    const result = await response.json().catch(() => ({}));
                    if (response.status === 401) return showLogin(result.message);
                    throw new Error(result.message || '盘点表导出失败');
                }
                if (content.isConnected) await downloadTableWorkbook(response, '二级库存盘点表.xlsx');
            }
        }, {
            label: '库存求和导出',
            download() {
                const detailFields = new Set(['batch', 'production_date', 'expiry', 'in_time', 'unique_code']);
                const requiredFields = new Set(['goods_id', 'qty', 'amount']);
                const fields = grid.order
                    .filter(key => !detailFields.has(key) && (!grid.hidden.includes(key) || requiredFields.has(key)))
                    .map(key => grid.fields.find(field => field.key === key));
                const combinedFields = fields.map(field => field.key)
                    .filter(key => !requiredFields.has(key) && key !== 'price');
                const groups = new Map();
                for (const row of exportRows()) {
                    let group = groups.get(row.goods_id);
                    if (!group) {
                        group = {
                            ...row, qty: '', amount: '',
                            values: Object.fromEntries(combinedFields.map(key => [key, new Set()]))
                        };
                        groups.set(row.goods_id, group);
                    }
                    group.qty = addDecimalStrings(group.qty, row.qty);
                    group.amount = addDecimalStrings(group.amount, String(row.amount));
                    for (const key of combinedFields) {
                        if (row[key] != null && row[key] !== '') group.values[key].add(row[key]);
                    }
                }
                const rows = Array.from(groups.values(), group => {
                    for (const key of combinedFields) group[key] = [...group.values[key]].join('、');
                    return {...group, amount: Number(group.amount)};
                });
                exportWorkbook(fields, rows, '二级库存求和');
            }
        }],
        orderMigration: {
            version: 2,
            apply(order, version) {
                const columns = order.filter(key => key !== 'in_time' && (version >= 1 || key !== 'department'));
                if (version < 1) columns.splice(columns.indexOf('qty'), 0, 'department');
                columns.splice(columns.indexOf('expiry') + 1, 0, 'in_time');
                return columns;
            }
        },
        exportAll(fields) {
            exportWorkbook(fields, exportRows(), '二级库存管理');
        }
    });

    function exportRows() {
        const sorted = grid.sorted();
        return grid.selected.size ? sorted.filter(row => grid.selected.has(row)) : sorted;
    }

    function exportWorkbook(fields, data, title) {
        const rows = [['序号', ...fields.map(column => column.label)]];
        for (const [index, row] of data.entries()) {
            const cells = fields.map(({key}) => {
                const value = row[key] ?? '';
                return key === 'qty' && value !== '' ? Number(value) : value;
            });
            rows.push([index + 1, ...cells]);
        }
        const book = XLSX.utils.book_new();
        XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet(rows), title);
        XLSX.writeFile(book, title + '.xlsx');
    }

    content.append(form, grid.root);

    let busy = false;

    async function load() {
        if (busy) return;
        busy = filters.disabled = search.disabled = reset.disabled = grid.root.inert = true;
        error.hidden = true;
        status.textContent = '正在查询二级库存…';
        grid.setRows([]);
        try {
            if (!options) {
                options = await api('/api/secondary-stock/options');
                if (!content.isConnected) return;
                department.setOptions(options.departments, options.default_dept_id);
                await supplier.load();
            }
            const params = new URLSearchParams({
                dept_id: department.value, keyword: keyword.value.trim(), mode: mode.value,
                temporary: temporary.value, supplier_id: supplier.value, maker: maker.value.trim(),
                certificate: certificate.value.trim(), unique_code: uniqueCode.value.trim()
            });
            const data = await api('/api/secondary-stock?' + params);
            await grid.ready;
            if (!content.isConnected) return;
            loadedParams = params;
            grid.setRows(data.rows);
            grid.wrap.scrollTop = 0;
            status.textContent = '查询完成，共 ' + data.rows.length + ' 条';
        } catch (e) {
            if (!content.isConnected) return;
            if (e.status === 401) return showLogin(e.message);
            status.textContent = '';
            error.textContent = e.message;
            error.hidden = false;
        } finally {
            busy = filters.disabled = search.disabled = reset.disabled = grid.root.inert = false;
        }
    }

    form.onsubmit = event => {
        event.preventDefault();
        load();
    };
    reset.onclick = () => {
        department.setValue(options?.default_dept_id || '');
        keyword.value = mode.value = temporary.value = maker.value = certificate.value = uniqueCode.value = '';
        supplier.reset();
        load();
    };
    load();
}
