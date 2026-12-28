const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const {changeBillDetailRow} = vm.runInNewContext(
    fs.readFileSync(require.resolve('../web/change-bills.js'), 'utf8') + '\n({changeBillDetailRow})'
);

test('bill details and transit rows show only the material number without changing source IDs', () => {
    for (const [id, expected] of [
        ['h00a2|hosGood-00123', '00123'],
        ['12345678901234567890', '12345678901234567890'],
        [123, '123'], [null, ''], ['unknown', 'unknown']
    ]) {
        const source = Object.freeze({hosGoodsId: id, billId: 'ORDER-456'});
        const row = changeBillDetailRow(source);
        assert.equal(row.hosGoodsId, expected);
        assert.equal(row.billId, source.billId);
        assert.equal(source.hosGoodsId, id);
    }
});
