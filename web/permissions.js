'use strict';

function permissionButton(text, onclick, style = 'secondary') {
    const button = el('button', style, text);
    button.type = 'button';
    button.onclick = onclick;
    return button;
}

function permissionCheckbox(text, checked, onchange) {
    const label = el('label', 'selection-toggle');
    const input = el('input', 'selection-checkbox');
    input.type = 'checkbox';
    input.checked = checked;
    input.onchange = () => onchange(input.checked);
    label.append(input, el('span', '', text));
    return {label, input};
}

function permissionDialog(content, title) {
    const dialog = el('dialog', 'material-dialog permission-dialog');
    const heading = el('div', 'material-dialog-header');
    heading.append(el('h2', '', title));
    const body = el('div', 'permission-body');
    const status = el('div', 'permission-status');
    status.setAttribute('role', 'status');
    const footer = el('div', 'material-dialog-footer');
    const close = permissionButton('关闭', () => dialog.close());
    footer.append(close);
    dialog.append(heading, body, status, footer);
    dialog.setAttribute('aria-label', title);
    dialog.onclose = () => dialog.remove();
    dialog.oncancel = event => {
        if (close.disabled) event.preventDefault();
    };
    content.append(dialog);
    dialog.showModal();
    return {
        dialog, body, status, footer, close, busy(value) {
            body.inert = close.disabled = value;
        }
    };
}

function permissionPost(path, input) {
    return api(path, {method: 'POST', body: JSON.stringify(input)});
}

function permissionFailure(status, error) {
    if (error.status === 401) showLogin(error.message);
    else status.textContent = error.message;
}

function renderUserRoles(content) {
    const path = '/api/user-roles';
    let roles = [], users = [], ready = false, loading = false;
    const panel = el('section', 'panel permission-panel');
    const toolbar = el('div', 'permission-toolbar');
    const departments = createDepartmentPicker({
        dropdown: true, floating: true, emptyLabel: '请选择科室（可多选）', onChange: clearRows
    });
    const departmentField = el('div', 'logistics-departments user-role-departments');
    departmentField.append(departments.picker);
    departments.toggle.disabled = true;
    const inactive = permissionCheckbox('显示停用用户', false, clearRows);
    const query = permissionButton('查询用户', queryUsers, '');
    const refresh = permissionButton('刷新科室和角色', load);
    const filter = el('input');
    filter.type = 'search';
    filter.placeholder = '搜索用户名称、编码或科室';
    filter.setAttribute('aria-label', filter.placeholder);
    const status = el('div', 'permission-status');
    status.setAttribute('role', 'status');
    toolbar.append(departmentField, inactive.label, query, refresh, filter);
    const batch = permissionButton('批量设置角色', () => edit([...grid.selected]), '');
    const userFields = [
        ['userCode', '用户编码', 150, true], ['ename', '用户名称', 190], ['orgName', '科室名称', 250]
    ];
    const grid = new LayoutTable(null, userFields, [['编辑角色', user => edit([user])]], {
        selectPageOnly: true, selectAcrossPages: true, selectionButton: batch, showFieldSettings: false,
        pinnedColumns: userFields.length, sortable: false,
        exportAll: exportUserRoles
    });
    panel.append(toolbar, status);
    content.append(panel, grid.root);

    function setRoleColumns() {
        grid.setFields([...userFields, ...roles.map(role => {
            const name = role.cname || role.id;
            return ['role:' + role.id, name, Math.min(240, Math.max(120, name.length * 14 + 24)), false, {
                editor(user) {
                    return el('span', user.roleIds ? '' : 'error-message', roleValue(user, role.id));
                }
            }];
        })]);
        grid.render();
    }

    function roleValue(user, roleId) {
        if (!user.roleIds) return '读取失败';
        return user.roleIds.includes(roleId) ? '是' : '否';
    }

    function exportUserRoles(fields) {
        const rows = grid.selected.size ? users.filter(user => grid.selected.has(user)) : grid.rows;
        if (roles.length && rows.some(user => !user.roleIds)) {
            throw new Error('部分用户的角色数据读取失败，请重新查询用户后再导出');
        }
        const sheet = XLSX.utils.aoa_to_sheet([
            ['序号', ...fields.map(field => field.label)],
            ...rows.map((user, index) => [index + 1, ...fields.map(({key}) => {
                if (key.startsWith('role:')) return roleValue(user, key.slice(5));
                return String(user[key] ?? '');
            })])
        ]);
        const book = XLSX.utils.book_new();
        XLSX.utils.book_append_sheet(book, sheet, '用户角色管理');
        const stamp = new Date().toLocaleString('sv-SE').replace(/[-: ]/g, '');
        XLSX.writeFile(book, `用户角色管理_${rows.length}条_${stamp}.xlsx`);
    }

    function filterRows() {
        const word = filter.value.trim().toLocaleLowerCase();
        // Search keeps existing selections, including users on other pages.
        grid.rows = users.filter(user => [user.userCode, user.ename, user.orgName].join(' ').toLocaleLowerCase().includes(word));
        grid.changePage(1);
        grid.wrap.scrollTop = 0;
    }

    filter.oninput = filterRows;

    function clearRows() {
        users = [];
        grid.setRows([]);
        status.textContent = ready ? '选择科室后查询用户' : '';
        query.disabled = loading || !ready || !departments.chosen.size;
    }

    function setLoading(value) {
        loading = value;
        departments.toggle.disabled = value || !ready;
        departments.setDisabled(value || !ready);
        refresh.disabled = inactive.input.disabled = value;
        query.setAttribute('aria-busy', String(value && ready));
        query.disabled = value || !ready || !departments.chosen.size;
    }

    async function load() {
        ready = false;
        clearRows();
        setLoading(true);
        status.textContent = '正在读取科室和角色…';
        try {
            const data = await api(path);
            roles = data.roles;
            setRoleColumns();
            const available = new Set(data.departments.map(department => department.id));
            const previous = [...departments.chosen].filter(id => available.has(id));
            departments.setOptions(data.departments.map(department => ({
                ...department,
                name: department.ename || department.id
            })));
            departments.chosen.clear();
            ready = true;
            setLoading(false);
            departments.setSelected(previous.length ? previous : available.has(data.departmentId) ? [data.departmentId] : [], true);
            if (departments.chosen.size) await queryUsers();
        } catch (error) {
            permissionFailure(status, error);
        } finally {
            setLoading(false);
        }
    }

    async function queryUsers() {
        departments.close();
        clearRows();
        setLoading(true);
        status.textContent = '正在查询所选科室的用户…';
        try {
            users = await permissionPost(path + '/users', {
                departmentIds: [...departments.chosen], includeInactive: inactive.input.checked
            });
            status.textContent = users.length ? '' : '所选科室没有匹配的用户';
        } catch (error) {
            permissionFailure(status, error);
        } finally {
            setLoading(false);
            filterRows();
        }
    }

    async function edit(usersToEdit) {
        if (!usersToEdit.length) return;
        const individual = usersToEdit.length === 1;
        const dialog = permissionDialog(content, individual ? '编辑角色 · ' + (usersToEdit[0].ename || usersToEdit[0].userCode) : '批量设置角色');
        const input = {
            targets: usersToEdit.map(user => ({id: user.id, departmentId: user.departmentId})),
            includeInactive: inactive.input.checked
        };
        const search = el('input');
        search.type = 'search';
        search.placeholder = '搜索角色名称或编码';
        search.setAttribute('aria-label', search.placeholder);
        const mixed = el('p', 'muted', '半选表示部分用户已拥有该角色。勾选后为所有目标用户分配，再取消勾选则为所有目标用户回收。');
        mixed.hidden = true;
        const list = el('div', 'permission-options');
        const changes = new Map();
        let counts = {}, busy = false, loaded = false;
        const save = permissionButton('保存角色', submit, '');
        const results = el('ul', 'permission-results');
        const choiceBar = el('div', 'permission-toolbar');
        choiceBar.append(search);
        dialog.body.append(choiceBar, mixed, list, results);
        dialog.footer.append(save);
        if (usersToEdit.length > 1) {
            const targets = el('details');
            targets.append(el('summary', '', `查看 ${usersToEdit.length} 位目标用户`));
            const names = el('ul', 'permission-results');
            for (const user of usersToEdit) names.append(el('li', '', [user.ename, user.userCode, user.orgName].filter(Boolean).join(' · ')));
            targets.append(names);
            dialog.body.prepend(targets);
        }

        function assignedState(id) {
            const count = counts[id] || 0;
            if (count === usersToEdit.length) return true;
            if (count === 0) return false;
            return null;
        }

        function drawRoles() {
            const word = search.value.trim().toLocaleLowerCase();
            list.replaceChildren();
            mixed.hidden = !loaded || !roles.some(role => assignedState(role.id) === null);
            if (!loaded) {
                sync();
                return;
            }
            for (const role of roles) {
                if (!`${role.cname} ${role.code}`.toLocaleLowerCase().includes(word)) continue;
                const label = role.cname + (String(role.flag) === '0' ? '（无效）' : '');
                const initial = assignedState(role.id);
                const option = permissionCheckbox(label, changes.has(role.id) ? changes.get(role.id) : initial === true, value => {
                    if (value === initial) changes.delete(role.id);
                    else changes.set(role.id, value);
                    sync();
                });
                option.input.indeterminate = initial === null && !changes.has(role.id);
                list.append(option.label);
            }
            if (!list.children.length) list.append(el('div', 'muted', '没有匹配的角色'));
            sync();
        }

        function sync() {
            save.disabled = busy || !loaded || changes.size === 0;
            save.textContent = busy ? '处理中…' : '保存角色';
        }

        async function readAssigned() {
            loaded = false;
            const memberships = await permissionPost(path + '/memberships', input);
            counts = {};
            for (const user of usersToEdit) {
                user.roleIds = memberships[user.id].roleIds;
                for (const id of user.roleIds) counts[id] = (counts[id] || 0) + 1;
            }
            grid.render();
            loaded = true;
            for (const [id, value] of changes) {
                if (assignedState(id) === value) changes.delete(id);
            }
        }

        async function submit() {
            if (busy || !loaded || changes.size === 0) return;
            busy = true;
            dialog.busy(true);
            save.setAttribute('aria-busy', 'true');
            sync();
            results.replaceChildren();
            dialog.status.textContent = `正在处理 ${usersToEdit.length} 位用户…`;
            try {
                for (const user of usersToEdit) user.roleIds = null;
                grid.render();
                try {
                    const response = await permissionPost(path + '/save', {
                        ...input,
                        changes: Object.fromEntries(changes)
                    });
                    const names = new Map(usersToEdit.map(user => [user.id, user.ename || user.userCode || user.id]));
                    const summary = {saved: 0, unchanged: 0, failed: 0};
                    for (const result of response) {
                        summary[result.status]++;
                        if (result.message) results.append(el('li', '', `${names.get(result.id)}：${result.message}`));
                    }
                    dialog.status.textContent = `已更新 ${summary.saved} 人，无需变更 ${summary.unchanged} 人，未完成 ${summary.failed} 人`;
                    if (!summary.failed) changes.clear();
                } catch (error) {
                    if (error.status === 401) throw error;
                    dialog.status.textContent = error.message;
                }
                try {
                    await readAssigned();
                } catch (error) {
                    if (error.status === 401) throw error;
                    dialog.status.textContent += '。刷新角色失败：' + error.message;
                }
            } catch (error) {
                permissionFailure(dialog.status, error);
            } finally {
                busy = false;
                dialog.busy(false);
                save.removeAttribute('aria-busy');
                drawRoles();
            }
        }

        search.oninput = drawRoles;
        busy = true;
        dialog.busy(true);
        dialog.status.textContent = '正在读取已分配角色…';
        sync();
        try {
            await readAssigned();
            dialog.status.textContent = '';
        } catch (error) {
            permissionFailure(dialog.status, error);
        } finally {
            busy = false;
            dialog.busy(false);
            drawRoles();
        }
    }

    load();
}

function renderRolePermissions(content) {
    const path = '/api/role-permissions';
    let roles = [], menus = [], groups = [], roleId = '', menuId = '', busy = false;
    let menuOriginal = new Set(), menuDraft = new Set();
    let elementOriginal = new Set(), elementDraft = new Set(), elements = [];
    const grid = el('div', 'permission-grid');
    const panel = el('section', 'panel permission-panel');
    const toolbar = el('div', 'permission-toolbar');
    const chooser = el('select');
    chooser.setAttribute('aria-label', '角色');
    chooser.onchange = async () => {
        if (!discardDrafts()) {
            chooser.value = roleId;
            return;
        }
        await run(() => selectRole(chooser.value));
    };
    const refresh = permissionButton('刷新', () => {
        if (discardDrafts()) run(() => load(roleId));
    });
    const create = permissionButton('新增角色', () => editRole('create'), '');
    const edit = permissionButton('编辑', () => editRole('edit'));
    const copy = permissionButton('复制权限', () => editRole('copy'));
    const remove = permissionButton('删除', () => editRole('delete'));
    toolbar.append(el('label', '', '角色'), chooser, create, edit, copy, remove, refresh);
    toolbar.firstChild.htmlFor = chooser.id = 'permission-role';
    const remark = el('div', 'muted');
    const status = el('div', 'permission-status');
    status.setAttribute('role', 'status');
    panel.append(toolbar, remark, status, grid);
    content.append(panel);

    const menuPanel = el('section', 'permission-section');
    const menuFilter = el('input');
    menuFilter.type = 'search';
    menuFilter.placeholder = '搜索菜单名称';
    menuFilter.setAttribute('aria-label', menuFilter.placeholder);
    menuFilter.oninput = () => drawMenus();
    const menuList = el('div', 'permission-options permission-tree');
    const menuSave = permissionButton('保存菜单权限', () => savePermissions('menus'), '');
    const menuReset = permissionButton('撤销更改', () => {
        menuDraft = new Set(menuOriginal);
        drawMenus();
        drawElements();
    });
    const menuToolbar = el('div', 'permission-toolbar');
    menuToolbar.append(menuFilter, menuSave, menuReset);
    menuPanel.append(el('h3', '', '菜单权限'), menuToolbar, menuList);

    const elementPanel = el('section', 'permission-section');
    const elementTitle = el('h3', '', '功能权限');
    const elementList = el('div', 'permission-options');
    const elementSave = permissionButton('保存功能权限', () => savePermissions('elements'), '');
    const elementReset = permissionButton('撤销更改', () => {
        elementDraft = new Set(elementOriginal);
        drawElements();
        drawMenus();
    });
    const elementToolbar = el('div', 'permission-toolbar');
    elementToolbar.append(elementSave, elementReset);
    elementPanel.append(elementTitle, elementToolbar, elementList);
    grid.append(menuPanel, elementPanel);

    function changes(before, after) {
        return {
            grant: [...after].filter(id => !before.has(id)),
            revoke: [...before].filter(id => !after.has(id))
        };
    }

    function dirty(before, after) {
        return before.size !== after.size || [...before].some(id => !after.has(id));
    }

    function discardDrafts() {
        return !dirty(menuOriginal, menuDraft) && !dirty(elementOriginal, elementDraft) ||
            window.confirm('有未保存的权限更改，确定放弃？');
    }

    function sync() {
        const menuDirty = dirty(menuOriginal, menuDraft), elementDirty = dirty(elementOriginal, elementDraft);
        chooser.disabled = roles.length === 0;
        edit.disabled = copy.disabled = remove.disabled = !roleId;
        menuSave.disabled = menuReset.disabled = busy || !menuDirty;
        elementSave.disabled = elementReset.disabled = busy || !elementDirty;
        for (const input of menuList.querySelectorAll('input')) input.disabled = elementDirty;
        for (const input of elementList.querySelectorAll('input')) input.disabled = menuDirty;
    }

    function drawMenus() {
        const expanded = new Set([...menuList.querySelectorAll('details[open]')].map(node => node.dataset.code));
        menuList.replaceChildren();
        if (!roleId) {
            menuList.append(el('div', 'muted', '请选择角色'));
            sync();
            return;
        }
        const byCode = new Map(groups.map(group => [group.code, group]));
        const sections = new Map();
        const updateChecks = [];
        const word = menuFilter.value.trim().toLocaleLowerCase();

        function section(group, parent) {
            if (sections.has(group.code)) return sections.get(group.code);
            const details = el('details');
            details.dataset.code = group.code;
            details.open = Boolean(word) || sections.size === 0 || expanded.has(group.code);
            const label = el('summary');
            const members = [];
            const check = permissionCheckbox(group.cname, false, value => {
                for (const id of members) {
                    if (value) menuDraft.add(id);
                    else menuDraft.delete(id);
                }
                updateChecks.forEach(update => update());
                sync();
            });
            check.input.onclick = event => event.stopPropagation();
            label.append(check.label);
            updateChecks.push(() => {
                const count = members.filter(id => menuDraft.has(id)).length;
                check.input.checked = count === members.length;
                check.input.indeterminate = count > 0 && count < members.length;
            });
            details.append(label);
            parent.append(details);
            const item = {details, members};
            sections.set(group.code, item);
            return item;
        }

        for (const menu of menus) {
            const group = byCode.get(menu.pcode);
            const module = byCode.get(group.pcode);
            if (!`${module.cname} ${group.cname} ${menu.cname}`.toLocaleLowerCase().includes(word)) continue;
            const top = section(module, menuList);
            const branch = section(group, top.details);
            if (menu.id === menuId) top.details.open = branch.details.open = true;
            top.members.push(menu.id);
            branch.members.push(menu.id);
            const row = el('div', 'permission-menu-row');
            const check = permissionCheckbox('', menuDraft.has(menu.id), value => {
                if (value) menuDraft.add(menu.id);
                else menuDraft.delete(menu.id);
                updateChecks.forEach(update => update());
                sync();
            });
            check.input.setAttribute('aria-label', '分配菜单 ' + menu.cname);
            updateChecks.push(() => {
                check.input.checked = menuDraft.has(menu.id);
            });
            const open = permissionButton(menu.cname, () => run(() => selectMenu(menu.id)), 'permission-menu-link');
            open.setAttribute('aria-current', String(menu.id === menuId));
            row.append(check.label, open);
            branch.details.append(row);
        }
        updateChecks.forEach(update => update());
        if (!sections.size) menuList.append(el('div', 'muted', '没有匹配的菜单权限'));
        sync();
    }

    function drawElements() {
        const menu = menus.find(item => item.id === menuId);
        elementTitle.textContent = menu ? '功能权限 · ' + menu.cname : '功能权限';
        elementList.replaceChildren();
        for (const item of elements) {
            if (!item.id) continue;
            const option = permissionCheckbox([item.ename, item.code].filter(Boolean).join(' · '), elementDraft.has(item.id), value => {
                if (value) elementDraft.add(item.id);
                else elementDraft.delete(item.id);
                sync();
            });
            if (item.remark) option.label.title = item.remark;
            elementList.append(option.label);
        }
        if (!elementList.children.length) {
            elementList.append(el('div', 'muted', menu ? '没有可配置的功能权限' : '点击菜单名称查看功能权限'));
        }
        sync();
    }

    async function run(task, message = '正在读取原站权限…') {
        busy = panel.inert = true;
        status.textContent = message;
        try {
            status.textContent = (await task()) || '';
        } catch (error) {
            permissionFailure(status, error);
        } finally {
            busy = panel.inert = false;
            sync();
        }
    }

    async function load(preferred = '') {
        const data = await api(path);
        ({roles, menus, groups} = data);
        chooser.replaceChildren();
        for (const role of roles) {
            chooser.append(new Option(role.cname + (String(role.flag) === '0' ? '（无效）' : ''), role.id));
        }
        await selectRole(roles.some(role => role.id === preferred) ? preferred : roles[0]?.id || '');
    }

    async function selectRole(id) {
        if (id) {
            try {
                menuOriginal = new Set(await api(path + '?' + new URLSearchParams({roleId: id})));
            } catch (error) {
                chooser.value = roleId;
                throw error;
            }
        } else menuOriginal = new Set();
        chooser.value = roleId = id;
        const role = roles.find(item => item.id === id);
        remark.textContent = role ? [role.code, role.remark].filter(Boolean).join(' · ') : '';
        menuDraft = new Set(menuOriginal);
        menuId = '';
        elements = [];
        elementOriginal = new Set();
        elementDraft = new Set();
        drawMenus();
        drawElements();
    }

    async function selectMenu(id) {
        if (menuId === id) return;
        if (dirty(elementOriginal, elementDraft) &&
            !window.confirm('有未保存的功能权限更改，确定放弃？')) return;
        const data = await api(path + '/elements?' + new URLSearchParams({roleId, menuId: id}));
        menuId = id;
        elements = data.elements || [];
        elementOriginal = new Set(data.selected || []);
        elementDraft = new Set(elementOriginal);
        drawMenus();
        drawElements();
    }

    async function savePermissions(kind) {
        const currentMenu = menuId;
        const delta = kind === 'menus' ? changes(menuOriginal, menuDraft) : changes(elementOriginal, elementDraft);
        await run(async () => {
            let failure;
            try {
                await permissionPost(path + '/' + kind, {roleId, menuId, ...delta});
            } catch (error) {
                if (error.status === 401) throw error;
                failure = error;
            }
            try {
                await selectRole(roleId);
                if (currentMenu) await selectMenu(currentMenu);
            } catch (error) {
                if (error.status === 401) throw error;
                return (failure ? failure.message + '。' : '已保存。') + '刷新权限失败：' + error.message;
            }
            return failure ? failure.message : '权限已保存';
        }, '正在保存原站权限…');
    }

    function editRole(action) {
        const role = roles.find(item => item.id === roleId);
        const labels = {create: '新增角色', edit: '编辑角色', copy: '复制角色权限', delete: '删除角色'};
        const dialog = permissionDialog(content, labels[action]);
        const fields = {};
        const form = el('form', 'permission-role-form');
        dialog.body.append(form);

        function field(key, label, input) {
            input.id = 'permission-role-' + key;
            const caption = el('label', '', label);
            caption.htmlFor = input.id;
            form.append(caption, input);
            fields[key] = input;
        }

        if (action === 'delete') {
            form.append(el('p', '', `确定删除「${role.cname}」及其权限配置？`));
        } else {
            const name = el('input');
            name.value = action === 'edit' ? role.cname : '';
            name.required = true;
            field('name', '角色名称', name);
            const note = el('input');
            note.value = action === 'edit' ? role.remark || '' : '';
            field('remark', '说明', note);
            if (action !== 'copy') {
                const code = el('input');
                code.value = action === 'edit' ? role.code || '' : '';
                field('code', '编码', code);
                const flag = el('select');
                flag.append(new Option('有效', '1'), new Option('无效', '0'));
                flag.value = action === 'edit' && String(role.flag) === '0' ? '0' : '1';
                field('flag', '状态', flag);
            } else form.prepend(el('p', '', '来源角色：' + role.cname));
        }

        const save = permissionButton(action === 'delete' ? '确认删除' : '保存', async () => {
            if (!form.reportValidity() || !discardDrafts()) return;
            const input = Object.fromEntries(Object.entries(fields).map(([key, control]) => [key, control.value]));
            if (action !== 'create') Object.assign(input, {roleId: role.id, version: role.version});
            dialog.busy(true);
            save.disabled = true;
            save.setAttribute('aria-busy', 'true');
            dialog.status.textContent = '正在提交…';
            try {
                const result = await permissionPost(path + '/' + action, input);
                dialog.dialog.close();
                await run(async () => {
                    try {
                        await load(result.id || (action === 'edit' ? role.id : ''));
                    } catch (error) {
                        if (error.status === 401) throw error;
                        return '角色操作已保存，刷新失败：' + error.message;
                    }
                    return '角色操作已保存';
                });
            } catch (error) {
                permissionFailure(dialog.status, error);
            } finally {
                dialog.busy(false);
                save.disabled = false;
                save.removeAttribute('aria-busy');
            }
        }, '');
        form.onsubmit = event => {
            event.preventDefault();
            save.click();
        };
        dialog.footer.append(save);
    }

    drawMenus();
    drawElements();
    run(() => load());
}
