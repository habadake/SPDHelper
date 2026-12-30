'use strict';

function filterLevelStock(rows, dept, keyword, his, charging) {
    const word = keyword.trim().toLowerCase();
    const code = his.trim().toLowerCase();
    return rows.filter(row =>
        (!dept || row.dept_id === dept) &&
        (!charging || row.charging === charging) &&
        (!code || row.his.toLowerCase().includes(code)) &&
        (!word || [row.goods_id, row.name, row.spec].some(value => value.toLowerCase().includes(word)))
    );
}

function renderLevelStock(content) {
    const form = el('form', 'panel logistics-panel');
    const heading = el('div', 'panel-heading'), hint = el('span', 'muted');
    const refresh = el('button', '', '刷新'), reset = el('button', 'secondary', '重置');
    refresh.type = reset.type = 'button';
    hint.setAttribute('role', 'status');
    heading.append(el('h2', '', '筛选条件'), hint, refresh, reset);
    const fields = el('fieldset', 'logistics-filters'), error = el('p', 'error');
    error.setAttribute('role', 'alert');
    form.append(heading, fields, error);

    function field(key, title, control) {
        const group = el('div', 'filter-field'), label = el('label', '', title);
        label.htmlFor = control.id = 'level-stock-' + key;
        group.append(label, control);
        fields.append(group);
        return control;
    }

    const dept = createDepartmentPicker({single: true, id: 'level-stock-dept', allowAll: true, onChange: apply});
    const deptGroup = el('div', 'filter-field'), deptLabel = el('label', '', '科室');
    deptLabel.htmlFor = dept.input.id;
    deptGroup.append(deptLabel, dept.picker);
    fields.append(deptGroup);
    const keyword = field('keyword', '物资ID / 名称 / 规格', el('input'));
    keyword.placeholder = '输入部分 ID、名称或规格';
    const his = field('his', 'HIS编码', el('input'));
    his.placeholder = '输入全部或部分编码';
    const charging = field('charging', '是否收费', el('select'));
    charging.append(new Option('全部', ''), new Option('是', '是'), new Option('否', '否'));
    charging.value = '是';

    const grid = new LayoutTable('level-stock', [
        ['department', '科室（科室ERP编码）', 220, true],
        ['goods_id', '物资ID', 105, true], ['his', 'HIS编码', 135, true],
        ['qty', '库存数量', 115, true], ['name', '名称', 200], ['spec', '规格', 160], ['maker', '厂家', 220],
        ['supplier', '供应商', 220], ['charging', '是否收费', 95]
    ], [], {
        showSelectAll: false, pinnedColumns: 3, filename: '三级库库存查询.xlsx',
        orderMigration: {
            version: 1,
            apply(order) {
                const columns = order.filter(key => key !== 'qty');
                columns.splice(columns.indexOf('name'), 0, 'qty');
                return columns;
            }
        }
    });
    content.append(form, grid.root);

    let rows = [];

    function apply() {
        grid.setRows(filterLevelStock(rows, dept.value, keyword.value, his.value, charging.value));
        grid.wrap.scrollTop = 0;
    }

    keyword.oninput = his.oninput = charging.onchange = apply;
    form.onsubmit = event => {
        event.preventDefault();
        apply();
    };
    reset.onclick = () => {
        dept.setValue('');
        keyword.value = his.value = '';
        charging.value = '是';
        apply();
    };

    async function reload() {
        fields.disabled = refresh.disabled = reset.disabled = grid.root.inert = true;
        error.hidden = true;
        hint.textContent = '正在汇总三级库库存…';
        try {
            const data = await api('/api/level-stock');
            await grid.ready;
            if (!content.isConnected) return;
            rows = data.rows;
            const options = new Map(rows.map(row => [row.dept_id, row.department]));
            dept.setOptions(Array.from(options, ([id, name]) => ({id, name})));
            apply();
            hint.textContent = '按科室和物资 ID 汇总，隐藏零库存';
        } catch (e) {
            if (!content.isConnected) return;
            if (e.status === 401) return showLogin(e.message);
            hint.textContent = rows.length ? '仍显示上次查询结果' : '';
            error.textContent = e.message;
            error.hidden = false;
        } finally {
            fields.disabled = refresh.disabled = reset.disabled = grid.root.inert = false;
        }
    }

    refresh.onclick = reload;
    reload();
}
