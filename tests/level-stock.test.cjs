const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const filter = vm.runInNewContext(
    fs.readFileSync(require.resolve('../web/level-stock.js'), 'utf8') + '\nfilterLevelStock'
);

test('三级库按科室 ID 单选，物资和 HIS 模糊查询与收费条件组合生效', () => {
    const item = {dept_id: 'A', goods_id: '01234', name: '无菌纱布', spec: '5CM', his: 'L012', charging: '是'};
    const rows = [item, {...item, dept_id: 'B'}, {...item, charging: '否', goods_id: '5678', his: 'L013'}];
    for (const word of ['123', '纱布', '5cm']) {
        assert.deepEqual(filter(rows, 'A', word, ' l0 ', '是'), [item]);
    }
    assert.deepEqual(filter(rows, '', '', '012', ''), rows.slice(0, 2));
    assert.deepEqual(filter(rows, '', '', '', '否'), [rows[2]]);
    assert.deepEqual(filter(rows, '', '', '', ''), rows);
});
