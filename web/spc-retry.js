'use strict';

function readSPCExcelIDs(book) {
    const ids = [];
    const isIDHeading = value => String(value ?? '').replace(/\s/g, '') === '物资ID';
    for (const name of book.SheetNames) {
        const sheet = book.Sheets[name];
        if (!sheet?.['!ref']) continue;
        const lines = XLSX.utils.sheet_to_json(sheet, {header: 1, raw: true});
        const header = lines.findIndex(line => line.some(isIDHeading));
        if (header < 0) continue;
        const column = lines[header].findIndex(isIDHeading);
        const firstRow = XLSX.utils.decode_range(sheet['!ref']).s.r + 1;
        for (let i = header + 1; i < lines.length; i++) {
            const value = lines[i][column];
            if (typeof value === 'number' && !Number.isSafeInteger(value)) {
                throw new Error('「' + name + '」第 ' + (firstRow + i) + ' 行的物资 ID 无法精确读取，请改用文本格式');
            }
            const id = String(value ?? '').trim();
            if (id) ids.push(id);
        }
    }
    if (!ids.length) throw new Error('Excel 中没有找到含数据的「物资ID」列');
    return ids;
}

function renderSPCRetry(content) {
    const upload = el('button', 'secondary', '导入');
    const execute = el('button', '', '执行');
    const file = el('input');
    const status = el('span', 'selection-summary', '请选择含「物资ID」列的 Excel 文件');
    status.setAttribute('role', 'status');
    upload.type = execute.type = 'button';
    file.type = 'file';
    file.accept = '.xlsx,.xls';
    file.hidden = true;

    const grid = new LayoutTable(null, [
        ['id', '物资ID', 190], ['hisCode', 'HIS编码', 130], ['name', '名称', 220],
        ['spec', '规格', 165], ['maker', '厂家', 205], ['supplier', '供应商', 205],
        ['price', '价格', 100], ['unit', '单位', 85],
        ['spc101', 'SPC101状态', 235], ['spc102', 'SPC02状态', 235]
    ], [], {showSelectAll: false, showExport: false, showFieldSettings: false, primaryButton: execute});
    grid.controls.prepend(upload, file, status);
    content.append(grid.root);

    let rows = [];
    let busy = false;
    const eligible = row => row.spc101 === '待执行' || row.spc102 === '待执行';

    function draw(message, page = grid.pagination.page) {
        status.textContent = message;
        upload.disabled = busy;
        execute.disabled = busy || !rows.some(eligible);
        grid.setRows(rows, null, page);
    }

    upload.onclick = () => file.click();
    file.onchange = async () => {
        const source = file.files[0];
        file.value = '';
        if (!source || busy) return;
        busy = true;
        upload.setAttribute('aria-busy', 'true');
        draw('正在读取 Excel 并查询 SPD 物资…');
        let message;
        try {
            const book = XLSX.read(await source.arrayBuffer(), {type: 'array'});
            const ids = readSPCExcelIDs(book);
            rows = await api('/api/spc-retry/preview', {method: 'POST', body: JSON.stringify({ids})});
            message = '导入 ' + rows.length + ' 条，可执行 ' + rows.filter(eligible).length + ' 条';
        } catch (error) {
            message = error.message;
        } finally {
            busy = false;
            upload.removeAttribute('aria-busy');
            draw(message, 1);
        }
    };

    execute.onclick = async () => {
        const pending = new Map(rows.filter(eligible).map(row => [row.id, row]));
        const total = pending.size;
        if (busy || !total || !confirm('确认对 ' + total + ' 条物资执行 SPC101 / SPC102 重推？操作将写入 HIS。')) return;
        busy = true;
        execute.setAttribute('aria-busy', 'true');
        content.setAttribute('aria-busy', 'true');
        renderTabs();
        draw('正在连接 HIS Oracle…');
        const done = '已处理 ';
        let message = '';
        let started = false;
        try {
            const response = await fetch('/api/spc-retry/run', {
                method: 'POST',
                headers: {'Content-Type': 'application/json'},
                body: JSON.stringify({ids: [...pending.keys()]})
            });
            if (!response.ok) {
                const error = await response.json();
                throw new Error(error.message || 'SPC 重推请求失败');
            }
            started = true;
            const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
            let partial = '';
            try {
                while (true) {
                    const chunk = await reader.read();
                    if (chunk.done) break;
                    const lines = (partial + chunk.value).split('\n');
                    partial = lines.pop();
                    for (const line of lines) {
                        const result = JSON.parse(line);
                        const target = pending.get(result.id);
                        if (target) {
                            Object.assign(target, result);
                            pending.delete(result.id);
                        }
                    }
                    draw(done + (total - pending.size) + ' / ' + total + ' 条');
                }
                if (pending.size) throw new Error('连接中断');
            } finally {
                await reader.cancel().catch(() => {
                });
            }
            message = done + total + ' 条，请查看两列接口状态';
        } catch (error) {
            if (started || error instanceof TypeError) {
                for (const row of pending.values()) {
                    for (const key of ['spc101', 'spc102']) {
                        if (row[key] === '待执行') row[key] = '结果待确认 · 请核对 HIS';
                    }
                }
                message = done + (total - pending.size) + ' / ' + total + ' 条，其余结果请到 HIS 核对';
            } else {
                message = error.message;
            }
        } finally {
            busy = false;
            content.removeAttribute('aria-busy');
            execute.removeAttribute('aria-busy');
            renderTabs();
            draw(message);
        }
    };

    execute.disabled = true;
}
