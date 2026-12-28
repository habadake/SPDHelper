'use strict';

function renderDepartments(content) {
    const url = '/api/departments';
    const kinds = {0: '临床', 1: '设备', 2: '供应室', 3: '检验', 4: '医技', 5: '行政'};
    const add = el('button', '', '新增');
    const refresh = el('button', 'secondary', '刷新');
    const grid = new LayoutTable('dept', [
        ['id', 'SPD科室ID', 155, true], ['name', '科室名称', 220, true],
        ['address', '地址', 170], ['kindName', '科室类型', 95],
        ['erp', 'ERP编码', 120], ['remark', '备注', 180]
    ], [['编辑', row => edit(row)]], {
        showSelectAll: false, paginationMode: 'all', primaryButton: add
    });
    grid.controls.prepend(add, refresh);
    grid.error.setAttribute('role', 'status');
    content.append(grid.root);
    add.onclick = () => edit();
    refresh.onclick = () => reload();

    async function reload(saved = false, warning = '') {
        grid.root.inert = true;
        grid.error.textContent = '';
        try {
            const [data] = await Promise.all([api(url), grid.ready]);
            const top = grid.wrap.scrollTop;
            grid.setRows(data.rows.map(row => ({...row, kindName: kinds[row.kind] || row.kind})));
            grid.wrap.scrollTop = top;
            grid.error.textContent = warning;
        } catch (e) {
            if (e.status === 401) return showLogin(e.message);
            grid.setRows([]);
            grid.error.textContent = warning + (saved ? '已保存，刷新列表失败。' : '') + e.message;
        } finally {
            grid.root.inert = false;
        }
    }

    function edit(row) {
        const dialog = el('dialog', 'material-dialog department-dialog');
        const form = el('form');
        const header = el('div', 'material-dialog-header');
        const title = el('h2', '', row ? '编辑科室' : '新增科室');
        title.id = 'department-title';
        dialog.setAttribute('aria-labelledby', title.id);
        header.append(title);
        const fields = el('div', 'department-fields');

        function field(key, label, maxLength) {
            const group = el('div', 'filter-field');
            const caption = el('label', '', label);
            const input = el(maxLength ? 'input' : 'select');
            caption.htmlFor = input.id = 'department-' + key;
            if (maxLength) {
                input.maxLength = maxLength;
                input.value = row?.[key] ?? '';
            }
            group.append(caption, input);
            fields.append(group);
            return input;
        }

        if (row) field('id', 'SPD科室ID', 36).readOnly = true;
        const name = field('name', '科室名称', 36);
        name.required = true;
        name.autofocus = true;
        const address = field('address', '地址', 36);
        const kind = field('kind', '科室类型');
        const options = ['0', '4'];
        if (row?.kind && !options.includes(row.kind)) options.push(row.kind);
        for (const value of options) kind.append(new Option(kinds[value] || value, value));
        kind.value = row?.kind || '0';
        kind.required = true;
        const erp = field('erp', 'ERP编码', 128);
        const remark = field('remark', '备注', 128);
        const error = el('div', 'error-message');
        error.setAttribute('role', 'alert');
        fields.append(error);
        const footer = el('div', 'material-dialog-footer');
        const cancel = el('button', 'secondary', '取消');
        cancel.type = 'button';
        cancel.onclick = () => dialog.close();
        const save = el('button', '', '保存');
        save.type = 'submit';
        footer.append(cancel, save);
        form.append(header, fields, footer);
        dialog.append(form);
        content.append(dialog);
        dialog.onclose = () => dialog.remove();
        dialog.oncancel = e => {
            if (form.inert) e.preventDefault();
        };
        form.onsubmit = async e => {
            e.preventDefault();
            if (form.inert) return;
            const input = {
                id: row?.id, version: row?.version, name: name.value.trim(),
                address: address.value, kind: kind.value, erp: erp.value.trim(), remark: remark.value
            };
            if (!input.name) {
                error.textContent = '请填写科室名称';
                name.focus();
                return;
            }
            form.inert = true;
            error.textContent = '';
            save.textContent = '保存中…';
            try {
                const result = await api(url, {method: 'POST', body: JSON.stringify(input)});
                dialog.close();
                await reload(true, result.warning);
            } catch (e) {
                if (e.status === 401) {
                    dialog.close();
                    showLogin(e.message);
                    return;
                }
                error.textContent = e.message;
            } finally {
                form.inert = false;
                save.textContent = '保存';
            }
        };
        dialog.showModal();
    }

    reload();
}

function renderDepartmentStaff(content) {
    const url = '/api/department-staff';
    const add = el('button', '', '新增');
    add.disabled = true;
    add.title = '暂未开放';
    const label = el('label', '', '科室');
    const department = el('select');
    label.htmlFor = department.id = 'staff-department';
    const refresh = el('button', 'secondary', '刷新');
    const grid = new LayoutTable('dept-staff', [
        ['userCode', '账号', 160, true], ['ename', '姓名', 130, true],
        ['orgName', '所属科室', 240], ['job', '职务', 150]
    ], [
        ['编辑', null, undefined, 'secondary', () => true],
        ['重置密码', resetPassword]
    ], {showSelectAll: false, paginationMode: 'local', primaryButton: add});
    grid.controls.prepend(add, label, department, refresh);
    grid.error.setAttribute('role', 'status');
    content.append(grid.root);
    let rows = [];
    department.onchange = filter;
    refresh.onclick = reload;

    function filter() {
        grid.setRows(department.value ? rows.filter(row => row.orgId === department.value) : rows);
        grid.wrap.scrollTop = 0;
    }

    async function reload() {
        grid.root.inert = true;
        grid.error.textContent = '';
        try {
            const [data] = await Promise.all([api(url), grid.ready]);
            rows = data.rows;
            const selected = department.value;
            const names = new Map(rows.filter(row => row.orgId).map(row => [row.orgId, row.orgName || row.orgId]));
            department.replaceChildren(new Option('全部科室', ''));
            for (const [id, name] of [...names].sort((a, b) => a[1].localeCompare(b[1], 'zh-CN'))) {
                department.append(new Option(name, id));
            }
            department.value = names.has(selected) ? selected : '';
            filter();
        } catch (e) {
            if (e.status === 401) return showLogin(e.message);
            rows = [];
            filter();
            grid.error.textContent = e.message;
        } finally {
            grid.root.inert = false;
        }
    }

    async function resetPassword({userId, userCode, ename, orgId}) {
        if (grid.root.inert || !window.confirm('确定重置' + ename + '（' + userCode + '）的密码？')) return;
        grid.root.inert = true;
        grid.error.textContent = '';
        try {
            const result = await api(url + '/reset-password', {
                method: 'POST', body: JSON.stringify({userId, userCode, orgId})
            });
            if (content.isConnected) alert('操作成功，新密码为：' + result.password + (result.warning ? '\n' + result.warning : ''));
        } catch (e) {
            if (e.status === 401) return showLogin(e.message);
            grid.error.textContent = e.message;
        } finally {
            grid.root.inert = false;
        }
    }

    reload();
}
