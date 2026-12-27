'use strict';

ZXingWASM.prepareZXingModule({overrides: {
  locateFile: (path, prefix) => path.endsWith('.wasm') ? '/zxing_reader.wasm' : prefix + path
}});

function cleanEPCs(values) {
  return [...new Set(values.flatMap(value => String(value ?? '').split(/[\s,，;；、]+/))
    .map(value => value.trim().toUpperCase()).filter(value => /^E[0-9]{15}$/.test(value)))];
}

async function readEPCWorkbook(file) {
  const workbook = XLSX.read(await file.arrayBuffer(), {type:'array'});
  const values = [];
  let found = false;
  for (const name of workbook.SheetNames) {
    const rows = XLSX.utils.sheet_to_json(workbook.Sheets[name], {header:1, defval:'', raw:false});
    const header = rows.findIndex(row => row.some(value => /EPC|唯一码|高值码/i.test(String(value))));
    if (header < 0) continue;
    found = true;
    const columns = rows[header].map((value,index) => /EPC|唯一码|高值码/i.test(String(value)) ? index : -1).filter(index => index >= 0);
    for (const row of rows.slice(header+1)) for (const index of columns) values.push(row[index]);
  }
  if (!found) throw new Error('未找到名称包含 EPC、唯一码或高值码的列');
  return cleanEPCs(values);
}

const epcFields = [
  ['epc','唯一码',280,true],
  ['stock','库存科室',150], ['billing','计费科室',150],
  ['patientId','病案号',130], ['patientName','病人姓名',110], ['useDate','消耗时间',175],
  ['goodsId','ID',155], ['goodsName','名称',220], ['goodsGg','规格',180],
  ['mfrsName','厂家',200], ['price','价格',100],
  ['status','消耗状态',100,false,{type:'stamp',column:false,stamp:{
    target:'epc',position:'after',direction:'straight',values:{
      '已消耗':{text:'已消耗',color:'#25843b',engraving:'relief'},
      '未消耗':{text:'未消耗',color:'#c62828',engraving:'relief'},
      '已退货':{text:'已退货',color:'#b58b00',engraving:'relief'}
    }
  }}]
];

function epcRow(epc, response) {
  const data = response.data;
  if (String(response.code) !== '0' || !data || typeof data !== 'object') {
    throw Object.assign(new Error(response.msg || response.message || '未查询到追溯数据'),{response});
  }
  const status = String(data.useStatus ?? '').trim();
  return {...data, epc, response, status:status === '退货' ? '已退货' : status,
    goodsId:String(data.goodsId ?? '').replace(/^.*-(?=[0-9]+$)/,''),
    stock:data.kcDeptName || data.execDeptName || data.stocName,
    billing:data.jfDeptName,
    mfrsName:data.mfrsName || data.hosMfrsName,
    price:data.price ?? data.goodsPrice ?? data.unitPrice,
    patientId:data.patientId || data.patientInHosId};
}

function showEPCDetail(row) {
  const dialog = el('dialog','material-dialog bill-dialog epc-detail');
  const header=el('div','material-dialog-header');
  header.append(el('h2','','追溯详情 '+row.epc));
  const body=el('div','epc-detail-body');
  function summary(fields) {
    const line=el('div','epc-summary');
    for(const [label,value] of fields) {
      const item=el('span');
      item.append(el('strong','',label+' '),document.createTextNode(value || '—'));
      line.append(item);
    }
    body.append(line);
  }
  summary([['ID',row.goodsId],['名称',row.goodsName],['规格',row.goodsGg],['库存科室',row.stock],['是否消耗',row.status]]);
  if(row.status==='已消耗') summary([['计费科室',row.billing],['病人姓名',row.patientName],['病案号',row.patientId],['消耗时间',row.useDate]]);
  const nodes = row.response?.data?.traceablityNodes;
  const labels = {billId:'单据ID',fillerName:'制单人',auditor:'审核人',fillDate:'记账时间',
    inDeptName:'入库科室',outDeptName:'出库科室',outOrgName:'配送机构',
    invoiceCode:'发票号',invoiceNumber:'发票代码',invoiceDate:'发票日期'};
  if (!Array.isArray(nodes) || !nodes.length) body.append(el('p','muted',row.error || '暂无追溯节点'));
  else for (const node of nodes) {
    const card=el('section','epc-node');
    card.append(el('h3','',node.inType || '追溯节点'));
    const fields=el('dl','epc-node-fields');
    for (const [key,label] of Object.entries(labels)) if (node[key] != null && node[key] !== '') {
      fields.append(el('dt','',label),el('dd','',String(node[key])));
    }
    card.append(fields);
    const details=el('details');
    details.append(el('summary','','节点原始数据'),el('pre','epc-raw',JSON.stringify(node,null,2)));
    card.append(details);body.append(card);
  }
  if(row.response) {
    const raw=el('details');
    raw.append(el('summary','','原始响应'),el('pre','epc-raw',JSON.stringify(row.response,null,2)));
    body.append(raw);
  }
  const footer=el('div','material-dialog-footer'), close=el('button','secondary','关闭');
  close.onclick=()=>dialog.close();footer.append(close);
  dialog.append(header,body,footer);document.body.append(dialog);
  dialog.onclose=()=>dialog.remove();dialog.showModal();
}

function renderCabinetExceptions(content) {
  const filters=el('form','bill-filters');
  for(const [key,label] of [['dept','领用科室'],['product','产品'],['epc','唯一码'],['start','领用开始日期'],['end','领用结束日期']]) {
    const input=el(key==='dept'?'select':'input');
    input.name=key;
    if(key==='dept') {
      input.append(new Option('全部',''),new Option('妇儿麻醉科','h00a2org-818'),new Option('手术室','h00a2org-811'),new Option('放射介入室','h00a2org-942'));
    } else if(key==='start'||key==='end') input.type='date';
    else input.placeholder=key==='product'?'名称或 ID':label;
    const field=el('label');
    field.append(el('span','',label),input);
    filters.append(field);
  }
  const search=el('button','','查询');
  filters.append(search);
  let query={};
  async function trace(row) {
    try {
      const result=await api('/api/epc/trace?epc='+encodeURIComponent(row.epc));
      if(grid.root.isConnected) showEPCDetail(epcRow(row.epc,result));
    } catch(error) {
      showEPCDetail({...row,goodsGg:row.spec,error:error.message});
    }
  }
  const grid=new LayoutTable('cabinet-exceptions',[
    ['epc','唯一码',190,true],['dept','领用科室',130],['goodsId','产品ID',105],
    ['goodsName','商品名称',220],['spec','商品规格',180],['unit','单位',75],
    ['maker','生产厂家',220],['supplier','供应商',220],['receiver','领用人',110],['taken','领用时间',180]
  ],[['追溯',trace]],{
    filename:'高值异常查询.xlsx',paginationMode:'server',
    loadPage:async(page,size)=>{
      search.disabled=true;
      search.textContent='查询中…';
      try {
        return await api('/api/epc/exceptions?'+new URLSearchParams({...query,page,size}));
      } finally {
        search.disabled=false;
        search.textContent='查询';
      }
    }
  });
  content.append(filters,grid.root);
  filters.onsubmit=e=>{
    e.preventDefault();
    if(grid.pagination.busy)return;
    query=Object.fromEntries(new FormData(filters));
    grid.changePage(1);
  };
  grid.ready.then(()=>grid.changePage(1));
}

function renderEPC(content) {
  const panel=el('div','panel epc-query'), heading=el('div','panel-heading');
  heading.append(el('h2','','EPC 追溯'));
  const controls=el('div','epc-controls'), input=el('textarea','epc-input');
  input.rows=3;input.placeholder='输入唯一码（支持多行），或拖入二维码 / 条码图片';
  input.setAttribute('aria-label','EPC 唯一码');
  const query=el('button','','查询'), importButton=el('button','secondary','批量导入');
  const pairButton=el('button','secondary','手机扫码接入'), file=el('input');
  file.type='file';file.accept='.xls,.xlsx';file.hidden=true;
  const status=el('p','muted epc-progress'), pairing=el('div','epc-pair');
  pairing.hidden=true;
  controls.append(input,query,importButton,pairButton,file);
  panel.append(heading,controls,status,pairing);
  const grid=new LayoutTable('epc-trace',epcFields,[
    ['详细信息',showEPCDetail],
    ['删除',row=>{
      grid.rows=grid.rows.filter(item=>item!==row);
      grid.selected.delete(row);
      errors.delete(row.epc);
      grid.pagination.update(grid.pagination.page,grid.rows.length);
      grid.render();
    },()=>true,'bill-danger-button']
  ],{filename:'EPC追溯结果.xlsx'});
  grid.ready.then(()=>{
    const previousDefault=['epc','stock','billing','goodsId','goodsName','goodsGg','mfrsName','price','useDate','patientName','patientId'];
    if(grid.order.join(',')===previousDefault.join(',')){
      grid.order=grid.columnKeys();
      grid.save();
      grid.render();
    }
  });
  content.append(panel,grid.root);
  let busy=false, pollTimer=null, polling=false;
  const waiting=new Set();
  const errors=new Map();
  const materials=new Map();
  function enqueue(values) {
    const valid=cleanEPCs(values);
    for (const code of valid) {
      if (!grid.rows.some(row=>row.epc===code&&!row.error)) waiting.add(code);
    }
    if (!valid.length) status.textContent='没有符合 E + 15 位数字格式的唯一码';
    else drain();
  }
  async function drain() {
    if (busy || !waiting.size) return;
    busy=true;query.disabled=importButton.disabled=true;
    let count=0;
    try {
      while (waiting.size && content.isConnected) {
        const epc=waiting.values().next().value;waiting.delete(epc);
        if (grid.rows.some(row=>row.epc===epc&&!row.error)) continue;
        status.textContent='正在追溯 '+epc+'，已处理 '+count+' 条，待处理 '+waiting.size+' 条';
        let row;
        try {
          const response=await api('/api/epc/trace?epc='+encodeURIComponent(epc));
          row=epcRow(epc,response);
          if (row.goodsId && (row.price == null || row.price === '' || !row.mfrsName)) {
            const id=String(row.goodsId).split('-').pop();
            if (/^[0-9]+$/.test(id)) {
              try {
                if (!materials.has(id)) {
                  const result=await api('/api/materials?spd_id='+encodeURIComponent(id));
                  const material=result.rows?.find(item=>String(item[0])===id || String(item[0])===String(row.goodsId));
                  if(material)materials.set(id,material);
                }
                const material=materials.get(id);
                if(material) {
                  if(row.price == null || row.price === '')row.price=material[11];
                  if(!row.mfrsName)row.mfrsName=material[16];
                }
              } catch { /* Trace data stays available if the material catalog is unavailable. */ }
            }
          }
          errors.delete(epc);
        } catch(e) {
          row={epc,goodsName:"查询失败",error:e.message,response:e.response};
          errors.set(epc,e.message);
        }
        if(!content.isConnected)break;
        const previous=grid.rows.find(item=>item.epc===epc);
        if(previous) {
          const index=grid.rows.indexOf(previous);
          grid.rows[index]=row;
          if(grid.selected.delete(previous))grid.selected.add(row);
        } else grid.rows.push(row);
        grid.pagination.update(grid.pagination.page,grid.rows.length);
        grid.render();
        count++;
      }
      status.textContent='追溯完成 '+count+' 条'+(errors.size?'，失败 '+errors.size+' 条（详细信息查看原因，可重新查询）':'');
    } finally {
      busy=false;query.disabled=importButton.disabled=false;
    }
  }
  query.onclick=()=>enqueue([input.value]);
  input.onkeydown=e=>{if(e.key==='Enter'&&!e.shiftKey){e.preventDefault();query.click();}};
  importButton.onclick=()=>file.click();
  file.onchange=async()=>{
    const selected=file.files[0];file.value='';
    if(!selected)return;
    try {
      status.textContent='正在本地解析 Excel…';
      enqueue(await readEPCWorkbook(selected));
    } catch(e) {status.textContent='导入失败：'+e.message;}
  };
  input.ondragover=e=>{if(e.dataTransfer.types.includes('Files')){e.preventDefault();input.classList.add('epc-drop');}};
  input.ondragleave=()=>input.classList.remove('epc-drop');
  input.ondrop=async e=>{
    if(!e.dataTransfer.files.length)return;
    e.preventDefault();input.classList.remove('epc-drop');
    try {
      status.textContent='正在识别图片中的二维码 / 条码…';
      const codes=[];
      for (const image of e.dataTransfer.files) {
        const bitmap=await createImageBitmap(image);
        try {
          const canvas=document.createElement('canvas');
          canvas.width=bitmap.width;canvas.height=bitmap.height;
          const ctx=canvas.getContext('2d',{willReadFrequently:true});
          ctx.fillStyle='white';ctx.fillRect(0,0,canvas.width,canvas.height);
          ctx.drawImage(bitmap,0,0);
          const results=await ZXingWASM.readBarcodes(ctx.getImageData(0,0,canvas.width,canvas.height),{tryHarder:true,maxNumberOfSymbols:255});
          codes.push(...results.map(result=>result.text));
        } finally {bitmap.close();}
      }
      const valid=cleanEPCs(codes);
      input.value=cleanEPCs([input.value,...valid]).join('\n');
      status.textContent='识别到 '+valid.length+' 个有效唯一码';
    } catch(e) {status.textContent='图片识别失败：'+e.message;}
  };
  async function poll() {
    if(!content.isConnected){clearInterval(pollTimer);return;}
    if(polling)return;
    polling=true;
    try {
      const result=await api('/api/epc/scan');
      if(content.isConnected && result.epcs?.length)enqueue(result.epcs);
    } catch(e) {
      if(e.status===401||e.status===403){clearInterval(pollTimer);status.textContent='登录已失效，请重新登录后接收扫码结果';}
      else status.textContent='手机扫码接收暂时失败：'+e.message;
    } finally{polling=false;}
  }
  const endpoint=el('input');endpoint.readOnly=true;endpoint.value=location.origin+'/api/epc/scan';
  const key=el('input');key.readOnly=true;
  const label1=el('label','','提交地址'),label2=el('label','','Bearer TOKEN');
  label1.append(endpoint);label2.append(key);
  const rotateButton=el('button','secondary','重新生成 TOKEN');
  pairing.append(label1,label2,rotateButton,el('p','muted','TOKEN 按当前账号永久有效。手机提交的扫码结果将自动查询；重新生成后旧 TOKEN 立即失效。'));
  async function loadToken(rotate=false) {
    pairButton.disabled=rotateButton.disabled=true;
    try {
      const result=await api('/api/epc/pair',{method:'POST',body:JSON.stringify({rotate})});
      key.value=result.token;
      pairing.hidden=false;
      if(rotate)status.textContent='TOKEN 已更新，请同步更新手机端配置';
    } catch(e){status.textContent=e.message;}
    finally{pairButton.disabled=rotateButton.disabled=false;}
  }
  pairButton.onclick=()=>{
    if(!pairing.hidden){pairing.hidden=true;return;}
    loadToken();
  };
  rotateButton.onclick=()=>{
    if(confirm('重新生成 TOKEN 后，旧 TOKEN 将立即失效。确定更新？'))loadToken(true);
  };
  pollTimer=setInterval(poll,1500);poll();
}
