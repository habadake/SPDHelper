'use strict';

function levelAdjustChanges(selected, limited) {
    return Array.from(selected, row => {
        const actual = String(row.newQty ?? '').trim();
        if (!/^(0|[1-9]\d{0,15})(\.\d{1,2})?$/.test(actual)) {
            throw new Error(row.id + ' 请填写非负的实际库存数，最多保留两位小数');
        }
        if (limited && Number(actual) > Number(row.qty)) {
            throw new Error(row.id + ' 实际库存数不能超过库存数');
        }
        return {id: row.id, version: row.version, qty: row.qty, actual, remark: row.remark ?? ''};
    });
}

function renderLevelAdjust(content) {
    const form = el('form', 'panel logistics-panel');
    const heading = el('div', 'panel-heading'), hint = el('span', 'muted');
    hint.setAttribute('role', 'status');
    const query = el('button', '', '查询'), reset = el('button', 'secondary', '重置');
    query.type = 'submit';
    reset.type = 'button';
    heading.append(el('h2', '', '三级库平账'), hint, query, reset);
    const fields = el('fieldset', 'logistics-filters');
    const error = el('p', 'error');
    error.hidden = true;
    error.setAttribute('role', 'alert');
    form.append(heading, fields, error);

    function field(key, title, control) {
        const group = el('div', 'filter-field'), label = el('label', '', title);
        label.htmlFor = control.id = 'level-adjust-' + key;
        group.append(label, control);
        fields.append(group);
        return control;
    }

    const dept = createDepartmentPicker({single: true, id: 'level-adjust-dept'});
    const deptGroup = el('div', 'filter-field'), deptLabel = el('label', '', '科室');
    deptLabel.htmlFor = dept.input.id;
    deptGroup.append(deptLabel, dept.picker);
    fields.append(deptGroup);
    dept.input.disabled = true;
    const keyword = field('keyword', '物资ID / 名称 / 规格', el('input'));
    keyword.placeholder = '输入部分 ID、名称或规格';
    const zero = field('zero', '库存是否为 0', el('select'));
    zero.append(new Option('全部', ''), new Option('否', '0'), new Option('是', '1'));
    const charging = field('charging', '是否收费', el('select'));
    charging.append(new Option('全部', ''), new Option('是', '1'), new Option('否', '0'));
    charging.value = '1';

    let limited = false, busy = false, applied = null, dirty = false, home = '';
    let departmentsLoaded = false;

    function editor(key, label) {
        return {
            editor(row) {
                const input = el('input', 'level-adjust-input');
                input.setAttribute('aria-label', label + ' ' + row.id);
                input.placeholder = label;
                if (key === 'newQty') {
                    input.type = 'number';
                    input.min = '0';
                    input.step = '0.01';
                    if (limited) input.max = row.qty;
                }
                input.value = row[key] ?? '';
                input.oninput = () => {
                    row[key] = input.value;
                    dirty = true;
                };
                return input;
            }
        };
    }

    const save = el('button', '', '生成平库单');
    const grid = new LayoutTable('level-adjust', [
        ['id', '三级库单号', 195, true], ['product', '产品ID', 110], ['goodsName', '商品名称', 185, true],
        ['goodsGg', '规格型号', 140], ['made', '产地', 95], ['qty', '库存数', 100, true],
        ['newQty', '实际库存数', 150, true, editor('newQty', '实际库存数')],
        ['remark', '调整备注', 175, true, editor('remark', '调整备注')],
        ['useQty', '扣费数', 95], ['returnQty', '退费数', 95], ['price', '医院单价', 110],
        ['hisLsPrice', 'HIS零售价', 115], ['unit', '单位', 80], ['pkgId', '定数包码', 160],
        ['uniqueCode', '唯一码', 160], ['perQty', '每包数', 95], ['deptName', 'SPD科室名称', 160],
        ['deptHisCode', 'HIS科室编码', 135], ['batchCode', '产品批号', 140], ['batchId', '产品批次', 160],
        ['expdtEndDate', '效期', 125], ['hisBatchId', 'HIS批次号', 150], ['certificateCode', '注册证号', 210],
        ['manufacturer', '生产厂商', 210], ['billId', '来源单号', 185], ['prowId', '来源行号', 110]
    ], [['按效期减除', row => {
        if (busy) return;
        if (dept.value !== applied.dept) return showError(new Error('科室已改变，请先查询后再平账'));
        if (dirty && !confirm('按效期减除将按原站库存计算，成功后清除未提交的修改。是否继续？')) return;
        openLevelDeduction(content, row, post, count => {
            const page = grid.pagination.page;
            dirty = false;
            grid.setRows([]);
            load(applied, '已生成平库单，共 ' + count + ' 条。', page);
        });
    }]], {
        pageSize: 20, sortable: false, pinnedColumns: 1, selectPageOnly: true,
        selectionButton: save, showExport: false
    });
    content.append(form, grid.root);

    function setBusy(value, text) {
        busy = fields.disabled = query.disabled = reset.disabled = grid.root.inert = value;
        hint.textContent = text;
    }

    function showError(e) {
        if (e.status === 401) return showLogin(e.message);
        error.textContent = e.message;
        error.hidden = false;
    }

    async function initDepartments(data) {
        if (!home) {
            home = data.orgId;
            dept.setOptions([{id: home, name: data.orgName || data.rows[0]?.deptName || home}], home);
        }
        if (departmentsLoaded || !data.cross) return;
        const {rows} = await api('/api/departments');
        if (!content.isConnected) return;
        const choices = rows.map(row => ({id: row.id, name: row.name, code: row.erp}));
        if (!choices.some(row => row.id === home)) choices.unshift({id: home, name: data.orgName || home});
        dept.setOptions(choices);
        dept.input.disabled = false;
        departmentsLoaded = true;
    }

    function filters() {
        return {dept: dept.value, keyword: keyword.value.trim(), zero: zero.value, charging: charging.value};
    }

    function discard() {
        return (!dirty && !grid.selected.size) || confirm('重新查询将清除已勾选的记录和未提交的调整。是否继续？');
    }

    const post = (action, body) => api('/api/level-adjust/' + action, {method: 'POST', body: JSON.stringify(body)});

    async function load(params, message = '', page = 1) {
        if (busy) return;
        error.hidden = true;
        setBusy(true, message + '正在查询库存…');
        try {
            const data = await post('query', params);
            await grid.ready;
            if (!content.isConnected) return;
            limited = data.limited;
            applied = {...params, dept: params.dept || data.orgId};
            dirty = false;
            grid.setRows(data.rows.map(row => ({
                ...row, product: String(row.goodsId ?? '').split('-').pop(),
                expdtEndDate: row.expdtEndDate?.slice(0, 10)
            })), null, page);
            grid.wrap.scrollTop = 0;
            await initDepartments(data);
        } catch (e) {
            if (content.isConnected) showError(e);
        } finally {
            setBusy(false, message || (limited ? '实际库存数不能超过库存数' : '按单号填写实际库存，勾选后生成平库单'));
        }
    }

    function search() {
        if (discard()) return load(filters());
    }

    form.onsubmit = event => {
        event.preventDefault();
        search();
    };
    reset.onclick = () => {
        if (!discard()) return;
        dept.setValue(home);
        keyword.value = zero.value = '';
        charging.value = '1';
        load(filters());
    };
    save.onclick = async () => {
        if (busy || !grid.selected.size) return;
        if (dept.value !== applied.dept) return showError(new Error('科室已改变，请先查询后再平账'));
        error.hidden = true;
        try {
            const changes = levelAdjustChanges(grid.selected, limited);
            const name = grid.selected.values().next().value.deptName || applied.dept;
            const zeros = changes.filter(item => Number(item.actual) === 0).length;
            if (!confirm('确认给' + name + '生成平库单？\n共 ' + changes.length + ' 条记录，其中实际库存为零的有 ' + zeros + ' 条。')) return;
            setBusy(true, '正在生成平库单…');
            const result = await post('save', {...applied, changes});
            const page = grid.pagination.page;
            dirty = false;
            grid.setRows([]);
            setBusy(false, '');
            await load(applied, '已生成平库单，共 ' + result.count + ' 条。', page);
        } catch (e) {
            setBusy(false, '');
            showError(e);
        }
    };
    search();
}

function openLevelDeduction(content, row, post, onSaved) {
    const dialog = el('dialog', 'material-dialog material-history-dialog');
    const header = el('div', 'material-dialog-header');
    header.append(el('h2', '', '按效期减除'), el('span', '', row.deptName + ' · ' + row.product));
    const body = el('div', 'history-content');
    const product = el('strong', '', [row.goodsName, row.goodsGg, row.unit].filter(Boolean).join(' · '));
    const hint = el('p', 'muted', '按本科室该物资的全部库存计算，不受当前页或筛选条件限制。先扣最早到期的包（含已过期），无效期信息的包最后扣。');
    const form = el('form', 'level-deduction-form'), label = el('label', '', '减除数量');
    const amount = el('input');
    label.htmlFor = amount.id = 'level-deduction-amount';
    amount.type = 'number';
    amount.required = true;
    amount.max = '-0.01';
    amount.step = '0.01';
    amount.placeholder = '例如 -20';
    const preview = el('button', 'secondary', '预览减除明细');
    preview.type = 'submit';
    form.append(label, amount, preview);
    const summary = el('p'), details = el('div', 'history-table-scroll'), error = el('p', 'error');
    summary.setAttribute('role', 'status');
    error.setAttribute('role', 'alert');
    body.append(product, hint, form, summary, details, error);
    const footer = el('div', 'material-dialog-footer');
    const cancel = el('button', 'secondary', '取消'), apply = el('button', '', '确认生成平库单');
    footer.append(cancel, apply);
    dialog.append(header, body, footer);
    content.append(dialog);
    dialog.onclose = () => dialog.remove();
    cancel.onclick = () => dialog.close();
    let plan = null, saving = false;
    dialog.oncancel = event => {
        if (saving) event.preventDefault();
    };

    function resetPlan() {
        plan = null;
        apply.disabled = true;
        summary.textContent = error.textContent = '';
        details.replaceChildren();
    }

    amount.oninput = resetPlan;
    resetPlan();

    async function request(submit) {
        if (preview.disabled || (submit && !plan)) return;
        const params = {dept: row.deptCode, goodsId: row.goodsId, amount: amount.value};
        if (submit) params.confirmed = plan;
        else resetPlan();
        saving = cancel.disabled = submit;
        preview.disabled = apply.disabled = amount.disabled = true;
        summary.textContent = submit ? '正在复核库存并生成平库单…' : '正在读取该物资全部库存…';
        try {
            const result = await post(submit ? 'deduct' : 'preview', params);
            if (!dialog.open || !dialog.isConnected) return;
            if (submit) {
                dialog.close();
                onSaved(result.count);
                return;
            }
            plan = result;
            summary.textContent = '库存合计 ' + plan.total + '，减除后 ' + plan.remaining + '，涉及 ' + plan.items.length + ' 条记录';
            const table = el('table', 'history-table'), head = el('thead'), tbody = el('tbody');

            function line(section, tag, values) {
                const tr = el('tr');
                for (const value of values) tr.append(el(tag, '', value));
                section.append(tr);
            }

            line(head, 'th', ['效期', '三级库单号', '包码 / 唯一码 / 批号', '原库存', '减除数', '实际库存']);
            for (const item of plan.items) {
                line(tbody, 'td', [item.expiry || '未填写', item.id, item.package || '—', item.qty, item.deduct, item.actual]);
            }
            table.append(head, tbody);
            details.append(table);
            apply.disabled = false;
        } catch (e) {
            resetPlan();
            if (e.status === 401) {
                dialog.close();
                showLogin(e.message);
                return;
            }
            error.textContent = e.message;
        } finally {
            saving = cancel.disabled = amount.disabled = preview.disabled = false;
        }
    }

    form.onsubmit = event => {
        event.preventDefault();
        request(false);
    };
    apply.onclick = () => request(true);
    dialog.showModal();
    amount.focus();
}
