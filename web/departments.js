'use strict';

function renderDepartments(content) {
    const url = '/api/departments';
    const kinds = {0: '临床科室', 1: '设备科', 2: '供应室', 3: '检验科', 4: '医技科室', 5: '行政科室'};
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
        const options = Object.keys(kinds);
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
    const label = el('label', '', '科室');
    const departments = createDepartmentPicker({dropdown: true, onChange: filter});
    const departmentField = el('div', 'logistics-departments staff-department-filter');
    label.htmlFor = departments.toggle.id = 'staff-department';
    departmentField.append(departments.picker);
    const name = searchField('姓名', 'ename');
    const account = searchField('账号', 'userCode');
    const refresh = el('button', 'secondary', '刷新');
    const grid = new LayoutTable('dept-staff', [
        ['userCode', '账号', 160, true], ['ename', '姓名', 130, true],
        ['orgName', '所属科室', 240], ['managedDepartments', '管理科室', 320], ['job', '职务', 150]
    ], [
        ['编辑', row => editDepartmentStaff(content, url, row, '', reload), undefined, 'secondary'],
        ['重置密码', resetPassword]
    ], {showSelectAll: false, paginationMode: 'local', primaryButton: add});
    grid.root.classList.add('department-staff-table');
    grid.controls.prepend(add, label, departmentField, name.label, account.label, refresh);
    grid.error.setAttribute('role', 'status');
    content.append(grid.root);
    let rows = [];
    add.onclick = () => {
        const [orgId] = departments.chosen;
        editDepartmentStaff(content, url, null, departments.chosen.size === 1 ? orgId : '', reload);
    };
    refresh.onclick = () => reload();

    function searchField(caption, field) {
        const label = el('label', 'staff-text-filter');
        const input = el('input');
        input.type = 'search';
        input.name = field;
        input.autocomplete = 'off';
        input.addEventListener('input', filter);
        label.append(el('span', '', caption), input);
        return {label, input};
    }

    function filter() {
        const {chosen} = departments;
        const nameQuery = name.input.value.trim().toLowerCase();
        const accountQuery = account.input.value.trim().toLowerCase();
        grid.setRows(rows.filter(row =>
            (!chosen.size || chosen.has(row.orgId)) &&
            (!nameQuery || (row.ename ?? '').toLowerCase().includes(nameQuery)) &&
            (!accountQuery || (row.userCode ?? '').toLowerCase().includes(accountQuery))
        ));
        grid.wrap.scrollTop = 0;
    }

    async function reload(warning = '') {
        grid.root.inert = true;
        grid.error.textContent = '';
        try {
            const [data] = await Promise.all([api(url), grid.ready]);
            rows = data.rows;
            add.disabled = !data.canAdd;
            add.title = add.disabled ? '仅器械科可新增人员' : '';
            const names = new Map(rows.filter(row => row.orgId).map(row => [row.orgId, row.orgName || row.orgId]));
            for (const id of departments.chosen) {
                if (!names.has(id)) departments.chosen.delete(id);
            }
            const options = [...names].map(([id, name]) => ({id, name}));
            options.sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'));
            departments.setOptions(options);
            filter();
            grid.error.textContent = warning + (data.warning || '');
        } catch (e) {
            if (e.status === 401) return showLogin(e.message);
            rows = [];
            add.disabled = true;
            filter();
            grid.error.textContent = warning + e.message;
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

function editDepartmentStaff(content, url, row, defaultOrg, reload) {
    const dialog = el('dialog', 'material-dialog staff-editor');
    const form = el('form');
    const header = el('div', 'material-dialog-header');
    const title = el('h2', '', row ? '编辑科室人员' : '新增科室人员');
    title.id = 'staff-editor-title';
    dialog.setAttribute('aria-labelledby', title.id);
    header.append(title);
    const fields = el('div', 'department-fields');
    const inputs = {};
    const orgId = createDepartmentPicker({single: true, id: 'staff-edit-orgId', onChange: loadAddresses});
    for (const [key, label, type] of [
        ['userCode', '账号'], ['ename', '姓名'], ['job', '职务'],
        ['branchId', '院区', 'select'], ['orgId', '所属科室'],
        ['tel', '手机号', 'tel'], ['email', '电子邮件'], ['erpCode', '内部编码'],
        ['scmCode', 'SCM 编码'], ['qq', 'QQ'], ['ordinal', '显示排序', 'number'],
        ['status', '状态', 'select'], ['userAddress', '收货地址', 'select'], ['others', '备注', 'textarea']
    ]) {
        const group = el('div', 'filter-field');
        const caption = el('label', '', label);
        if (key === 'orgId') {
            caption.htmlFor = orgId.input.id;
            orgId.input.setAttribute('aria-required', 'true');
            inputs[key] = orgId;
            group.append(caption, orgId.picker);
            fields.append(group);
            continue;
        }
        const input = el(type === 'select' || type === 'textarea' ? type : 'input');
        if (key === 'branchId' || key === 'userAddress') input.className = 'full-width-select';
        if (input.tagName.toLowerCase() === 'input') input.type = type || 'text';
        caption.htmlFor = input.id = 'staff-edit-' + key;
        input.name = key;
        inputs[key] = input;
        group.append(caption, input);
        fields.append(group);
    }
    const {userCode, ename, branchId, status, ordinal, userAddress} = inputs;
    userCode.readOnly = !!row;
    userCode.required = branchId.required = true;
    userCode.autocomplete = 'off';
    ename.autofocus = !!row;
    userCode.autofocus = !row;
    ordinal.step = '1';
    status.append(new Option('启用', '1'), new Option('停用', '0'));
    const error = el('div', 'error-message');
    error.setAttribute('role', 'alert');
    const addressStatus = el('div', 'muted staff-editor-status');
    addressStatus.setAttribute('role', 'status');
    fields.append(addressStatus, error);
    const footer = el('div', 'material-dialog-footer');
    const cancel = el('button', 'secondary', '取消');
    cancel.type = 'button';
    cancel.onclick = () => dialog.close();
    const save = el('button', '', '保存');
    save.type = 'submit';
    save.disabled = true;
    footer.append(cancel, save);
    form.append(header, fields, footer);
    dialog.append(form);
    content.append(dialog);
    dialog.onclose = () => dialog.remove();
    dialog.oncancel = event => {
        if (form.inert) event.preventDefault();
    };
    let branches = [];
    let current = null;
    let loadedAddress = '';
    let addressRequest = 0;
    const target = row ? {userId: row.userId, userCode: row.userCode, orgId: row.orgId} : {};

    function setOptions(select, options, value, placeholder) {
        select.replaceChildren(new Option(placeholder, ''), ...options.map(option => new Option(option.name || option.id, option.id)));
        select.value = value;
    }

    function selectDepartment(value = '') {
        const departments = branches.find(branch => branch.id === branchId.value)?.departments || [];
        const options = [...departments];
        if (row && value === row.orgId && branchId.value === current.branchId && !options.some(item => item.id === value)) {
            options.push({id: value, name: row.orgName});
        }
        orgId.setOptions(options, value);
        return loadAddresses();
    }

    async function loadAddresses() {
        const request = ++addressRequest;
        const sameOrg = row && orgId.value === row.orgId;
        const org = orgId.value;
        loadedAddress = '';
        setOptions(userAddress, [], '', '请选择收货地址');
        userAddress.disabled = true;
        addressStatus.textContent = '';
        if (!org) {
            save.disabled = false;
            return;
        }
        const params = new URLSearchParams(sameOrg ? target : {orgId: org});
        save.disabled = true;
        addressStatus.textContent = '正在读取收货地址…';
        try {
            const data = await api(url + '/addresses?' + params);
            if (request !== addressRequest || !dialog.open) return;
            loadedAddress = data.selected || '';
            const options = (data.options || []).map(item => ({id: item.id, name: item.address}));
            if (loadedAddress && !options.some(item => item.id === loadedAddress)) {
                options.push({id: loadedAddress, name: loadedAddress});
            }
            setOptions(userAddress, options, loadedAddress, '请选择收货地址');
            userAddress.disabled = false;
            addressStatus.textContent = '';
        } catch (e) {
            if (request !== addressRequest || !dialog.open) return;
            addressStatus.textContent = e.message;
            if (e.status === 401) {
                dialog.close();
                showLogin(e.message);
            }
        } finally {
            if (request === addressRequest && dialog.open) save.disabled = false;
        }
    }

    branchId.onchange = () => selectDepartment();
    form.onsubmit = async event => {
        event.preventDefault();
        if (form.inert || save.disabled) return;
        if (!orgId.value) {
            error.textContent = '请选择科室';
            orgId.input.focus();
            return;
        }
        const payload = Object.fromEntries(Object.entries(inputs).map(([key, input]) => [key, input.value]));
        payload.userCode = row ? row.userCode : userCode.value.trim();
        payload.ordinal = ordinal.value === '' ? null : Number(ordinal.value);
        if (row) {
            payload.userId = row.userId;
            payload.sourceOrgId = row.orgId;
        }
        const addressUnchanged = row && payload.orgId === row.orgId &&
            (userAddress.disabled || payload.userAddress === loadedAddress);
        if (addressUnchanged || !row && !payload.userAddress) {
            delete payload.userAddress;
        }
        form.inert = true;
        save.textContent = '保存中…';
        error.textContent = '';
        try {
            const result = await api(url, {method: 'POST', body: JSON.stringify(payload)});
            dialog.close();
            await reload(result.warning);
        } catch (e) {
            if (e.status === 401) {
                dialog.close();
                showLogin(e.message);
            } else error.textContent = e.message;
        } finally {
            form.inert = false;
            save.textContent = '保存';
        }
    };

    dialog.showModal();
    fields.inert = true;
    error.textContent = '正在读取人员资料…';
    loadForm();

    async function loadForm() {
        try {
            const data = await api(url + '/form?' + new URLSearchParams(target));
            if (!dialog.open) return;
            current = data.form;
            branches = data.branches;
            for (const [key, input] of Object.entries(inputs)) {
                if (![branchId, orgId, userAddress].includes(input)) input.value = current[key] ?? '';
            }
            if (!row) {
                userCode.minLength = data.minCodeLength;
                userCode.maxLength = 20;
                userCode.pattern = '[A-Za-z0-9_]{' + data.minCodeLength + ',20}';
                userCode.title = '请输入 ' + data.minCodeLength + '–20 个字母、数字或下划线';
            }
            const defaultBranch = branches.find(branch => branch.departments.some(department => department.id === defaultOrg));
            const branch = current.branchId || defaultBranch?.id || (branches.length === 1 ? branches[0].id : '');
            const options = [...branches];
            if (current.branchId && !options.some(item => item.id === current.branchId)) options.push({id: current.branchId});
            setOptions(branchId, options, branch, '请选择院区');
            branchId.disabled = orgId.input.disabled = !data.canTransfer;
            error.textContent = '';
            fields.inert = false;
            await selectDepartment(current.orgId || defaultOrg);
        } catch (e) {
            if (!dialog.open) return;
            if (e.status === 401) {
                dialog.close();
                showLogin(e.message);
            } else error.textContent = e.message;
        }
    }
}
