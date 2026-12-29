const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const changes = vm.runInNewContext(
    fs.readFileSync(require.resolve('../web/level-adjust.js'), 'utf8') + '\nlevelAdjustChanges'
);
const row = {id: 'b', version: '0', qty: '10.00', goodsId: 'g-1', newQty: '0', remark: '复核'};

test('三级库平账保留显式零库存及备注，仅提交选中单号和核对字段', () => {
    const result = changes(new Set([row]), true);
    assert.deepEqual(JSON.parse(JSON.stringify(result)), [
        {id: 'b', version: '0', qty: '10.00', actual: '0', remark: '复核'}
    ]);
});

test('三级库平账拒绝空白、负数、超精度和超出原站限制的数量', () => {
    for (const newQty of ['', null, '-1', '0.001', '10.01']) {
        assert.throws(() => changes([{...row, newQty}], true));
    }
    assert.equal(changes([{...row, newQty: '10.01'}], false)[0].actual, '10.01');
});
