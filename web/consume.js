'use strict';

const consumeHeaders = ['序号', '唯一码', '计费科室', '病人姓名', '病案号'];

function exportConsumeTemplate() {
  const book = XLSX.utils.book_new();
  const sheet = XLSX.utils.aoa_to_sheet([consumeHeaders]);
  sheet['!cols'] = [10, 26, 30, 20, 24].map(wch => ({wch}));
  for (let n = 2; n <= 1001; n++) {
    sheet['A'+n] = {t:'str', v:'', f:'IF(B'+n+'="","",ROW()-1)'};
    for (const col of 'BCDE') sheet[col+n] = {t:'s', v:'', z:'@'};
  }
  sheet['!ref'] = 'A1:E1001';
  XLSX.utils.book_append_sheet(book, sheet, '批量补消耗');
    writeExportWorkbook(book, '批量补消耗模板');
}

function parseConsumption(sheet) {
  const [header = [], ...lines] = XLSX.utils.sheet_to_json(sheet, {header:1, raw:false, defval:''});
  const indexes = consumeHeaders.slice(1).map(name => header.findIndex(v => String(v).trim() === name));
  if (indexes.includes(-1)) throw new Error('请使用批量补消耗模板，保留原表头');
  const rows = lines.map(line => {
    const [Code, Billing, Patient, Record] = indexes.map(i => String(line[i] ?? '').trim());
    return {Code, Billing, Patient, Record};
  }).filter(row => Object.values(row).some(Boolean));
  if (!rows.length) throw new Error('模板中没有数据');
  if (rows.some(row => !row.Code)) throw new Error('存在未填写唯一码的记录，请检查模板');
  return rows;
}

function consumeGroups(rows) {
  const groups = new Map();
  for (const row of rows) {
    if (row.Problem) continue;
    const key = JSON.stringify([row.Record, row.Patient, row.BillingID, row.DeptID]);
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(row);
  }
  return [...groups.values()];
}

function renderConsume(content) {
  const panel = el('section','panel consume-panel'), bar = el('div','consume-bar');
  const download = el('button','secondary','导出模板 xlsx'), upload = el('button','secondary','导入模板');
  const file = el('input'), run = el('button','','批量执行'), status = el('div','consume-status');
  file.type = 'file'; file.accept = '.xlsx'; file.hidden = true;
  download.onclick = exportConsumeTemplate;
  upload.onclick = () => file.click();
  bar.append(download, upload, file, run);
  let rows = [], busy = false;
  const grid = new LayoutTable('consume', [
    ['Dept','库存科室',170,true], ['Code','唯一码',180,true],
    ['DisplayID','ID',90,true], ['Name','名称',205,true],
    ['Spec','规格',180], ['Maker','厂家',210], ['Supplier','供应商',210],
    ['Price','价格',100], ['Billing','计费科室',175], ['Patient','病人姓名',110],
    ['Record','病案号',145], ['Problem','处理结果',240,true]
  ], [
    ['消耗', row => execute([row]), undefined, '', row => busy || !!row.Problem],
    ['删除', row => { rows.splice(rows.indexOf(row),1); draw(); }, undefined, 'secondary', () => busy]
  ], {showSelectAll:false, pinnedColumns:4, filename:'批量补消耗.xlsx'});
  panel.append(bar,status);
  content.append(panel,grid.root);
  const post = (action, data) => api('/api/consume/'+action,{method:'POST',body:JSON.stringify(data)});
  function draw(message='') {
    upload.disabled = busy;
    const pending = rows.filter(v => !v.Problem).length;
    run.disabled = busy || !pending;
    status.textContent = message || (rows.length ? '共 '+rows.length+' 条，待消耗 '+pending+' 条' : '填写唯一码、计费科室全称、病人姓名和病案号后导入，序号自动生成。');
    grid.setRows(rows, null, grid.rows === rows ? grid.pagination.page : 1);
  }
  file.onchange = async () => {
    const source = file.files[0];
    if (!source || busy) return;
    file.value = '';
    busy = true;
    draw('正在读取模板和科室库存…');
    let message;
    try {
      const book = XLSX.read(await source.arrayBuffer(),{type:'array'});
      rows = await post('preview',parseConsumption(book.Sheets[book.SheetNames[0]]));
      for (const row of rows) row.DisplayID = row.GoodsID.split("-").pop();
    } catch (err) { message = err.message; }
    finally { busy = false; draw(message); }
  };
  async function execute(selection) {
    if (busy) return;
    const groups = consumeGroups(selection);
    const total = groups.reduce((n,g) => n+g.length,0);
    if (!total || !confirm('确认消耗 '+total+' 条耗材，共 '+groups.length+' 张出库单？将提交至 SPD。')) return;
    busy = true;
    let success = 0, failed = 0;
    draw('正在执行…');
    try {
      for (const group of groups) {
        status.textContent = '正在消耗，已处理 '+(success+failed)+' / '+total+' 条';
        try {
          const {bill} = await post('save',group);
          for (const row of group) { row.Problem = '已消耗 '+bill; }
          success += group.length;
        } catch (err) {
          for (const row of group) row.Problem = err.message+'，请核对后重新导入';
          failed += group.length;
        }
      }
    } finally {
      busy = false;
      draw('成功 '+success+' 条，待核对 '+failed+' 条，跳过 '+(selection.length-total)+' 条');
    }
  }
  run.onclick = () => execute(rows);
  draw();
}

