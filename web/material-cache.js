'use strict';
// Pure filtering/merge logic is shared by the page and the JavaScript tests.
(function (root) {
  const defaults = () => ({ page_size: '50', enabled: 'yes', purchasable: '' });
  const normalizeID = value => String(value).replace(/^0+(?=\d)/, '');

    function validID(value) {
        if (!/^\d+$/.test(value)) return false;
        const id = normalizeID(value);
        return id.length < 19 || (id.length === 19 && id <= '9223372036854775807');
    }
  const fold = value => String(value ?? '').normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLocaleLowerCase();
  const textFields = [['name', 7], ['specification', 8], ['manufacturer', 16], ['certificate', 17], ['tender_code', 2]];
  const flagFields = [['enabled', 3], ['volume', 4], ['purchasable', 5], ['temporary', 6]];
  const materialTypes = {'10': '低值', '20': '高值', '60': '试剂'};
  function predicate(filters) {
    const id = String(filters.spd_id || '').trim();
      if (id && !validID(id)) throw new Error('SPD ID 只能填写有效范围内的数字');
    const texts = textFields.map(([field, index]) => [fold(String(filters[field] || '').trim()), index]);
    const flags = flagFields.filter(([field]) => filters[field]);
    const word = fold(String(filters.keyword || '').trim());
    const his = String(filters.his_code || '').trim().toUpperCase();
    return (row, supplierID) => {
      if (his && String(row[1]).toUpperCase() !== his && !String(row[24]).toUpperCase().includes(his)) return false;
      if (id && normalizeID(row[0]) !== normalizeID(id)) return false;
      if (word && !fold(row[0]).includes(word) && !fold(row[7]).includes(word) && !fold(row[8]).includes(word)) return false;
      if (filters.supplier_id && supplierID !== filters.supplier_id) return false;
      if (filters.pur_mode && row[9] !== materialTypes[filters.pur_mode]) return false;
      for (const [value, index] of texts) if (value && !fold(row[index]).includes(value)) return false;
      for (const [field, index] of flags) if (row[index] !== (filters[field] === 'yes' ? '是' : '否')) return false;
      return true;
    };
  }
  function indexes(data, filters) {
    const test = predicate(filters), result = [];
    for (let i = 0; i < data.rows.length; i++)if (test(data.rows[i], data.supplier_ids[i])) result.push(i);
    return result;
  }

    function readMatchIDs(bytes, spreadsheet) {
        let book;
        try {
            book = spreadsheet.read(bytes, {type: 'array'});
        } catch {
            throw new Error('无法读取 Excel 文件，请检查文件格式');
        }
        const ids = new Set();
        const isIDHeading = value => String(value ?? '').trim() === '物资ID';
        let hasColumn = false, invalidCells = 0;
        for (const name of book.SheetNames) {
            const rows = spreadsheet.utils.sheet_to_json(book.Sheets[name], {header: 1, raw: true, blankrows: false});
            const header = rows.findIndex(row => row.some(isIDHeading));
            if (header < 0) continue;
            hasColumn = true;
            const column = rows[header].findIndex(isIDHeading);
            for (let i = header + 1; i < rows.length; i++) {
                const value = rows[i][column];
                const text = String(value ?? '').trim();
                if (!text) continue;
                if (validID(text) && (typeof value !== 'number' || Number.isSafeInteger(value))) ids.add(normalizeID(text));
                else invalidCells++;
            }
        }
        if (!hasColumn) throw new Error('请在 Excel 表头中填写“物资ID”列');
        if (!ids.size) throw new Error('“物资ID”列没有有效的数字 ID');
        return {ids, invalidCells};
    }

    function matchIndexes(data, ids) {
        const indexes = [], matchedIDs = new Set();
        data.rows.forEach((row, index) => {
            const id = normalizeID(row[0]);
            if (ids.has(id)) {
                indexes.push(index);
                matchedIDs.add(id);
            }
        });
        return {indexes, unmatched: ids.size - matchedIDs.size};
    }
  function defaultLayout() {
    return {order:Array.from({length:26},(_,i)=>i),hidden:[],widths:{},sort:-1,direction:''};
  }
  function normalizeLayout(saved) {
    const layout=defaultLayout();
    if(!saved||!Array.isArray(saved.order))return layout;
    const validColumn=i=>Number.isInteger(i)&&i>=0&&i<layout.order.length;
    const order=[...new Set(saved.order.filter(validColumn))];
    layout.order=[0,...order.filter(i=>i!==0),...layout.order.filter(i=>i!==0&&!order.includes(i))];
    if(Array.isArray(saved.hidden))layout.hidden=[...new Set(saved.hidden.filter(i=>validColumn(i)&&!statusColumn(i)))];
    if(!tableColumns(layout).length)layout.hidden=layout.hidden.filter(i=>i!==1);
    for(const [key,width] of Object.entries(saved.widths||{}))if(validColumn(Number(key))&&Number.isInteger(width)&&width>=80&&width<=800)layout.widths[key]=width;
    if(validColumn(saved.sort)&&['asc','desc'].includes(saved.direction)){layout.sort=saved.sort;layout.direction=saved.direction;}
    return layout;
  }
  const columnCollator=new Intl.Collator('zh-CN',{numeric:true,sensitivity:'base'});
  function sortedIndexes(data, source, layout) {
    if(layout.sort<0)return [...source];
    const column=layout.sort,direction=layout.direction==='desc'?-1:1;
    return [...source].sort((a,b)=>{
      const left=data.rows[a][column],right=data.rows[b][column];
      let result=0;
      if(left===''||right==='')result=Number(left==='')-Number(right==='');
      else if([11,12].includes(column)&&Number.isFinite(Number(left))&&Number.isFinite(Number(right)))result=Number(left)-Number(right);
      else result=columnCollator.compare(left,right);
      return result*direction||a-b;
    });
  }
  function visibleColumns(layout){return layout.order.filter(i=>!layout.hidden.includes(i));}
  function statusColumn(column){return column===5||column===6;}
  function tableColumns(layout){return visibleColumns(layout).filter(i=>!statusColumn(i));}
  function valid(data) {
    return !!data && Array.isArray(data.columns) && data.columns.length === 26 && Array.isArray(data.rows) && Array.isArray(data.supplier_ids) && data.rows.length === data.supplier_ids.length && data.supplier_ids.every(id => typeof id === 'string') && data.rows.every(row => Array.isArray(row) && row.length === 26 && row.every(cell => typeof cell === 'string'));
  }
  function hasFilters(filters) { return ['keyword', 'spd_id', 'name', 'specification', 'manufacturer', 'certificate', 'tender_code', 'his_code', 'supplier_id', 'pur_mode', 'enabled', 'volume', 'purchasable', 'temporary'].some(key => String(filters[key] || '').trim() !== ''); }
  function merge(data, fresh, filters) {
    if (!valid(fresh)) throw new Error('耗材数据不完整，请重新刷新');
    if (!hasFilters(filters)) return { ...fresh, complete: true };
    if (!valid(data)) throw new Error('缺少全量缓存，请先加载耗材');
    const test = predicate(filters), identity = (row, supplier) => JSON.stringify([row[0], supplier, row[17]]);
    const replaced = new Set(fresh.rows.map((row, i) => identity(row, fresh.supplier_ids[i]))), records = [];
    data.rows.forEach((row, i) => { if (!test(row, data.supplier_ids[i]) && !replaced.has(identity(row, data.supplier_ids[i]))) records.push([row, data.supplier_ids[i]]); });
    fresh.rows.forEach((row, i) => records.push([row, fresh.supplier_ids[i]]));
    records.sort((a, b) => { const left = normalizeID(a[0][0]), right = normalizeID(b[0][0]); return left.length - right.length || (left < right ? -1 : left > right ? 1 : 0) || a[0][1].localeCompare(b[0][1]) || a[0][17].localeCompare(b[0][17]); });
    return { ...data, rows: records.map(item => item[0]), supplier_ids: records.map(item => item[1]), total: records.length, refreshed_at: fresh.fetched_at, complete: true };
  }
  async function database() {
    if (!root.indexedDB) throw new Error('浏览器不支持本地持久缓存');
    return new Promise((resolve, reject) => { const request = root.indexedDB.open('spdhelper-materials-v3', 1); request.onupgradeneeded = () => request.result.createObjectStore('snapshots'); request.onsuccess = () => resolve(request.result); request.onerror = () => reject(request.error); request.onblocked = () => reject(new Error('本地缓存被占用')); });
  }
  async function storage(account, value, write) {
    const db = await database();
    try { return await new Promise((resolve, reject) => {
      const tx = db.transaction('snapshots', write ? 'readwrite' : 'readonly'), store = tx.objectStore('snapshots');
      let result = null;
      const request = !write ? store.get(account) : value === null ? store.delete(account) : store.put(value, account);
      request.onsuccess = () => { result = request.result; };
      tx.oncomplete = () => resolve(result);
      tx.onerror = () => reject(tx.error);
      tx.onabort = () => reject(tx.error || new Error('本地缓存操作未完成'));
    }); } finally { db.close(); }
  }
  function normalizeCodes(data) { for (const row of data.rows) { row[1] = row[1].toUpperCase(); row[24] = row[24].toUpperCase(); } return data; }

    const api = {
        normalizeCodes,
        defaults,
        indexes,
        readMatchIDs,
        matchIndexes,
        predicate,
        valid,
        merge,
        hasFilters,
        defaultLayout,
        normalizeLayout,
        sortedIndexes,
        visibleColumns,
        statusColumn,
        tableColumns,
        load: account => storage(account, null, false),
        save: (account, value) => storage(account, value, true),
        invalidate: account => storage(account, null, true)
    };
  root.MaterialData = api;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})(globalThis);
