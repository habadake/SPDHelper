const test=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const data=require('../web/material-cache.js');
const xlsx = require('../web/xlsx.full.min.js');
function row(id,enabled='是',purchase='是',temporary='否',name='导管'){
 const value=Array(26).fill('');Object.assign(value,{0:String(id),2:'00123',3:enabled,4:'否',5:purchase,6:temporary,7:name,8:'0.5mm',15:'同名供方',16:'厂家',17:'证001'});return value;
}
function dataset(rows,suppliers=rows.map(()=>'supplier-a')){return {columns:Array.from({length:26},(_,i)=>String(i)),rows,supplier_ids:suppliers,total:rows.length,fetched_at:'2026-12-25T00:00:00Z'};}
test('default filters, literal text, numeric IDs and exact supplier IDs',()=>{
 const all=dataset([row(1),row(2,'否'),row(3,'是','否'),row(4,'是','是','是'),row(5,'是','是','否','导管%_')],['a','a','a','a','b']);
 assert.deepEqual(data.indexes(all,data.defaults()),[0,2,3,4]);
 assert.deepEqual(data.indexes(all,{supplier_id:'b'}),[4]);
 assert.deepEqual(data.indexes(all,{spd_id:'00001'}),[0]);
 assert.deepEqual(data.indexes(all,{name:'%_'}),[4]);
 assert.equal(data.indexes(all,{}).length,5);
 assert.throws(()=>data.indexes(all,{spd_id:'1 OR 1=1'}));
 assert.equal(data.valid({...all,supplier_ids:[]}),false);
});
test('filtered refresh preserves other ranges and full refresh replaces everything',()=>{
 const old=dataset([row(1),row(2,'否'),row(3,'是','否')]);
 const fresh=dataset([row(1,'是','是','否','新名称'),row(4)]);
 const merged=data.merge(old,fresh,data.defaults());
 assert.deepEqual(merged.rows.map(r=>r[0]),['1','2','4']);
 assert.equal(merged.rows[0][7],'新名称');
 assert.deepEqual(data.indexes(merged,data.defaults()),[0,2]);
 assert.equal(data.merge(old,dataset([]),{}).rows.length,0);
 const previouslyOutside=dataset([row(1,'否')]);
 assert.equal(data.merge(previouslyOutside,dataset([row(1)]),{enabled:'yes'}).rows.length,1);
});
test('combined keyword matches substrings of ID OR name OR specification',()=>{
 const first=row(123,'是','是','否','输液器'),second=row(124,'是','是','否','123 号导管'),third=row(125,'是','是','否','针头');first[8]='0.5mm';second[8]='10mm';third[8]='123 mm';
 const all=dataset([first,second,third]);
 assert.deepEqual(data.indexes(all,{keyword:'123'}),[0,1,2]);
 assert.deepEqual(data.indexes(all,{keyword:'000123'}),[]);
 assert.deepEqual(data.indexes(all,{keyword:'0.5mm'}),[0]);
 assert.deepEqual(data.indexes(all,{keyword:'导管'}),[1]);
 assert.deepEqual(data.indexes(all,{keyword:'9223372036854775808'}),[]);
 assert.equal(data.hasFilters({keyword:'123'}),true);
 const middleID=row(8125903),nameMatch=row(4,'是','是','否','导管1259'),specMatch=row(5);specMatch[8]='1259mm';
 const fuzzy=dataset([row(1259),middleID,nameMatch,specMatch,row(6)]);
 assert.deepEqual(data.indexes(fuzzy,{keyword:'1259'}),[0,1,2,3]);
});
test('all browser scripts parse',()=>{
 for(const name of ['app.js','pickers.js','logistics.js','consumption-summary.js','logistics-catalog.js','material-cache.js','materials-page.js','dept-import.js','change-bills.js','epc.js'])new vm.Script(fs.readFileSync(path.join(__dirname,'../web',name),'utf8'),{filename:name});
});
test('material type filter preserves other cached types during refresh',()=>{
 const rows=[row(1),row(2),row(3),row(4)];['低值','高值','试剂','未知'].forEach((type,i)=>rows[i][9]=type);
 const all=dataset(rows);assert.deepEqual(data.indexes(all,{pur_mode:'10'}),[0]);assert.deepEqual(data.indexes(all,{pur_mode:'20'}),[1]);assert.deepEqual(data.indexes(all,{pur_mode:'60'}),[2]);assert.equal(data.indexes(all,{pur_mode:''}).length,4);
 const merged=data.merge(all,dataset([rows[1]]),{pur_mode:'20'});assert.equal(merged.rows.length,4);
});

function matchWorkbook(bookType, rows) {
    const book = xlsx.utils.book_new();
    xlsx.utils.book_append_sheet(book, xlsx.utils.aoa_to_sheet([['名称'], ['导管']]), '说明');
    xlsx.utils.book_append_sheet(book, xlsx.utils.aoa_to_sheet(rows), '物资');
    return xlsx.write(book, {type: 'array', bookType});
}

test('Excel matching reads xls and xlsx, deduplicates IDs and preserves long text IDs', () => {
    for (const bookType of ['biff8', 'xlsx']) {
        const bytes = matchWorkbook(bookType, [['耗材导出清单'], ['备注', ' 物资ID '], ['', 2], ['', '0002'], ['', '9223372036854775807'], ['', '无效'], ['', '9223372036854775808'], ['', 2.5]]);
        const match = data.readMatchIDs(bytes, xlsx);
        assert.deepEqual([...match.ids], ['2', '9223372036854775807']);
        assert.equal(match.invalidCells, 3);
        const all = dataset([row(1), row(2, '否'), row(2), row(20)]);
        assert.deepEqual(data.matchIndexes(all, match.ids), {indexes: [1, 2], unmatched: 1});
    }
    assert.throws(() => data.readMatchIDs(matchWorkbook('xlsx', [['名称'], ['导管']]), xlsx), /物资ID/);
    assert.throws(() => data.readMatchIDs(matchWorkbook('xlsx', [['物资ID'], ['非法']]), xlsx), /没有有效/);
});

class Element{
 classList={
  add:(...names)=>{this.className=[this.className,...names].filter(Boolean).join(' ');},
     remove: name => {
         this.className = this.className.split(' ').filter(value => value !== name).join(' ');
     },
  toggle:(name,enabled)=>{const classes=new Set(this.className.split(' '));if(enabled)classes.add(name);else classes.delete(name);this.className=[...classes].join(' ');}
 };

    constructor(tag) {
        this.tagName = tag;
        this.children = [];
        this.parent = null;
        this.listeners = {};
        this.attributes = new Map();
        this.name = '';
        this.disabled = false;
        this.textContent = '';
        this.style = {
            setProperty(key, value) {
                this[key] = value;
            }
        };
    }
 get isConnected(){return !!this.root||!!this.parent?.isConnected;}

    get firstElementChild() {
        return this.children[0] ?? null;
    }
 append(...nodes){for(const node of nodes){node.parent=this;this.children.push(node);}}

    after(node) {
        node.remove();
        node.parent = this.parent;
        this.parent.children.splice(this.parent.children.indexOf(this) + 1, 0, node);
    }
 prepend(...nodes){for(const node of nodes)node.parent=this;this.children.unshift(...nodes);}
 replaceChildren(...nodes){for(const node of this.children)node.parent=null;this.children=[];this.append(...nodes);}

    setAttribute(name, value) {
        this.attributes.set(name, String(value));
    }

    getAttribute(name) {
        return this.attributes.get(name) ?? null;
    }

    removeAttribute(name) {
        this.attributes.delete(name);
    }
 select(){}
 focus(){for(const fn of this.listeners.focus||[])fn();}
 scrollIntoView(){}
 showModal(){this.open=true;}
 close(){this.open=false;}

    togglePopover(open) {
        this.open = open;
    }
 addEventListener(name,fn){(this.listeners[name]??=[]).push(fn);}
 querySelectorAll(tag){const result=[];for(const node of this.children){if(node.tagName===tag)result.push(node);result.push(...node.querySelectorAll(tag));}return result;}
 get value(){if(this.tagName==='select')return this._value??this.children[0]?.value??'';return this._value??'';}
 set value(value){this._value=String(value);}
 remove(){if(this.parent)this.parent.children=this.parent.children.filter(n=>n!==this);this.parent=null;}
 click(){}
}
class FormDataMock{
 constructor(form){this.values=[...form.querySelectorAll('input'),...form.querySelectorAll('select')].filter(el=>el.name&&!el.disabled).map(el=>[el.name,el.value]);}
 [Symbol.iterator](){return this.values[Symbol.iterator]();}
}
async function settle(){for(let i=0;i<8;i++)await new Promise(resolve=>setImmediate(resolve));}
function pageHarness(cached=null,suppliers=[{id:'supplier-a',name:'同名供方'}],departmentAPI=null,browser={cookies:new Map(),session:new Map()}){
 const requests=[],saved=[],exports=[],alerts=[],all=dataset([row(1),row(2,'否'),row(3,'是','否'),row(4,'是','是','是')]);
 const content=new Element('section');content.root=true;
 const documentMock={body:content,get cookie(){return [...browser.cookies].map(([key,value])=>key+'='+value).join('; ');},set cookie(value){const entry=value.split(';')[0],separator=entry.indexOf('=');browser.cookies.set(entry.slice(0,separator),entry.slice(separator+1));}};
 const sessionStorage={getItem:key=>browser.session.get(key)??null,setItem:(key,value)=>browser.session.set(key,value),removeItem:key=>browser.session.delete(key)};
 const context=vm.createContext({console,sessionStorage,Option:class extends Element{constructor(text,value){super("option");this.textContent=text;this.value=value;}},FormData:FormDataMock,URLSearchParams,AbortController,setTimeout:()=>0,clearTimeout(){},currentUser:{username:'alice'},document:documentMock,alert:message=>alerts.push(message),URL:{createObjectURL:()=>'',revokeObjectURL(){}},showLogin:message=>{throw new Error(message);},el:(tag,cls,text)=>{const value=new Element(tag);value.className=cls||'';if(text!==undefined)value.textContent=text;return value;},api:async(url,options)=>{requests.push(url);if(url.startsWith('/api/dept-import')&&departmentAPI)return departmentAPI(url,options);if(url==='/api/materials/suppliers')return {suppliers};if(url==='/api/materials/layout'){if(options?.method==='PUT')browser.layout=JSON.parse(options.body);return browser.layout||null;}return all;},fetch:async(url,options)=>{exports.push({url,body:JSON.parse(options.body)});return {ok:true,blob:async()=>({})};}});
 vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/material-cache.js'),'utf8'),context);
 context.MaterialData.load=async()=>cached;context.MaterialData.save=async(account,value)=>saved.push({account,value});
 vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/pickers.js'),'utf8'),context);
 vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/dept-import.js'),'utf8'),context);
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/workbook-export.js'), 'utf8'), context);
 vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/change-bills.js'),'utf8'),context);
 vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/materials-page.js'),'utf8'),context);
 context.content=content;vm.runInContext('renderMaterials(content)',context);
 return {context,content,requests,saved,exports,alerts,state:()=>vm.runInContext('materialState',context)};
}
test('page auto-loads full snapshot once; input and pagination stay local; refresh sends source filters; export uses cached rows',async()=>{
 const h=pageHarness();await settle();assert.equal(h.requests.filter(url=>url==='/api/materials/snapshot').length,1);
 assert.equal(h.state().indexes.length,3);assert.equal(h.saved[0].account,'alice');
 const form=h.content.querySelectorAll('form')[0],name=form.querySelectorAll('input').find(el=>el.name==='keyword'),enabled=form.querySelectorAll('select').find(el=>el.name==='enabled');
 const before=h.requests.length;name.value='导管';form.listeners.input[0]();enabled.value='';form.listeners.change[0]();assert.equal(h.requests.length,before);
 name.value='';form.listeners.input[0]();assert.equal(h.state().indexes.length,4);
 const next=h.content.querySelectorAll('button').find(el=>el.textContent==='下一页');next.onclick();assert.equal(h.requests.length,before);
 await form.listeners.submit[0]({preventDefault(){}});assert.ok(h.requests.at(-1).startsWith('/api/materials/snapshot?'));
 assert.equal(new URLSearchParams(h.requests.at(-1).split('?')[1]).get('purchasable'),'');assert.equal(new URLSearchParams(h.requests.at(-1).split('?')[1]).get('temporary'),'');
 const after=h.requests.length,exportButton=h.content.querySelectorAll('button').find(el=>el.textContent==='导出耗材目录');exportButton.onclick();const exportDialog=h.content.querySelectorAll('dialog')[0];await exportDialog.querySelectorAll('button').find(button=>button.textContent==='确定').onclick();
 assert.equal(h.requests.length,after);assert.equal(h.exports[0].url,'/api/materials/export-local');assert.equal(h.exports[0].body.rows.length,h.state().indexes.length);
});
test('a valid account-local cache avoids snapshot database requests on revisit',async()=>{
 const h=pageHarness({...dataset([row(1),row(2,'否')]),complete:true});await settle();
 assert.equal(h.requests.filter(url=>url.includes('/snapshot')).length,0);assert.equal(h.state().indexes.length,1);
 vm.runInContext('resetMaterials()',h.context);assert.equal(h.state().data,null);assert.equal(h.state().indexes.length,0);
});
test('match button loads the server snapshot, shows disabled materials and can clear the match', async () => {
    const h = pageHarness({...dataset([row(1)]), complete: true});
    await settle();
    const button = text => h.content.querySelectorAll('button').find(el => el.textContent === text);
    const match = button('匹配表格'), input = h.content.querySelectorAll('input').find(el => el.type === 'file');
    assert.equal(match.parent.children[match.parent.children.indexOf(match) + 1], button('清空选择'));
    assert.equal(input.accept, '.xlsx,.xls');
    let opened = false;
    input.click = () => {
        opened = true;
    };
    match.onclick();
    assert.ok(opened);
    h.context.XLSX = xlsx;
    input.files = [{name: '耗材.xls', arrayBuffer: async () => matchWorkbook('biff8', [['物资ID'], ['0002'], ['20']])}];
    await input.onchange();
    assert.equal(h.requests.filter(url => url === '/api/materials/snapshot').length, 1);
    assert.deepEqual(Array.from(h.state().indexes, i => h.state().data.rows[i][0]), ['2']);
    assert.match(h.content.querySelectorAll('span').find(el => el.className === 'result-summary').textContent, /未匹配 1 个 ID/);
    button('导出耗材目录').onclick();
    await h.content.querySelectorAll('dialog')[0].querySelectorAll('button').find(el => el.textContent === '确定').onclick();
    assert.equal(h.exports[0].body.rows[0][0], '2');
    button('清除匹配').onclick();
    assert.equal(h.state().match, null);
    assert.equal(h.state().indexes.length, 3);
    await button('全量刷新').onclick();
    assert.equal(h.requests.at(-1), '/api/materials/snapshot?refresh=1');
});
test('supplier combobox narrows locally, selects IDs, handles no matches and clears selection',async()=>{
 const suppliers=[{id:'a',name:'华润医疗'},{id:'b',name:'龙飞医疗'},{id:'c',name:'龙飞药械'}];
 const h=pageHarness({...dataset([row(1),row(2),row(3)],['a','b','c']),complete:true},suppliers);await settle();
 const form=h.content.querySelectorAll('form')[0],inputs=form.querySelectorAll('input');assert.ok(inputs.some(input=>input.name==='keyword'));assert.ok(!inputs.some(input=>['spd_id','name','specification'].includes(input.name)));
 const combo=inputs.find(input=>input.id==='filter-supplier'),options=h.content.querySelectorAll('div').find(el=>el.id==='supplier-options');const requests=h.requests.length;
 combo.focus();combo.value='龙飞';let stopped=false;combo.listeners.input[0]({stopPropagation(){stopped=true;}});assert.ok(stopped);assert.equal(options.children.length,3);
 options.children[1].onclick();assert.equal(h.state().draft.supplier_id,'b');assert.equal(h.state().indexes.length,1);assert.equal(combo.value,'龙飞医疗');
 combo.value='不存在';combo.listeners.input[0]({stopPropagation(){}});combo.listeners.keydown[0]({key:'Enter',preventDefault(){},stopPropagation(){}});assert.equal(h.state().draft.supplier_id,'b');combo.listeners.blur[0]();assert.equal(combo.value,'龙飞医疗');
 combo.focus();combo.value='药械';combo.listeners.input[0]({stopPropagation(){}});for(let i=0;i<2;i++)combo.listeners.keydown[0]({key:'ArrowDown',preventDefault(){},stopPropagation(){}});combo.listeners.keydown[0]({key:'Enter',preventDefault(){},stopPropagation(){}});assert.equal(h.state().draft.supplier_id,'c');
 const clear=h.content.querySelectorAll('button').find(button=>button.className==='supplier-clear');clear.onclick();assert.equal(h.state().draft.supplier_id,'');assert.equal(h.state().indexes.length,3);assert.equal(h.requests.length,requests);
});
test('table row selection, page selection and filtered-table selection stay consistent across pages',async()=>{
 const rows=Array.from({length:45},(_,i)=>row(i===44?1:i+1));rows.push(row(999,'否'));
 const h=pageHarness({...dataset(rows),complete:true});await settle();const requestCount=h.requests.length;
 const api=h.context.MaterialSelection;
 const findInput=id=>h.content.querySelectorAll('input').find(input=>input.id===id);
 const rowChecks=()=>h.content.querySelectorAll('tbody')[0].querySelectorAll('input');
 const headerCheck=()=>h.content.querySelectorAll('thead')[0].querySelectorAll('input')[0];
 const pageSize=h.content.querySelectorAll('select').find(select=>!select.name);pageSize.value='20';pageSize.onchange();
 let checks=rowChecks();checks[0].checked=true;checks[0].onchange();assert.equal(api.getSelectedRows().length,1);assert.equal(headerCheck().indeterminate,true);assert.equal(findInput('select-material-all').indeterminate,true);assert.equal(h.content.querySelectorAll('tbody')[0].children[0].className,'selected-row');
 const pageSelect=findInput('select-material-page');pageSelect.checked=true;pageSelect.onchange();assert.equal(api.getSelectedRows().length,20);assert.equal(headerCheck().checked,true);
 const next=h.content.querySelectorAll('button').find(button=>button.textContent==='下一页'),prev=h.content.querySelectorAll('button').find(button=>button.textContent==='上一页');next.onclick();assert.equal(rowChecks().length,20);assert.equal(pageSelect.checked,false);
 checks=rowChecks();checks[0].checked=true;checks[0].onchange();assert.equal(api.getSelectedRows().length,21);prev.onclick();assert.equal(pageSelect.checked,true);headerCheck().checked=false;headerCheck().onchange();assert.equal(api.getSelectedRows().length,1);next.onclick();assert.equal(rowChecks()[0].checked,true);
 const all=findInput('select-material-all');all.checked=true;all.onchange();assert.equal(api.getSelectedRows().length,45);assert.equal(api.getSelectedIDs().length,44);assert.ok(!api.getSelectedIDs().includes('999'));assert.equal(all.checked,true);
 const selected=api.getSelectedRows();assert.equal(selected[0].spd_id,'1');assert.equal(selected[0].supplier_id,'supplier-a');selected[0].row[0]='mutated';assert.equal(h.state().data.rows[0][0],'1');
 pageSize.value='100';pageSize.onchange();assert.equal(rowChecks().length,45);assert.equal(headerCheck().checked,true);checks=rowChecks();checks[0].checked=false;checks[0].onchange();assert.equal(api.getSelectedRows().length,44);assert.equal(all.indeterminate,true);
 const clear=h.content.querySelectorAll('button').find(button=>button.textContent==='清空选择');clear.onclick();assert.equal(api.getSelectedRows().length,0);assert.equal(all.indeterminate,false);assert.equal(clear.disabled,true);assert.equal(api.setSelected(45),false);assert.equal(h.requests.length,requestCount);
});
test('selection clears on filter changes, database refresh and logout',async()=>{
 const h=pageHarness({...dataset([row(1),row(2)]),complete:true});await settle();const api=h.context.MaterialSelection,form=h.content.querySelectorAll('form')[0],keyword=form.querySelectorAll('input').find(input=>input.name==='keyword');
 api.selectAll();assert.equal(api.getSelectedRows().length,2);keyword.value='1';form.listeners.input[0]();assert.equal(api.getSelectedRows().length,0);api.selectAll();assert.equal(api.getSelectedRows().length,1);
 await form.listeners.submit[0]({preventDefault(){}});assert.equal(api.getSelectedRows().length,0);api.selectAll();assert.ok(api.getSelectedRows().length>0);vm.runInContext('resetMaterials()',h.context);assert.equal(api.getSelectedRows().length,0);
});
test('department modal requires products, searches/selects departments and alerts final progress result',async()=>{
 let submission=null;
 const departments=[{id:'d1',name:'临床一科',code:'01'},{id:'d2',name:'临床二科',code:'02'},{id:'d3',name:'行政科',code:'03'}];
 const h=pageHarness({...dataset([row(1),row(1)]),complete:true},[],async(url,options)=>{
  if(url.endsWith('/departments'))return {departments};
  if(url==='/api/dept-import/jobs'){submission=JSON.parse(options.body);return {id:'job-one',status:'queued',percent:0,completed:0,total:2,eligible:1,disabled:0,stage:'准备',results:[]};}
  return {id:'job-one',status:'completed',percent:100,completed:2,total:2,eligible:1,disabled:0,missing:0,stage:'完成',results:[{name:'临床一科',status:'success',imported:1,existing:0,maintained:1,skipped:0,message:'完成'},{name:'临床二科',status:'success',imported:1,existing:0,maintained:1,skipped:0,message:'完成'}]};
 });await settle();
 const button=h.content.querySelectorAll('button').find(item=>item.textContent==='批量导入科室');assert.equal(button.disabled,true);h.context.MaterialSelection.selectAll();assert.equal(button.disabled,false);button.onclick();await settle();
 const dialog=h.content.querySelectorAll('dialog')[0];assert.ok(dialog.open);const confirm=dialog.querySelectorAll('button').find(item=>item.textContent==='确定导入');assert.equal(confirm.disabled,true);
 const presets=dialog.querySelectorAll('button').filter(item=>item.textContent.startsWith('批量选择'));assert.equal(presets.length,3);assert.ok(presets.every(item=>item.disabled));
 const search=dialog.querySelectorAll('input').find(item=>item.type!=='checkbox'),list=dialog.querySelectorAll('div').find(item=>item.className==='dept-picker-list');search.value='临床';search.listeners.input[0]();assert.equal(list.children.length,2);
 const all=dialog.querySelectorAll('input').find(item=>item.type==='checkbox');all.checked=true;all.onchange();assert.equal(confirm.disabled,true);const size=dialog.querySelectorAll('select').find(item=>item.name==='package-size');size.value='min';size.onchange();assert.equal(confirm.disabled,false);await confirm.onclick();await settle();assert.equal(submission.products.length,1);assert.deepEqual(submission.department_ids,['d1','d2']);assert.deepEqual(submission.package,{size:'min',consume_mode:10,allow_non_stock:false,overwrite:false});assert.equal(dialog.querySelectorAll('progress')[0].value,'100');assert.equal(h.alerts.length,1);assert.ok(h.alerts[0].includes('成功科室：2'));
 const close=dialog.querySelectorAll('button').find(item=>item.textContent==='关闭');assert.equal(close.disabled,false);close.onclick();assert.equal(h.context.DepartmentImport.isOpen(),false);
});

test('reload restores material filters, page size, page and selection from the same cached snapshot',async()=>{
 const browser={cookies:new Map(),session:new Map()},cached={...dataset(Array.from({length:45},(_,i)=>row(i+1))),complete:true};
 const h=pageHarness(cached,undefined,null,browser);await settle();
 const form=h.content.querySelectorAll('form')[0],keyword=form.querySelectorAll('input').find(el=>el.name==='keyword');keyword.value='导管';form.listeners.input[0]();
 const size=h.content.querySelectorAll('select').find(el=>!el.name);size.value='20';size.onchange();
 const next=h.content.querySelectorAll('button').find(el=>el.textContent==='下一页');next.onclick();
 vm.runInContext('MaterialSelection.selectPage()',h.context);
 const reopened=pageHarness(cached,undefined,null,browser);await settle();
 assert.equal(reopened.state().draft.keyword,'导管');assert.equal(reopened.state().draft.page_size,'20');assert.equal(reopened.state().page,2);
 assert.equal(reopened.state().selected.size,20);assert.equal(reopened.requests.filter(url=>url.includes('/snapshot')).length,0);
});
test('workspace restores tabs and tab bar visibility, with the overview pinned', async () => {
 const cookies=new Map();
 function workspace(){
  const elements=new Map(),document={getElementById(id){if(!elements.has(id))elements.set(id,new Element('div'));return elements.get(id);},createElement:tag=>new Element(tag),addEventListener(){},get cookie(){return [...cookies].map(([key,value])=>key+'='+value).join('; ');},set cookie(value){const entry=value.split(';')[0],separator=entry.indexOf('=');cookies.set(entry.slice(0,separator),entry.slice(separator+1));}};
     const tabbar = document.getElementById('tabbar'), toggle = document.getElementById('tabbar-toggle');
     tabbar.querySelector = () => tabbar.children.find(tab => tab.className === 'page-tab active');
     toggle.append(new Element('span'));
     const context = vm.createContext({
         document,
         Option: Element,
         MaterialData: require('../web/material-cache.js'),
         sessionStorage: {
             getItem() {
                 return null;
             }, setItem() {
             }, removeItem() {
             }
         },
         AbortController,
         setTimeout: () => 0,
         clearTimeout() {
         },
         setInterval() {
         },
         fetch: async url => ({
             ok: true,
             json: async () => url === '/api/favorites' ? ['overview'] : url === "/api/departments" ? {rows: []} : ({username: 'alice'})
         })
     });
  vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/materials-page.js'),'utf8'),context);
     for (const file of ['change-bills.js', 'departments.js']) vm.runInContext(fs.readFileSync(path.join(__dirname, '../web', file), 'utf8'), context);
  vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/app.js'),'utf8'),context);
  return context;
 }
 const first=workspace();await settle();
 vm.runInContext("openPage(2,'stop');openPage(5,'dept');closePage('overview');",first);
 assert.equal(vm.runInContext('JSON.stringify([...openTabs.keys()])',first),'["overview","stop","dept"]');
 assert.equal(vm.runInContext("$('tabbar').children[0].children.length",first),1);
 assert.notEqual(vm.runInContext("$('tabbar').children[0].children[0].draggable",first),true);
 assert.equal(vm.runInContext('favorites.ids.has("overview")',first),false);
 vm.runInContext("writePreference('tabs',{items:['stop','dept'],activeItem:'dept',activeModule:5});",first);
 const reopened=workspace();await settle();
 assert.equal(vm.runInContext('JSON.stringify([...openTabs.keys()])',reopened),'["overview","stop","dept"]');
 assert.equal(vm.runInContext('activeItem',reopened),'dept');
    const state = context => Array.from(vm.runInContext("[$('tabbar').hidden, $('tabbar-toggle').attributes.get('aria-expanded'), $('tabbar-toggle').firstElementChild.textContent]", context));
    const toggle = context => vm.runInContext("$('tabbar-toggle').listeners.click[0]()", context);
    assert.deepEqual(state(reopened), [false, 'true', '↑']);
    const activePanel = vm.runInContext("openTabs.get('dept').panel", reopened);
    toggle(reopened);
    assert.deepEqual(state(reopened), [true, 'false', '↓']);
    assert.equal(activePanel.hidden, false);
    vm.runInContext("openPage(2,'stop')", reopened);
    assert.deepEqual(state(reopened), [true, 'false', '↓']);
    const collapsed = workspace();
    await settle();
    assert.deepEqual(state(collapsed), [true, 'false', '↓']);
    assert.equal(vm.runInContext('activeItem', collapsed), 'stop');
    toggle(collapsed);
    assert.deepEqual(state(collapsed), [false, 'true', '↑']);
    vm.runInContext("closePage('dept');closePage('stop');", collapsed);
 const onlyOverview=workspace();await settle();assert.equal(vm.runInContext('openTabs.size',onlyOverview),1);assert.equal(vm.runInContext('activeItem',onlyOverview),'overview');
});
test('column sorting and visibility/order/width persist, export options are mutually exclusive',async()=>{
 const browser={cookies:new Map(),session:new Map()},cached={...dataset([row(2),row(10),row(1)]),complete:true};
 const h=pageHarness(cached,undefined,null,browser);await settle();
 const headers=h.content.querySelectorAll('th').filter(th=>th.className==='data-column');
 assert.equal(headers[0].draggable,false);
 assert.equal(headers[1].draggable,true);
 let prevented=false;
 const dragEvent={preventDefault(){prevented=true;},dataTransfer:{setData(){}}};
 headers[0].ondragstart(dragEvent);assert.equal(prevented,true);
 headers[1].ondragstart(dragEvent);
 headers[0].classList={remove(){}};
 headers[0].ondrop(dragEvent);
 assert.equal(h.state().layout.order[0],0);
 const sortButton=()=>h.content.querySelectorAll('button').find(button=>button.className==='column-sort');
 sortButton().onclick();await settle();assert.deepEqual(Array.from(h.state().indexes),[2,0,1]);
 sortButton().onclick();await settle();assert.deepEqual(Array.from(h.state().indexes),[1,0,2]);
 await h.content.querySelectorAll('button').find(button=>button.textContent==='字段设置').onclick();
 const settings=h.content.querySelectorAll('dialog')[0],list=settings.querySelectorAll('div').find(div=>div.className==='layout-list');
 assert.equal(list.children[0].querySelectorAll('button')[0].disabled,true);
 assert.equal(list.children[0].querySelectorAll('button')[1].disabled,true);
 assert.equal(list.children[1].querySelectorAll('button')[0].disabled,true);
 list.children[1].querySelectorAll('button')[1].onclick();
 let hiddenField=list.children[2];hiddenField.querySelectorAll('input')[0].checked=false;hiddenField.querySelectorAll('input')[0].onchange();
 const width=list.children[0].querySelectorAll('input')[1];width.value='250';width.onchange();
 settings.querySelectorAll('button').find(button=>button.textContent==='确定').onclick();await settle();
 assert.deepEqual(browser.layout.order.slice(0,3),[0,2,1]);assert.deepEqual(browser.layout.hidden,[1]);assert.equal(browser.layout.widths[0],250);
 const reopen=pageHarness(cached,undefined,null,browser);await settle();assert.deepEqual(Array.from(reopen.state().indexes),[1,0,2]);assert.equal(reopen.state().layout.widths[0],250);
 const openExport=()=>{reopen.content.querySelectorAll('button').find(button=>button.textContent==='导出耗材目录').onclick();return reopen.content.querySelectorAll('dialog')[0];};
 let dialog=openExport(),checks=dialog.querySelectorAll('input');assert.equal(checks[2].checked,true);
 checks[0].checked=true;checks[0].onchange();checks[1].checked=true;checks[1].onchange();assert.equal(checks[2].checked,false);assert.equal(checks[0].checked,true);
 checks[2].checked=true;checks[2].onchange();assert.equal(checks[0].checked,false);assert.equal(checks[1].checked,false);
 checks[0].checked=true;checks[0].onchange();checks[1].checked=true;checks[1].onchange();
 await dialog.querySelectorAll('button').find(button=>button.textContent==='确定').onclick();
 assert.deepEqual(reopen.exports[0].body.rows.map(row=>row[0]),['10','2','1']);assert.equal(reopen.exports[0].body.columns.includes(1),false);assert.equal(reopen.exports[0].body.columns[0],0);
 dialog=openExport();await dialog.querySelectorAll('button').find(button=>button.textContent==='确定').onclick();assert.deepEqual(reopen.exports[1].body.rows.map(row=>row[0]),['2','10','1']);assert.equal(reopen.exports[1].body.columns,undefined);
});

test('temporary and stopped status use separate code stamps, while export retains both fields',async()=>{
 const browser={cookies:new Map(),session:new Map(),layout:{order:Array.from({length:26},(_,i)=>i),hidden:[5,6],widths:{},sort:-1,direction:''}};
 const cached={...dataset([row(1,'是','是','是'),row(2,'是','否','否'),row(3,'是','否','是')]),complete:true};
 const h=pageHarness(cached,undefined,null,browser);await settle();
 const rows=h.content.querySelectorAll('tbody')[0].children;
 assert.equal(rows[0].className,'temporary-row');assert.equal(rows[1].className,'stopped-row');assert.equal(rows[2].className,'temporary-row stopped-row');
 assert.equal(rows[0].children.length,27);assert.equal(rows[2].children[3].className,'status-stamp-cell stamp-temporary');assert.equal(rows[2].children[4].className,'status-stamp-cell stamp-stopped');
 assert.equal(rows[2].children[3].children[0].textContent,cached.rows[2][1]);
 h.context.MaterialSelection.setSelected(2,true);assert.equal(rows[2].className,'temporary-row stopped-row selected-row');h.context.MaterialSelection.clear();assert.equal(rows[2].className,'temporary-row stopped-row');
 await h.content.querySelectorAll('button').find(button=>button.textContent==='字段设置').onclick();
 const settings=h.content.querySelectorAll('dialog')[0],list=settings.querySelectorAll('div').find(div=>div.className==='layout-list');
 for(const i of [5,6]){const check=list.children[i].querySelectorAll('input')[0];assert.equal(check.checked,true);assert.equal(check.disabled,true);assert.equal(list.children[i].querySelectorAll('button')[0].disabled,false);}
 settings.querySelectorAll('button').find(button=>button.textContent==='确定').onclick();await settle();
 h.content.querySelectorAll('button').find(button=>button.textContent==='导出耗材目录').onclick();
 const dialog=h.content.querySelectorAll('dialog')[0],checks=dialog.querySelectorAll('input');checks[1].checked=true;checks[1].onchange();
 await dialog.querySelectorAll('button').find(button=>button.textContent==='确定').onclick();
 assert.ok(h.exports[0].body.columns.includes(5));assert.ok(h.exports[0].body.columns.includes(6));assert.equal(h.exports[0].body.rows[2][5],'否');assert.equal(h.exports[0].body.rows[2][6],'是');
});

test('hover copy button copies the original cell value and disappears on leaving the cell',async()=>{
 const cached={...dataset([row(1,'是','否','是')]),complete:true};cached.rows[0][1]='HIS-001';cached.rows[0][2]='PLATFORM-002';
 const h=pageHarness(cached);await settle();
 const copied=[];h.context.navigator={clipboard:{writeText:async value=>copied.push(value)}};
 const cells=h.content.querySelectorAll('tbody')[0].children[0].children,his=cells[3],platform=cells[4];
 his.onmouseenter();let button=his.querySelectorAll('button')[0];assert.equal(button.textContent,'复制');
 await button.onclick({stopPropagation(){}});assert.deepEqual(copied,['HIS-001']);assert.equal(button.textContent,'已复制');
 his.onmouseleave();assert.equal(his.querySelectorAll('button').length,0);
 platform.onmouseenter();button=platform.querySelectorAll('button')[0];assert.equal(button.textContent,'复制');
 await button.onclick({stopPropagation(){}});assert.deepEqual(copied,['HIS-001','PLATFORM-002']);button.onblur();assert.equal(platform.querySelectorAll('button').length,0);
});

test('shared table keeps the first data field fixed during restore, drag and settings',async()=>{
 const h=pageHarness({...dataset([row(1)]),complete:true});await settle();
 h.context.api=async(url,options)=>options?.method==='PUT'?null:{order:['other','id','last'],widths:{id:200}};
 const grid=vm.runInContext("new LayoutTable('test',[['id','ID',150,true],['other','Other',100],['last','Last',100]])",h.context);
 await grid.ready;
 assert.deepEqual(Array.from(grid.order),['id','other','last']);
 const headers=grid.root.querySelectorAll('th').filter(th=>th.className==='data-column');
 assert.equal(headers[0].draggable,false);assert.equal(headers[1].draggable,true);
 let prevented=false;
 const event={preventDefault(){prevented=true;},dataTransfer:{setData(){}}};
 headers[0].ondragstart(event);assert.equal(prevented,true);
 headers[1].ondragstart(event);headers[0].ondrop(event);
 assert.deepEqual(Array.from(grid.order),['id','other','last']);
 grid.showSettings();
 const dialog=h.content.querySelectorAll('dialog')[0],list=dialog.querySelectorAll('div').find(div=>div.className==='layout-list');
 assert.equal(list.children[0].querySelectorAll('button')[1].disabled,true);
 assert.equal(list.children[1].querySelectorAll('button')[0].disabled,true);
 list.children[1].querySelectorAll('button')[1].onclick();
 dialog.querySelectorAll('button').find(button=>button.textContent==='确定').onclick();
 assert.deepEqual(Array.from(grid.order),['id','last','other']);
});

test('change bills use original type labels for rows and export, and codes for filtering',async()=>{
 const h=pageHarness({...dataset([row(1)]),complete:true});await settle();
 const requests=[],page=new Element('section');
 const codes=[51,'61',91,'110',118,'251',257,'268',273,65,'66',67,999];
 const names=['高值耗材','医保编码修改','包装数','院内招标时间修改','商品子类','带量采购','18类具体项','分类方式','集采项目名称','27位医保编码修改','20位医保编码修改','特殊高值标记','999'];
 h.context.api=async(path,opts)=>{
  if(path==='/api/table-layout/change-bills')return null;
  assert.equal(path,'/api/change-bills');
  requests.push(JSON.parse(opts.body).queryObject);
  return {total:codes.length,data:codes.map((maintainStatus,id)=>({id,status:30,maintainStatus}))};
 };
 h.context.renderChangeBills(page);await settle();
 assert.equal(page.querySelectorAll('span').find(s=>s.className==='error-message').textContent,'');
 const form=page.querySelectorAll('form')[0],types=form.querySelectorAll('select')[1];
 const groups=types.querySelectorAll('optgroup');
 assert.deepEqual(groups.map(g=>[g.label,g.children.length]),[['商品信息',45],['拓展字段',22]]);
 const options=groups.flatMap(g=>g.children);
 assert.equal(new Set(options.map(o=>o.value)).size,67);
 for(const option of options)assert.equal(h.context.changeBillRow({maintainStatus:option.value}).maintainStatus,option.textContent);
 assert.deepEqual(page.querySelectorAll('tbody')[0].children.map(tr=>tr.children[3].textContent),names);
 await page.querySelectorAll('button').find(b=>b.textContent==='导出').onclick();
 const {columns,rows}=h.exports.at(-1).body;
 assert.deepEqual(rows.map(r=>r[columns.indexOf('产品信息维护')]),names);
 types.value=options.find(o=>o.textContent==='分类方式').value;
 form.onsubmit({preventDefault(){}});await settle();
 assert.deepEqual(requests,[{},{maintainStatus:'268'}]);
});

test('logistics filters share the pickers and page the entire result locally without checkboxes',async()=>{
 const h=pageHarness({...dataset([row(1)]),complete:true});await settle();
 const requests=[];
 h.context.api=async(path,opts)=>{
  if(path==='/api/logistics/suppliers')return {suppliers:[{id:'c1',name:'甲公司'},{id:'c2',name:'乙公司'}]};
  if(path==='/api/dept-import/departments')return {departments:[{id:'d1',name:'一科'},{id:'d2',name:'二科'},{id:'d3',name:'门诊'}]};
     if (path === '/api/table-layout/logistics') return {sort: 'id', direction: 1, hidden: ['in_stock_kind']};
  assert.equal(path,'/api/logistics/query');
  requests.push(JSON.parse(opts.body));
  return {rows:Array.from({length:51},(_,i)=>({id:String(51-i),qty:'-2',in_price:'1.25',amount:'-2.50'}))};
 };
 const page=new Element('section');page.root=true;h.context.page=page;
 vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/logistics.js'),'utf8'),h.context);
 assert.deepEqual(Array.from(vm.runInContext('logisticsDates(new Date(2024,2,31))',h.context)),['2024-02-29','2024-03-31']);
 vm.runInContext('renderLogistics(page)',h.context);await settle();
 const form=page.querySelectorAll('form')[0],inputs=form.querySelectorAll('input');
 const search=inputs.find(v=>v.placeholder?.includes('科室'));
 search.value='科';search.listeners.input[0]();
    const all = form.querySelectorAll('fieldset')[0].querySelectorAll('input').find(v => v.type === 'checkbox');
    all.checked = true;
    all.onchange();
 const combo=inputs.find(v=>v.id==='logistics-filter-supplier');
 combo.focus();combo.value='乙';combo.listeners.input[0]({stopPropagation(){}});
 form.querySelectorAll('div').find(v=>v.id==='logistics-supplier-options').children[1].onclick();
 form.querySelectorAll('select')[0].value='2';
 await form.onsubmit({preventDefault(){}});
 assert.deepEqual(requests[0].department_ids,['d1','d2']);
 assert.equal(requests[0].supplier_id,'c2');assert.equal(requests[0].kind,'2');
 const grid=page.children[1];
 assert.equal(grid.querySelectorAll('input').length,0);
    const headers = grid.querySelectorAll('th').slice(1);
    const header = headers.map(th => th.children[0]?.textContent);
    assert.deepEqual(header.slice(0, 3), ['单号', '科室', '领用人']);
    assert.deepEqual(headers.slice(0, 3).map(th => th.style.left), ['var(--pin-1)', 'var(--pin-2)', undefined]);
 assert.deepEqual(header.slice(-3),['数量','单价','金额']);
 const rows=()=>grid.querySelectorAll('tbody')[0].children;
 assert.equal(rows().length,50);assert.equal(rows()[0].children[1].textContent,'51');
 grid.querySelectorAll('button').find(b=>b.textContent==='下一页').onclick();
 assert.equal(rows().length,1);assert.equal(rows()[0].children[1].textContent,'1');
 assert.equal(requests.length,1);
 form.querySelectorAll('button').find(b=>b.textContent==='重置').onclick();
 assert.equal(rows().length,0);
 await form.onsubmit({preventDefault(){}});
 assert.deepEqual(requests[1].department_ids,[]);assert.equal(requests[1].supplier_id,'');
});

test('financial month closes after the 10th, including year rollover',()=>{
 const context=vm.createContext({});
 vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/consumption-summary.js'),'utf8'),context);
 for(const [date,expected] of [
  [new Date(2026,0,10),['2025-11-11','2025-12-10']],
  [new Date(2026,0,11),['2025-12-11','2026-01-10']],
  [new Date(2024,2,31),['2024-02-11','2024-03-10']]
 ])assert.deepEqual([...context.previousFinancialMonth(date)],expected);
 assert.equal(context.consumptionSummaryTotals([{qty:1.2,amount:1000.1},{qty:-0.3,amount:-0.03}]),'数量合计 0.90　总金额 1,000.07 元');
});

test('Excel exports append the Shanghai date and 24-hour time before the extension', () => {
    const context = vm.createContext({});
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/workbook-export.js'), 'utf8'), context);
    const midnight = new Date('2025-12-31T16:04:05Z');
    assert.equal(context.workbookExportFilename('SPD消耗汇总表.xlsx', midnight), 'SPD消耗汇总表_20260101_000405.xlsx');
    assert.equal(context.workbookExportFilename('库存汇总_202512', midnight), '库存汇总_202512_20260101_000405.xlsx');
});

test('consumption summary uses only requested filters, remembers lock and exports product codes in order', async () => {
 const h=pageHarness();await settle();
 const page=new Element('section');page.root=true;h.context.page=page;
 const requests=[],filenames=[],create=h.context.el;
 h.context.el=(tag,...args)=>{
  const node=create(tag,...args);
  if(tag==='a')node.click=()=>filenames.push(node.download);
  return node;
 };
 h.context.api=async(url,options)=>{
  if(url==='/api/materials/suppliers')return {suppliers:[{id:'s1',name:'供方'}]};
  if(url==='/api/dept-import/departments')return {departments:[{id:'d1',name:'一科'}]};
  if(url==='/api/table-layout/consumption-summary')return null;
  assert.equal(url,'/api/reports/consumption-summary');
  requests.push(JSON.parse(options.body));
     return {
         rows: Array.from({length: 51}, (_, i) => ({
             goods_id: String(i + 1),
             price: 1.25,
             qty: 2,
             amount: 2.5,
             icd_code: '001234567890123456789012345',
             platform_code: '000123',
             his_code: '000456'
         }))
     };
 };
 for(const file of ['logistics.js','consumption-summary.js'])vm.runInContext(fs.readFileSync(path.join(__dirname,'../web',file),'utf8'),h.context);
 h.context.renderConsumptionSummary(page);await settle();
 const [form,grid]=page.children;
 const inputs=form.querySelectorAll('input'),selects=form.querySelectorAll('select');
 const lock=inputs.find(i=>i.type==='checkbox');lock.checked=true;lock.onchange();
 assert.ok(form.className.includes('filter-locked'));
 assert.ok(h.context.document.cookie.includes('spdhelper_summary_filter_locked=1'));
 assert.deepEqual(selects[0].children.map(o=>o.textContent),['全部','单元包','高值','试剂']);
 const all=inputs.filter(i=>i.type==='checkbox')[1];all.checked=true;all.onchange();
 inputs.find(i=>i.id==='summary-filter-supplier').focus();
 form.querySelectorAll('div').find(v=>v.id==='summary-supplier-options').children[1].onclick();
 inputs.find(i=>i.name==='goods').value='针';
 inputs.find(i=>i.name==='manufacturer').value='厂家';
 [selects[0].value,selects[1].value,selects[2].value]=['16','0','1'];
 form.querySelectorAll('button').find(b=>b.textContent==='上个完整财务月').onclick();
 const [start_date,end_date]=h.context.previousFinancialMonth();
 await form.onsubmit({preventDefault(){}});
 assert.deepEqual(requests,[{start_date,end_date,department_ids:['d1'],supplier_id:'s1',goods:'针',manufacturer:'厂家',pur_mode:'16',charging:'0',volume:'1'}]);
 assert.equal(grid.querySelectorAll('input').length,0);
 await grid.querySelectorAll('button').find(b=>b.textContent==='导出').onclick();
 const {columns,rows}=h.exports[0].body;
    assert.deepEqual(columns.slice(14, 19), ['注册证号', '医保编码(27位)', '省平台编码', 'HIS编码', '生产厂家']);
 assert.equal(rows.length,51);
 assert.equal(rows[50][0],'51');
 assert.deepEqual(rows[0].slice(6,9),['1.25','2','2.5']);
    assert.deepEqual(rows[0].slice(15, 18), ['001234567890123456789012345', '000123', '000456']);
 assert.match(filenames[0],/^SPD消耗汇总表_\d{8}_\d{6}\.xlsx$/);
});

test('logistics summary exports all pages in visible column order and leaves details intact',async()=>{
 const h=pageHarness();await settle();
 const base={dept_name:'一科',receiver:'申请人甲',goods_id:'001',goods_name:'纸张',goods_gg:'A4',unit:'包',kind_name:'办公',
  prov_name:'甲公司',in_price:'1.2000',qty:'0.1',amount:'0.12',in_stock_kind:'领用出库',audit_date:'2026-12-25'};
 const rows=Array.from({length:50},(_,i)=>({...base,id:String(i+1)}));
 rows.push({...base,id:'51',in_stock_kind:'退还入库',audit_date:'2026-12-26',in_price:'1.2',qty:'-0.70',amount:'-0.840000'},
  {...base,id:'52',dept_name:'二科'}, {...base,id:'53',goods_id:'002'},
  {...base,id:'54',in_price:'1.25',amount:'0.125'}, {...base,id:'55',prov_name:'乙公司'}, {...base,id:'56',receiver:'申请人乙'});
 h.context.api=async url=>{
  if(url==='/api/logistics/suppliers')return {suppliers:[]};
  if(url==='/api/dept-import/departments')return {departments:[]};
  if(url==='/api/table-layout/logistics')return {order:['amount','in_stock_kind','goods_id','qty','audit_date','dept_name'],hidden:['goods_gg','prov_name']};
  assert.equal(url,'/api/logistics/query');
  return {rows};
 };
 const filenames=[],create=h.context.el;
 h.context.el=(tag,...args)=>{
  const node=create(tag,...args);
  if(tag==='a')node.click=()=>filenames.push(node.download);
  return node;
 };
 const page=new Element('section');page.root=true;h.context.page=page;
 vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/logistics.js'),'utf8'),h.context);
 vm.runInContext('renderLogistics(page)',h.context);await settle();
 const [form,grid]=page.children;
    assert.ok(form.className.split(' ').includes('filter-panel'));
    const lock = form.children[0].querySelectorAll('input').find(input => input.type === 'checkbox');
    assert.equal(lock.checked, false);
    lock.checked = true;
    lock.onchange();
    assert.ok(form.className.split(' ').includes('filter-locked'));
    assert.match(h.context.document.cookie, /spdhelper_logistics_filter_locked=1/);
    lock.checked = false;
    lock.onchange();
    assert.ok(!form.className.split(' ').includes('filter-locked'));
 const buttons=grid.children[0].querySelectorAll('button');
 assert.deepEqual(buttons.map(b=>b.textContent),['字段设置','导出汇总','导出']);
 const [,summary,detail]=buttons;
 assert.equal(summary.disabled,true);
 await form.onsubmit({preventDefault(){}});
 grid.querySelectorAll('button').find(b=>b.textContent==='下一页').onclick();
 assert.equal(summary.disabled,false);
 const pending=summary.onclick();
 assert.ok(summary.disabled&&detail.disabled);
 await pending;
 assert.equal(h.exports[0].url,'/api/table-export');
 const {columns,rows:totals}=h.exports[0].body;
    assert.deepEqual(columns, ['科室', '领用人', '金额', '产品 ID', '数量', '产品名称', '单位', '分类', '单价']);
 assert.equal(totals.length,6);
    assert.deepEqual(totals[0], ['一科', '申请人甲', '5.16', '001', '4.3', '纸张', '包', '办公', '1.2']);
    assert.deepEqual(totals.slice(1).map(r => [r[0], r[3], r[8], r[1]]), [
  ['二科','001','1.2','申请人甲'],['一科','002','1.2','申请人甲'],['一科','001','1.25','申请人甲'],['一科','001','1.2','申请人甲'],['一科','001','1.2','申请人乙']]);
 await detail.onclick();
    assert.equal(filenames.length, 2);
    assert.match(filenames[0], /^后勤报表汇总_\d{8}_\d{6}\.xlsx$/);
    assert.match(filenames[1], /^后勤报表_\d{8}_\d{6}\.xlsx$/);
 assert.equal(h.exports[1].body.rows.length,56);
 assert.equal(h.exports[1].body.rows[55][h.exports[1].body.columns.indexOf('领用人')],'申请人乙');
    assert.deepEqual(h.exports[1].body.columns.slice(0, 8), ['单号', '类型', '科室', '领用人', '金额', '产品 ID', '数量', '出入库时间']);
    assert.deepEqual(h.exports[1].body.rows[50].slice(0, 8), ['51', '退还入库', '一科', '申请人甲', '-0.840000', '001', '-0.70', '2026-12-26']);
    const headers = grid.querySelectorAll('th').slice(1, 5);
    assert.deepEqual(headers.map(th => th.style.left), ['var(--pin-1)', 'var(--pin-2)', 'var(--pin-3)', undefined]);
 form.querySelectorAll('button').find(b=>b.textContent==='重置').onclick();
 assert.ok(summary.disabled&&detail.disabled);
});

test('logistics catalog filters supplier rows locally and submits the selected link or goods ID',async()=>{
 const h=pageHarness();await settle();
 const page=new Element('section');page.root=true;
 const common={id:'00125',name:'铅笔',spec:'HB',unit:'支',flag:'1',kinds:['child']};
 const records=[
  {...common,link_id:'a',supplier_id:'p1',supplier:'甲公司',is_default:'1',price:'1.2000'},
  {...common,link_id:'b',supplier_id:'p2',supplier:'乙公司',is_default:'0',price:'1.3000'},
  {...common,id:'003',name:'纸',spec:'A4',flag:'0',kinds:[],link_id:''}
 ];
 const writes=[];let reads=0,confirm=false;
 h.context.window={confirm:()=>confirm};
 h.context.api=async(url,opts)=>{
  if(url==='/api/table-layout/logistics-catalog')return null;
  if(url==='/api/logistics/suppliers')return {suppliers:[{id:'p2',name:'乙公司'}]};
  assert.equal(url,'/api/logistics/catalog');
  if(opts?.method==='POST'){
   const op=JSON.parse(opts.body);writes.push(op);
   if(op.action==='remove')records.splice(records.findIndex(r=>r.link_id===op.link_id),1);
   else for(const r of records)if(r.id===op.id)r.flag=op.action==='disable'?'0':'1';
   return {success:true};
  }
  reads++;
  return {rows:records,kinds:[{id:'root',name:'低值'},{id:'child',parent:'root',name:'文具'}]};
 };
 for(const script of ['logistics','logistics-catalog'])vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/'+script+'.js'),'utf8'),h.context);
 h.context.renderLogisticsCatalog(page);await settle();
 const [form,grid]=page.children,rows=()=>grid.querySelectorAll('tbody')[0].children;
 const button=(el,text)=>el.querySelectorAll('button').find(b=>b.textContent===text);
 assert.equal(rows().length,3);
 assert.equal(button(rows()[0],'编辑').disabled,false);
 assert.ok(button(rows()[2],'移除供应商').disabled);
 const stamp=rows()[0].children[4].querySelectorAll('span').find(s=>s.className.includes('table-stamp-after'));
 assert.match(decodeURIComponent(stamp.style.backgroundImage),/mask.*默认.*#25843b/);
 assert.equal(rows()[1].children[4].querySelectorAll('span').length,0);
 const [keyword,combo]=form.querySelectorAll('input'),[kind,flag]=form.querySelectorAll('select');
 for(const q of ['012','铅','hb']){keyword.value=q;keyword.oninput();assert.equal(rows().length,2);}
 keyword.value='';keyword.oninput();
 kind.value='root';kind.onchange();assert.equal(rows().length,2);
 flag.value='0';flag.onchange();assert.equal(rows().length,0);
 flag.value='1';flag.onchange();
 combo.focus();form.querySelectorAll('div').find(d=>d.id==='catalog-supplier-options').children[1].onclick();
 assert.equal(rows().length,1);assert.equal(rows()[0].children[6].textContent,'1.3000');
 assert.equal(reads,1);
 button(rows()[0],'移除供应商').onclick();assert.equal(writes.length,0);
 confirm=true;
 await button(rows()[0],'移除供应商').onclick();await settle();
 assert.deepEqual(writes,[{action:'remove',id:'00125',link_id:'b',supplier_id:'p2'}]);
 assert.equal(rows().length,0);
 button(form,'重置').onclick();assert.equal(rows().length,2);
 button(rows()[0],'停用').onclick();await settle();
 assert.deepEqual(writes[1],{action:'disable',id:'00125'});
 assert.ok(button(rows()[0],'启用'));
});

test('catalog dialog edits all quotes as a draft and saves them together',async()=>{
 const h=pageHarness();await settle();
 const page=new Element('section');page.root=true;
 const changes=[],kinds=[{id:'root',name:'低值'},{id:'leaf',name:'文具',parent:'root'}];
 let refreshed=0;
 h.context.api=async(url,opts)=>{
  if(url==='/api/logistics/suppliers')return {suppliers:[{id:'a',name:'甲公司'},{id:'c',name:'丙公司'}]};
  assert.equal(url,'/api/logistics/catalog/0001');
  if(opts?.method==='POST'){changes.push(JSON.parse(opts.body));return {success:true};}
  return {revision:'r1',kind:'leaf',name:'铅笔',spec:'HB',unit:'支',brand:'示例',remark:'旧备注',quotes:[
   {supplier_id:'a',name:'甲公司',price:'13.0000',is_default:true},
   {supplier_id:'b',name:'乙公司',price:'14.00',is_default:false}
  ]};
 };
 for(const script of ['logistics','logistics-catalog'])vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/'+script+'.js'),'utf8'),h.context);
 const open=async()=>{await h.context.openCatalogEditor(page,'0001',kinds,()=>refreshed++);await settle();};
 const button=text=>page.querySelectorAll('button').find(b=>b.textContent===text);
 const input=id=>page.querySelectorAll('input').find(i=>i.id==='catalog-edit-'+id);
 const table=()=>page.querySelectorAll('tbody')[0];
 const submit=()=>page.querySelectorAll('form')[0].onsubmit({preventDefault(){}});
 await open();
 assert.ok(input('id').readOnly);assert.equal(input('id').value,'0001');
 assert.equal(page.querySelectorAll('select')[0].value,'leaf');
 assert.equal(input('brand').value,'示例');
 button('删除').onclick();button('取消').onclick();
 assert.equal(changes.length,0);assert.equal(page.children.length,0);
 await open();assert.equal(table().children.length,2);
 input('spec').value='2B';page.querySelectorAll('textarea')[0].value='新备注';
 const price=table().querySelectorAll('input')[1];price.value='10.1234';price.oninput();
 button('设为默认').onclick();button('删除').onclick();
 const select=i=>{
  input('filter-supplier').focus();
  page.querySelectorAll('div').find(d=>d.id==='catalog-edit-supplier-options').children[i].onclick();
 };
 input('price').checkValidity=()=>true;
 select(1);input('price').value='5.20';button('添加').onclick();
 assert.equal(table().children.length,2);
 select(1);input('price').value='1';await submit();assert.equal(changes.length,0);
 select(0);await submit();
 assert.equal(refreshed,1);assert.equal(page.children.length,0);
 assert.deepEqual(changes,[{revision:'r1',kind:'leaf',name:'铅笔',spec:'2B',unit:'支',brand:'示例',remark:'新备注',quotes:[
  {supplier_id:'b',price:'10.1234',is_default:true},{supplier_id:'c',price:'5.2',is_default:false},{supplier_id:'a',price:'1',is_default:false}
 ]}]);
});

test('采购单批量关闭要求所选状态全部有效，并一次提交跨页选择', async () => {
    const h = pageHarness();
    await settle();
    const page = new Element('section');
    page.root = true;
    const supported = [20, 30, 40, 50];
    const targets = Array.from({length: 52}, (_, i) => ({billId: 'PO' + i, status: supported[i % supported.length]}));
    const records = [{billId: 'DONE', status: 60}, ...targets];
    const calls = [];
    let finish;
    h.context.api = async (url, options) => {
        if (url === '/api/purchase-orders') return records;
        if (url === '/api/purchase-orders/suppliers') return {suppliers: []};
        if (url === '/api/table-layout/purchase-orders') return null;
        if (url === '/api/purchase-orders/batch-close') {
            assert.equal(options.method, 'POST');
            assert.ok(options.timeoutMs > 5 * 60 * 1000);
            calls.push(JSON.parse(options.body));
            return new Promise(resolve => {
                finish = resolve;
            });
        }
        assert.fail(url);
    };
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/purchase-orders.js'), 'utf8'), h.context);
    h.context.renderPurchaseOrders(page);
    await settle();
    const [filters, grid] = page.children;
    const toolbar = grid.children[0];
    const batch = toolbar.children.find(button => button.textContent === '批量关闭');
    assert.equal(batch.disabled, true);
    const message = filters.querySelectorAll('span').find(node => node.attributes.get('role') === 'status');
    const selectAll = toolbar.querySelectorAll('input')[0];
    selectAll.checked = true;
    selectAll.onchange();
    batch.onclick();
    assert.equal(calls.length, 0);
    assert.equal(h.content.querySelectorAll('dialog').length, 0);
    assert.match(message.textContent, /只能对已提交、部分确认、全部确认、部分收货/);

    const firstRow = grid.querySelectorAll('tbody')[0].children[0];
    const check = firstRow.querySelectorAll('input')[0];
    check.checked = false;
    check.onchange();
    batch.onclick();
    const dialog = h.content.querySelectorAll('dialog').at(-1);
    const form = dialog.querySelectorAll('form')[0];
    const reason = form.querySelectorAll('textarea')[0];
    reason.value = '测试原因';
    const submitted = form.onsubmit({
        preventDefault() {
        }
    });
    await settle();
    assert.deepEqual(calls, [{billIds: targets.map(row => row.billId), closingReason: '测试原因'}]);
    assert.equal(dialog.open, true);
    assert.equal(reason.disabled, true);
    assert.match(form.querySelectorAll('p').find(node => node.attributes.get('role') === 'status').textContent, /正在提交/);
    finish({closedBillIds: targets.map(row => row.billId)});
    await submitted;
    assert.match(message.textContent, /已关闭 52 张采购单/);
    assert.equal(grid.querySelectorAll('td').filter(cell => cell.textContent === '已关闭').length, 49);
});

test('采购单批量关闭连接中断时提示重新查询状态', async () => {
    const context = vm.createContext({
        api: async () => {
            throw new Error('连接中断');
        }
    });
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/purchase-orders.js'), 'utf8'), context);
    const result = await context.submitPurchaseBatchClose(['PO1', 'PO2'], '');
    assert.deepEqual([...result.closedBillIds], []);
    assert.match(result.issue, /请重新查询采购单状态/);
});

test('action column width follows the widest rendered action group',()=>{
 const context=vm.createContext({el:tag=>new Element(tag)});
 vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/change-bills.js'),'utf8'),context);
 let contentWidths=[25,68,121];
 const table=new Element('table');
 table.querySelectorAll=()=>contentWidths.map(width=>({getBoundingClientRect:()=>({width})}));
 context.table=table;context.container={clientWidth:500};
 const columns=vm.runInContext('new TableColumnWidths(table,container)',context);
 columns.add(100,true);columns.addActionColumn();columns.fit();
 assert.equal(columns.actionColumn.style.width,'133px');
 assert.equal(table.style.width,'500px');
 contentWidths=[25,68];columns.fit();
 assert.equal(columns.actionColumn.style.width,'80px');
 assert.equal(table.style.width,'500px');
});

test('consumption detail keeps independent department filters, pages on server and exports the query',async()=>{
 const h=pageHarness();await settle();
 const page=new Element('section');page.root=true;
 const calls=[],filenames=[],create=h.context.el;
    const savedOrder = ['dept', 'record_no', 'patient_name', 'stock_dept', 'goods_id', 'name', 'spec', 'used_at',
        'price', 'qty', 'unit', 'amount', 'bill', 'supplier', 'manufacturer', 'second_kind', 'third_kind', 'mode',
        'charging', 'expiry', 'batch', 'certificate', 'icd_code', 'delivery', 'volume'];
 let departmentLoads=0;
 h.context.el=(tag,...args)=>{
  const node=create(tag,...args);
  if(tag==='a')node.click=()=>filenames.push(node.download);
  return node;
 };
 h.context.api=async(url,options)=>{
  if(url==='/api/materials/suppliers')return {suppliers:[]};
  if(url==='/api/dept-import/departments'){
   departmentLoads++;
   return {departments:[{id:'a',name:'一科'},{id:'b',name:'二科'}]};
  }
     if (url === '/api/table-layout/consumption-detail') return {order: savedOrder};
  assert.equal(url,'/api/reports/consumption-detail');
  calls.push(JSON.parse(options.body));
     return {
         query_id: 'q',
         total: 501,
         rows: [{goods_id: '0012', qty: 2, platform_code: '000123', his_code: '000456'}]
     };
 };
 for(const file of ['logistics.js','consumption-summary.js'])vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/'+file),'utf8'),h.context);
 h.context.renderConsumptionReport(page,true);await settle();
 const [form,grid]=page.children;
 assert.equal(departmentLoads,1);
 const inputs=form.querySelectorAll('input'),checks=inputs.filter(i=>i.type==='checkbox');
 for(const i of [0,2,6]){checks[i].checked=true;checks[i].onchange();}
 assert.ok(h.context.document.cookie.includes('spdhelper_detail_filter_locked=1'));
 const bill=inputs.find(i=>i.name==='bill');
 bill.value='A-123';
 form.querySelectorAll('button').find(b=>b.textContent==='上个完整财务月').onclick();
 await form.onsubmit({preventDefault(){}});
 const [start_date,end_date]=h.context.previousFinancialMonth();
 assert.deepEqual(calls[0],{filters:{start_date,end_date,department_ids:['b'],stock_department_ids:['a'],supplier_id:'',goods:'',manufacturer:'',pur_mode:'',charging:'',volume:'',bill:'A-123'},page:1,page_size:50});
 assert.equal(grid.querySelectorAll('input').length,0);
 bill.value='draft';
 const size=grid.querySelectorAll('select')[0];
 assert.equal(size.children.at(-1).value,'500');
 size.value='500';size.onchange();await settle();
 grid.querySelectorAll('button').find(b=>b.textContent==='下一页').onclick();await settle();
 assert.deepEqual(calls.slice(1),[{query_id:'q',page:1,page_size:500},{query_id:'q',page:2,page_size:500}]);
 assert.equal(grid.querySelectorAll('td')[0].textContent,'501');
 await grid.querySelectorAll('button').find(b=>b.textContent==='导出').onclick();
 const {url,body}=h.exports[0];
 assert.equal(url,'/api/reports/consumption-detail/export');
 assert.deepEqual(Object.keys(body),['query_id','fields']);
 assert.equal(body.query_id,'q');
 assert.deepEqual(body.fields,['dept','record_no','patient_name','stock_dept','goods_id','name','spec','used_at',
  'price','qty','unit','amount','bill','supplier','manufacturer','second_kind','third_kind','mode',
     'charging', 'expiry', 'batch', 'certificate', 'icd_code', 'platform_code', 'his_code', 'delivery', 'volume']);
 for(const tag of ['th','td']){
  const cells=grid.querySelectorAll(tag);
  for(let i=1;i<=4;i++)assert.equal(cells[i].style.left,'var(--pin-'+i+')');
  assert.equal(cells[5].style.left,undefined);
 }
 assert.equal(grid.querySelectorAll('td')[5].textContent,'0012');
    const codesAt = body.fields.indexOf('platform_code') + 1;
    assert.deepEqual(grid.querySelectorAll('td').slice(codesAt, codesAt + 2).map(td => td.textContent), ['000123', '000456']);
 assert.match(filenames[0],/^SPD消耗明细表_\d{8}_\d{6}\.xlsx$/);
 form.querySelectorAll('button').find(b=>b.textContent==='重置').onclick();
 assert.equal(bill.value,'');
 assert.equal(grid.querySelectorAll('td').length,0);
});

test('stock reports share filters and export all grouped rows in the requested column order',async()=>{
 const h=pageHarness();await settle();
 const calls=[];
 h.context.api=async(url,options)=>{
  if(url==='/api/materials/suppliers')return {suppliers:[]};
  if(url==='/api/dept-import/departments')return {departments:[{id:'a',name:'一科'}]};
  if(url.startsWith('/api/table-layout/stock-'))return null;
  calls.push({url,body:JSON.parse(options.body)});
  return {query_id:'stock-query',total:501,rows:[{bill:'A',goods_id:'0012',qty:'2.00',epc:'E01，E02'}]};
 };
 for(const file of ['logistics.js','consumption-summary.js'])vm.runInContext(fs.readFileSync(path.join(__dirname,'../web/'+file),'utf8'),h.context);
 for(const direction of ['in','out']){
  const page=new Element('section');page.root=true;
  h.context.renderStockReport(page,direction);await settle();
  const [form,grid]=page.children;
  form.querySelectorAll('input').find(i=>i.name==='goods').value='针';
  await form.onsubmit({preventDefault(){}});
  const request=calls.at(-1);
  assert.equal(request.url,'/api/reports/stock/'+direction);
  assert.equal(request.body.filters.goods,'针');
  assert.deepEqual(Object.keys(request.body.filters).sort(),['department_ids','end_date','goods','manufacturer','start_date','supplier_id']);
  assert.equal(grid.querySelectorAll('input').length,0);
  const titles=grid.querySelectorAll('th').map(th=>th.children[0]?.textContent||th.textContent);
  const expected=['序号','单号','类型','记账时间',direction==='in'?'入库科室':'出库科室'];
  if(direction==='out')expected.push('目标科室');
  expected.push('耗材ID','名称','规格','厂家','供应商','物资类型','数量','唯一码','单价','单位','总金额','制单人','审核人','状态','批号','效期','注册证号','医保编码');
  assert.deepEqual(titles,expected);
  grid.querySelectorAll('button').find(b=>b.textContent==='下一页').onclick();await settle();
  assert.equal(calls.at(-1).body.page,2);
  assert.equal(grid.querySelectorAll('td')[0].textContent,'51');
  await grid.querySelectorAll('button').find(b=>b.textContent==='导出').onclick();
  assert.equal(h.exports.at(-1).url,'/api/reports/stock/'+direction+'/export');
  assert.deepEqual(h.exports.at(-1).body,{query_id:'stock-query'});
 }
});

test('后勤导入保留 Excel 行号、文本规格和零价格，只提供末级分类', () => {
    const XLSX = require('../web/xlsx.full.min.js');
    const context = vm.createContext({XLSX});
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/logistics-catalog.js'), 'utf8'), context);
    const parse = header => {
        const book = XLSX.utils.book_new();
        XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet([header, [], [' 纸 ', '001', '', '包', '纸张', '甲', 0]]), '物资');
        return context.catalogImportRows(XLSX.write(book, {type: 'array', bookType: 'xlsx'}));
    };
    const rows = parse(['名称*', '规格*', '厂家', '单位*', '分类*', '默认供应商*', '价格*']);
    assert.equal(rows[0].line, 3);
    assert.deepEqual([...rows[0].values], ['纸', '001', '', '包', '纸张', '甲', '0']);
    assert.throws(() => parse(['错误表头']), /表头/);
    const leaves = context.catalogLeaves([{id: 'p', name: '办公'}, {id: 'k', name: '纸张', parent: 'p'}]);
    assert.equal(leaves.length, 1);
    assert.equal(leaves[0].label, '办公 / 纸张');
});

test('在途单仅提交勾选行的完整物资 ID，处理后刷新并清空选择', async () => {
    const h = pageHarness({...dataset([row(1)]), complete: true});
    await settle();
    const item = {billId: 'A', explain: '请购在途', hosGoodsId: 'h00a2|hosGood-00123'};
    const sent = [];
    let reads = 0;
    h.context.api = async (path, opts) => {
        if (path === '/api/table-layout/change-transit') return null;
        if (path === '/api/change-bills/C/transit') return ++reads === 1 ? [item, {...item, billId: 'B'}] : [];
        assert.equal(path, '/api/change-bills/C/transit-close');
        sent.push(JSON.parse(opts.body));
        return [{...item, status: '成功', message: '请购明细已关闭'}];
    };
    await h.context.showChangeBill({id: 'C'}, {transit: true});
    const dialog = h.content.querySelectorAll('dialog').at(-1);
    const buttons = dialog.querySelectorAll('button');
    const button = buttons.find(b => b.textContent === '关闭在途单');
    assert.equal(buttons[buttons.indexOf(button) + 1].textContent, '字段设置');
    assert.equal(button.disabled, true);
    const first = dialog.querySelectorAll('tbody')[0].children[0];
    assert.ok(first.querySelectorAll('td').some(td => td.textContent === '00123'));
    const check = first.querySelectorAll('input')[0];
    check.checked = true;
    check.onchange();
    assert.equal(button.disabled, false);
    await button.onclick();
    assert.deepEqual(sent, [{rows: [item]}]);
    assert.equal(reads, 2);
    assert.equal(button.disabled, true);
    assert.match(dialog.querySelectorAll('summary')[0].textContent, /成功 1/);
});

test('用户角色表固定字段，本地翻页并导出选中用户或全部筛选结果', async () => {
    const h = pageHarness();
    await settle();
    const page = new Element('section');
    page.root = true;
    const requests = [], downloads = [];
    const rows = Array.from({length: 51}, (_, i) => ({
        id: 'u' + i, userCode: String(i).padStart(4, '0'), ename: '用户' + i,
        orgName: '示例科室', departmentId: 'd1', roleIds: i % 2 === 0 ? ['r1'] : []
    }));
    h.context.api = async (url, options) => {
        requests.push(url);
        if (url === '/api/user-roles') {
            return {
                departmentId: 'd1',
                departments: [{id: 'd1', ename: '示例科室'}],
                roles: [{id: 'r1', cname: '角色一'}]
            };
        }
        assert.equal(url, '/api/user-roles/users');
        assert.deepEqual(JSON.parse(options.body), {departmentIds: ['d1'], includeInactive: false});
        return rows;
    };
    h.context.XLSX = {
        ...xlsx, writeFile(book, filename) {
            const file = xlsx.write(book, {type: 'buffer', bookType: 'xlsx'});
            const saved = xlsx.read(file, {type: 'buffer'});
            downloads.push({filename, rows: xlsx.utils.sheet_to_json(saved.Sheets['用户角色管理'], {header: 1})});
        }
    };
    h.context.userRolePage = page;
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/permissions.js'), 'utf8'), h.context);
    vm.runInContext('renderUserRoles(userRolePage)', h.context);
    await settle();
    const button = title => page.querySelectorAll('button').find(el => el.textContent === title);
    assert.equal(button('示例科室').popoverTargetElement.popover, 'auto');
    const headers = page.querySelectorAll('th').filter(el => el.className === 'data-column');
    assert.deepEqual(headers.map(el => el.style.left), ['var(--pin-2)', 'var(--pin-3)', 'var(--pin-4)', undefined]);
    assert.ok(headers.every(el => !el.draggable && !el.children[0].onclick));
    assert.equal(button('字段设置'), undefined);
    const tableRows = () => page.querySelectorAll('tbody')[0].children;
    assert.equal(tableRows().length, 50);
    await button('导出').onclick();
    assert.match(downloads[0].filename, /^用户角色管理_51条_\d{8}_\d{6}\.xlsx$/);
    assert.deepEqual(downloads[0].rows[0], ['序号', '用户编码', '用户名称', '科室名称', '角色一']);
    assert.deepEqual(downloads[0].rows[1], [1, '0000', '用户0', '示例科室', '是']);
    assert.equal(downloads[0].rows[2][4], '否');
    const selection = title => page.querySelectorAll('label')
        .find(label => label.children[1]?.textContent === title).children[0];
    const pageSelect = selection('全选本页');
    const allSelect = selection('全选全部');
    pageSelect.checked = true;
    pageSelect.onchange();
    assert.equal(allSelect.indeterminate, true);
    allSelect.checked = true;
    allSelect.onchange();
    assert.equal(allSelect.checked, true);
    assert.equal(allSelect.indeterminate, false);
    assert.equal(button('批量设置角色').disabled, false);
    button('下一页').onclick();
    assert.equal(tableRows()[0].querySelectorAll('input')[0].checked, true);
    assert.equal(pageSelect.checked, true);
    await button('导出选中内容').onclick();
    assert.deepEqual(downloads.pop().rows, downloads[0].rows);
    allSelect.checked = false;
    allSelect.onchange();
    assert.equal(button('批量设置角色').disabled, true);
    button('首页').onclick();
    const selectFirst = () => {
        const checkbox = tableRows()[0].querySelectorAll('input')[0];
        checkbox.checked = true;
        checkbox.onchange();
    };
    selectFirst();
    button('下一页').onclick();
    assert.equal(tableRows().length, 1);
    selectFirst();
    const search = page.querySelectorAll('input').find(el => el.placeholder === '搜索用户名称、编码或科室');
    search.value = '无匹配';
    search.oninput();
    assert.equal(allSelect.disabled, true);
    await button('导出选中内容').onclick();
    assert.deepEqual(downloads[1].rows.slice(1).map(row => row[1]), ['0000', '0050']);
    button('清空选择').onclick();
    assert.equal(button('导出').disabled, true);
    search.value = '用户50';
    search.oninput();
    allSelect.checked = true;
    allSelect.onchange();
    await button('导出选中内容').onclick();
    assert.deepEqual(downloads.pop().rows.slice(1), [[1, '0050', '用户50', '示例科室', '是']]);
    allSelect.checked = false;
    allSelect.onchange();
    await button('导出').onclick();
    assert.deepEqual(downloads[2].rows.slice(1), [[1, '0050', '用户50', '示例科室', '是']]);
    assert.deepEqual(requests, ['/api/user-roles', '/api/user-roles/users']);
});

test('科室管理全量展示，新增和编辑弹窗保存后刷新', async () => {
    const h = pageHarness();
    await settle();
    const page = new Element('section');
    page.root = true;
    const rows = Array.from({length: 80}, (_, i) => ({
        id: 'd' + i,
        name: '科室' + i,
        kind: i ? '0' : '4',
        address: '一楼',
        erp: '001',
        remark: '',
        version: 2
    }));
    let reads = 0;
    const writes = [];
    h.context.api = async (url, options) => {
        if (url === '/api/table-layout/dept') return null;
        assert.equal(url, '/api/departments');
        if (options?.method === 'POST') {
            writes.push(JSON.parse(options.body));
            return {warning: ''};
        }
        reads++;
        return {rows};
    };
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/departments.js'), 'utf8'), h.context);
    h.context.renderDepartments(page);
    await settle();
    const grid = page.children[0], body = grid.querySelectorAll('tbody')[0];
    assert.equal(body.children.length, 80);
    assert.equal(body.querySelectorAll('input').length, 0);
    assert.equal(grid.querySelectorAll('select').length, 0);
    assert.equal(body.children[0].children[4].textContent, '医技科室');
    assert.equal(body.children[1].children[4].textContent, '临床科室');
    const add = grid.children[0].children[0];
    assert.equal(add.textContent, '新增');
    add.onclick();
    const form = page.querySelectorAll('form')[0];
    form.querySelectorAll('input')[0].value = '新科室';
    await form.onsubmit({
        preventDefault() {
        }
    });
    assert.deepEqual(writes[0], {name: '新科室', address: '', kind: '0', erp: '', remark: ''});
    grid.querySelectorAll('tbody')[0].querySelectorAll('button')[0].onclick();
    const edit = page.querySelectorAll('form').at(-1);
    assert.equal(edit.querySelectorAll('input')[0].readOnly, true);
    const kind = edit.querySelectorAll('select')[0];
    assert.deepEqual(kind.children.map(option => [option.value, option.textContent]), [
        ['0', '临床科室'], ['1', '设备科'], ['2', '供应室'],
        ['3', '检验科'], ['4', '医技科室'], ['5', '行政科室']
    ]);
    assert.equal(kind.value, '4');
    kind.value = '5';
    edit.querySelectorAll('input').at(-1).value = '修改';
    await edit.onsubmit({
        preventDefault() {
        }
    });
    assert.deepEqual(writes[1], {...rows[0], kind: '5', remark: '修改'});
    assert.equal(reads, 3);
});

test('科室人员管理按科室、姓名和账号组合筛选，仅确认后重置当前行的密码', async () => {
    const h = pageHarness();
    await settle();
    const page = new Element('section');
    page.root = true;
    const rows = Array.from({length: 52}, (_, i) => ({
        userId: 'u' + i,
        userCode: 'test' + i,
        ename: '人员' + i,
        managedDepartments: '一科、二科',
        orgId: i < 50 ? 'a' : i === 50 ? 'b' : 'c',
        orgName: i < 50 ? '一科' : i === 50 ? '二科' : '三科',
        job: '护士'
    }));
    let reads = 0, confirmed = false;
    const writes = [];
    h.context.window = {
        confirm: message => {
            assert.match(message, /人员50（test50）/);
            return confirmed;
        }
    };
    h.context.api = async (url, options) => {
        if (url === '/api/table-layout/dept-staff') return null;
        if (url === '/api/department-staff') {
            reads++;
            return {rows};
        }
        assert.equal(url, '/api/department-staff/reset-password');
        assert.equal(options.method, 'POST');
        writes.push(JSON.parse(options.body));
        return {password: 'mock-password'};
    };
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/departments.js'), 'utf8'), h.context);
    h.context.renderDepartmentStaff(page);
    await settle();
    const grid = page.children[0], body = () => grid.querySelectorAll('tbody')[0];
    const add = grid.children[0].children[0];
    assert.equal(add.textContent, '新增');
    assert.equal(add.disabled, true);
    assert.equal(body().children.length, 50);
    assert.ok(body().querySelectorAll('td').some(cell => cell.textContent === '一科、二科'));
    assert.equal(body().querySelectorAll('input').length, 0);
    grid.querySelectorAll('button').find(b => b.textContent === '下一页').onclick();
    assert.equal(body().children.length, 2);
    const [toolbar] = grid.children;
    const toggle = toolbar.querySelectorAll('button').find(b => b.id === 'staff-department');
    const popup = toolbar.querySelectorAll('div').find(node => node.className === 'dept-picker-popup');
    const list = popup.querySelectorAll('div').find(node => node.className === 'dept-picker-list');
    const [search] = popup.querySelectorAll('input');
    assert.equal(popup.hidden, true);
    toggle.onclick();
    assert.equal(popup.hidden, false);

    function chooseDepartment(query) {
        search.value = query;
        search.listeners.input[0]();
        const matches = list.querySelectorAll('input');
        assert.equal(matches.length, 1);
        matches[0].checked = true;
        matches[0].onchange();
    }

    chooseDepartment('一科');
    assert.equal(body().children.length, 50);
    chooseDepartment('b');
    assert.equal(toggle.textContent, '已选 2 个科室');
    assert.equal(body().children.length, 50);
    grid.querySelectorAll('button').find(b => b.textContent === '下一页').onclick();
    assert.deepEqual(body().children.map(row => row.children[1].textContent), ['test50']);
    const name = toolbar.querySelectorAll('input').find(input => input.name === 'ename');
    const account = toolbar.querySelectorAll('input').find(input => input.name === 'userCode');

    function searchStaff(input, query) {
        input.value = query;
        input.listeners.input[0]();
    }

    const accounts = () => body().children.map(row => row.children[1].textContent);
    searchStaff(name, '  员5  ');
    assert.deepEqual(accounts(), ['test5', 'test50']);
    searchStaff(account, ' EST50 ');
    assert.deepEqual(accounts(), ['test50']);
    searchStaff(name, '员4');
    assert.equal(body().querySelectorAll('button').length, 0);
    searchStaff(name, '');
    assert.deepEqual(accounts(), ['test50']);
    assert.equal(reads, 1);
    rows.splice(0, 50);
    await toolbar.querySelectorAll('button').find(b => b.textContent === '刷新').onclick();
    assert.equal(toggle.textContent, '二科');
    assert.equal(body().children.length, 1);
    popup.querySelectorAll('button').find(b => b.textContent === '清空').onclick();
    assert.equal(toggle.textContent, '全部科室（可多选）');
    assert.deepEqual(accounts(), ['test50']);
    searchStaff(account, '');
    assert.equal(body().children.length, 2);
    chooseDepartment('二科');
    const [edit, reset] = body().querySelectorAll('button');
    assert.equal(edit.textContent, '编辑');
    assert.equal(edit.disabled, false);
    assert.equal(reset.textContent, '重置密码');
    await reset.onclick();
    assert.equal(writes.length, 0);
    confirmed = true;
    await reset.onclick();
    assert.deepEqual(writes, [{userId: 'u50', userCode: 'test50', orgId: 'b'}]);
    assert.match(h.alerts.at(-1), /新密码为：mock-password/);
});

test('科室人员新增与编辑共用表单，编辑锁定账号并提交原账号', async () => {
    const h = pageHarness();
    await settle();
    const page = new Element('section'), writes = [];
    page.root = true;
    const row = {userId: 'u1', userCode: 'staff1', ename: '甲', orgId: 'd1', orgName: '一科'};
    h.context.api = async (url, options) => {
        if (options?.method === 'POST') {
            assert.equal(url, '/api/department-staff');
            writes.push(JSON.parse(options.body));
            return {warning: ''};
        }
        if (url === '/api/table-layout/dept-staff') return null;
        if (url === '/api/department-staff') return {rows: [row], canAdd: true};
        if (url.startsWith('/api/department-staff/addresses?')) {
            return {options: [{id: 'a1', address: '一号楼'}], selected: url.includes('userId=u1') ? 'a1' : ''};
        }
        assert.ok(url.startsWith('/api/department-staff/form?'));
        return {
            form: url.includes('userId=u1') ? {...row, branchId: 'b1', status: '1'} : {status: '1'},
            branches: [{id: 'b1', name: '主院区', departments: [{id: 'd1', name: '一科'}]}],
            canTransfer: true,
            minCodeLength: 6
        };
    };
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/departments.js'), 'utf8'), h.context);
    h.context.renderDepartmentStaff(page);
    await settle();
    const add = page.querySelectorAll('button').find(button => button.textContent === '新增');
    assert.equal(add.disabled, false);
    const currentForm = () => page.querySelectorAll('form').at(-1);
    const field = key => [...currentForm().querySelectorAll('input'), ...currentForm().querySelectorAll('select')].find(input => input.name === key);
    const submit = () => currentForm().onsubmit({
        preventDefault() {
        }
    });
    add.onclick();
    await settle();
    assert.equal(field('userCode').readOnly, false);
    field('userCode').value = 'new001';
    const department = currentForm().querySelectorAll('input').find(input => input.id === 'staff-edit-orgId');
    department.value = '一科';
    department.oninput();
    currentForm().querySelectorAll('button').find(button => button.attributes.get('role') === 'option').onclick();
    await settle();
    field('userAddress').value = 'a1';
    await submit();
    assert.equal(writes[0].userId, undefined);
    assert.equal(writes[0].userCode, 'new001');
    assert.equal(writes[0].branchId, 'b1');
    assert.equal(writes[0].orgId, 'd1');
    assert.equal(writes[0].userAddress, 'a1');
    page.querySelectorAll('button').find(button => button.textContent === '编辑').onclick();
    await settle();
    assert.equal(field('userCode').readOnly, true);
    assert.equal(field('userCode').value, 'staff1');
    field('userCode').value = 'altered';
    field('ename').value = '甲改';
    await submit();
    assert.equal(writes[1].userId, 'u1');
    assert.equal(writes[1].sourceOrgId, 'd1');
    assert.equal(writes[1].userCode, 'staff1');
    assert.equal(writes[1].ename, '甲改');
    assert.equal(writes[1].userAddress, undefined);
});

test('二级库存默认查询SPD运营中心，清空科室后可跨页全选并导出', async () => {
    const h = pageHarness();
    await settle();
    const page = new Element('section'), requests = [];
    page.root = true;
    const stock = Array.from({length: 52}, (_, index) => ({
        goods_id: String(index + 1),
        department: 'SPD运营中心',
        qty: '2.00',
        price: index === 1 ? 1.125 : 1.25,
        amount: index === 0 ? 2.125 : 2.5,
        icd_code: '001234567890123456789012345',
        in_time: '2026-12-29 14:03:21'
    }));
    Object.assign(stock[0], {qty: '0.1', supplier: '甲供应商', batch: 'B1', unique_code: 'C1'});
    Object.assign(stock[51], {goods_id: '1', qty: '0.2', supplier: '乙供应商', batch: 'B2', unique_code: 'C2'});
    h.context.api = async url => {
        if (url === '/api/table-layout/secondary-stock') return {order: ['goods_id', 'name', 'spec', 'maker', 'qty', 'batch']};
        if (url === '/api/secondary-stock/options') return {
            departments: [{id: 'center', name: 'SPD运营中心'}], default_dept_id: 'center', suppliers: []
        };
        const [path, params] = url.split('?');
        assert.equal(path, '/api/secondary-stock');
        requests.push(Object.fromEntries(new URLSearchParams(params)));
        return {rows: stock};
    };
    let exported;
    h.context.XLSX = {
        utils: {
            book_new: () => ({}),
            aoa_to_sheet: rows => rows,
            book_append_sheet: (book, sheet) => book.rows = sheet
        },
        writeFile: (book, filename) => {
            exported = {rows: book.rows, filename};
        }
    };
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/secondary-stock.js'), 'utf8'), h.context);
    h.context.renderSecondaryStock(page);
    await settle();
    assert.deepEqual(requests, [{
        dept_id: 'center',
        keyword: '',
        mode: '',
        temporary: '',
        supplier_id: '',
        maker: '',
        certificate: '',
        unique_code: ''
    }]);
    const form = page.querySelectorAll('form')[0];
    const button = label => page.querySelectorAll('button').find(control => control.textContent === label);
    const dept = form.querySelectorAll('input').find(input => input.id === 'secondary-stock-dept');
    assert.equal(dept.value, 'SPD运营中心');
    const mode = form.querySelectorAll('select')[0];
    assert.deepEqual(mode.children.map(option => option.textContent), ['全部', '高值', '低值']);
    dept.onclick();
    form.querySelectorAll('button').find(control => control.children[0]?.textContent === '全部科室').onclick();
    mode.value = '20';
    form.onsubmit({
        preventDefault() {
        }
    });
    await settle();
    assert.equal(requests[1].dept_id, '');
    assert.equal(requests[1].mode, '20');
    const body = () => page.querySelectorAll('tbody')[0];
    const headers = page.querySelectorAll('th').filter(th => th.className === 'data-column').map(th => th.children[0].textContent);
    assert.equal(headers[headers.indexOf('库存数量') - 1], '库存科室');
    assert.equal(headers[headers.indexOf('有效期') + 1], '入库时间');
    assert.equal(body().children.length, 50);
    const selectAll = page.querySelectorAll('input').find(input => input.className === 'selection-checkbox');
    selectAll.checked = true;
    selectAll.onchange();
    button('下一页').onclick();
    assert.equal(requests.length, 2);
    assert.equal(body().children.length, 2);
    assert.equal(body().children[0].children[0].textContent, '51');
    assert.equal(body().querySelectorAll('input')[0].checked, true);
    const inventoryButton = button('盘点表导出');
    const exportButton = button('导出选中内容');
    const sumButton = button('库存求和导出');
    assert.equal(sumButton.parent.children.indexOf(sumButton), inventoryButton.parent.children.indexOf(inventoryButton) + 1);
    assert.equal(exportButton.parent.children.indexOf(exportButton), sumButton.parent.children.indexOf(sumButton) + 1);
    let inventoryRequest;
    let inventoryFilename;
    const create = h.context.el;
    h.context.el = (...args) => {
        const node = create(...args);
        if (args[0] === 'a') node.click = () => inventoryFilename = node.download;
        return node;
    };
    h.context.fetch = async url => {
        inventoryRequest = url;
        return {ok: true, blob: async () => ({})};
    };
    mode.value = '10';
    await inventoryButton.onclick();
    const [inventoryPath, inventoryParams] = inventoryRequest.split('?');
    assert.equal(inventoryPath, '/api/secondary-stock/inventory');
    assert.deepEqual(Object.fromEntries(new URLSearchParams(inventoryParams)), requests[1]);
    assert.match(inventoryFilename, /^二级库存盘点表_\d{8}_\d{6}\.xlsx$/);
    await button('导出选中内容').onclick();
    assert.match(exported.filename, /^二级库存管理_\d{8}_\d{6}\.xlsx$/);
    assert.equal(exported.rows.length, 53);
    assert.equal(exported.rows[0].length, 23);
    assert.deepEqual(Array.from(exported.rows[0].slice(5, 7)), ['库存科室', '库存数量']);
    assert.equal(exported.rows[52][0], 52);
    assert.equal(exported.rows[52][5], 'SPD运营中心');
    const sheet = xlsx.utils.aoa_to_sheet(exported.rows);
    assert.equal(sheet.J53.t, 'n');
    assert.equal(sheet.J53.v, 1.25);
    assert.equal(sheet.K53.t, 'n');
    assert.equal(sheet.K53.v, 2.5);
    assert.equal(exported.rows[52][13], '2026-12-29 14:03:21');
    assert.equal(exported.rows[52][17], '001234567890123456789012345');
    await sumButton.onclick();
    const summaryRows = exported.rows;
    assert.match(exported.filename, /^二级库存求和_\d{8}_\d{6}\.xlsx$/);
    assert.equal(summaryRows.length, 52);
    for (const label of ['批号', '高值唯一码', '生产日期', '有效期', '入库时间']) {
        assert.equal(summaryRows[0].includes(label), false);
    }
    const summaryValue = (rows, label) => rows[1][rows[0].indexOf(label)];
    assert.equal(summaryValue(summaryRows, '物资ID'), '1');
    assert.equal(summaryValue(summaryRows, '库存数量'), 0.3);
    assert.equal(summaryValue(summaryRows, '总金额'), 4.625);
    assert.equal(summaryValue(summaryRows, '供应商'), '甲供应商、乙供应商');
    const lastRowCheckbox = body().children[1].querySelectorAll('input')[0];
    lastRowCheckbox.checked = false;
    lastRowCheckbox.onchange();
    await sumButton.onclick();
    assert.equal(summaryValue(exported.rows, '库存数量'), 0.1);
    assert.equal(summaryValue(exported.rows, '总金额'), 2.125);
    button('清空选择').onclick();
    await sumButton.onclick();
    assert.equal(summaryValue(exported.rows, '库存数量'), 0.3);
    await button('导出').onclick();
    assert.match(exported.filename, /^二级库存管理_\d{8}_\d{6}\.xlsx$/);
    assert.equal(exported.rows.length, 53);
    button('首页').onclick();
    button('价格').onclick();
    assert.equal(body().children[0].children[2].textContent, '2');
    button('总金额').onclick();
    assert.equal(body().children[0].children[2].textContent, '1');
    button('重置').onclick();
    await settle();
    assert.deepEqual(requests[2], requests[0]);
});

test('三级库库存查询将旧布局的库存数量移到名称左侧，并保留后续调整', async () => {
    const h = pageHarness();
    await settle();
    let saved = {
        order: ['department', 'goods_id', 'his', 'name', 'spec', 'qty'],
        hidden: ['maker'],
        widths: {qty: 160}
    };
    h.context.api = async (url, options) => {
        if (url === '/api/level-stock') return {
            rows: [
                {dept_id: 'd1', department: '一科', goods_id: '101', charging: '是'},
                {dept_id: 'd1', department: '一科', goods_id: '102', charging: '否'}
            ]
        };
        assert.equal(url, '/api/table-layout/level-stock');
        if (options?.method === 'PUT') saved = JSON.parse(options.body);
        return saved;
    };
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/level-stock.js'), 'utf8'), h.context);
    const open = async () => {
        const page = new Element('section');
        page.root = true;
        h.context.renderLevelStock(page);
        await settle();
        const charging = page.querySelectorAll('select').find(control => control.id === 'level-stock-charging');
        const goodsID = () => page.querySelectorAll('tbody')[0].children[0].children[2].textContent;
        assert.equal(charging.value, '是');
        assert.equal(goodsID(), '101');
        charging.value = '否';
        charging.onchange();
        assert.equal(goodsID(), '102');
        page.querySelectorAll('button').find(control => control.textContent === '重置').onclick();
        assert.equal(charging.value, '是');
        assert.equal(goodsID(), '101');
        return page.querySelectorAll('th').filter(th => th.className === 'data-column');
    };
    const names = headers => headers.map(th => th.children[0].textContent);
    const headers = await open();
    assert.deepEqual(names(headers).slice(3, 6), ['库存数量', '名称', '规格']);
    assert.ok(!names(headers).includes('厂家'));
    const event = {
        preventDefault() {
        }, dataTransfer: {
            setData() {
            }
        }
    };
    headers[3].ondragstart(event);
    headers[5].ondrop(event);
    await settle();
    assert.equal(saved.widths.qty, 160);
    assert.deepEqual(names(await open()).slice(3, 6), ['名称', '规格', '库存数量']);
});

test('三级库平账按科室查询，翻页保留调整和选中记录', async () => {
    const h = pageHarness();
    await settle();
    const page = new Element('section'), requests = [];
    page.root = true;
    const stock = Array.from({length: 25}, (_, i) => ({
        id: 'L' + (i + 1), deptName: '二科', goodsId: 'goods-123', qty: '5.00', version: '0'
    }));
    h.context.api = async (url, options) => {
        if (url === '/api/table-layout/level-adjust') return null;
        if (url === '/api/departments') return {
            rows: [
                {id: 'd1', name: '一科'}, {id: 'd2', name: '二科', erp: 'ERP-02'}
            ]
        };
        assert.equal(url, '/api/level-adjust/query');
        const query = JSON.parse(options.body);
        requests.push(query);
        return {rows: query.dept === 'd2' ? stock : [], orgId: 'd1', orgName: '一科', cross: true};
    };
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/level-adjust.js'), 'utf8'), h.context);
    h.context.renderLevelAdjust(page);
    await settle();
    const input = id => page.querySelectorAll('input').find(control => control.id === id);
    const button = label => page.querySelectorAll('button').find(control => control.textContent === label);
    const dept = input('level-adjust-dept');
    assert.equal(dept.value, '一科');
    dept.value = '不存在';
    dept.oninput();
    dept.onblur();
    assert.equal(dept.value, '一科');
    dept.value = 'erp-02';
    dept.oninput();
    for (const key of ['ArrowDown', 'Enter']) dept.onkeydown({
        key, preventDefault() {
        }, stopPropagation() {
        }
    });
    assert.equal(dept.value, '二科');
    input('level-adjust-keyword').value = '123';
    const charging = page.querySelectorAll('select').find(control => control.id === 'level-adjust-charging');
    assert.equal(charging.value, '1');
    charging.value = '0';
    page.querySelectorAll('form')[0].onsubmit({
        preventDefault() {
        }
    });
    await settle();
    assert.deepEqual(requests, [
        {dept: '', keyword: '', zero: '', charging: '1'},
        {dept: 'd2', keyword: '123', zero: '', charging: '0'}
    ]);
    assert.equal(button('导出'), undefined);
    assert.equal(page.querySelectorAll('input').some(control => control.type === 'date'), false);
    const selectPage = page.querySelectorAll('input').find(control => control.className === 'selection-checkbox');
    selectPage.checked = true;
    selectPage.onchange();
    const actual = () => page.querySelectorAll('input').find(control => control.attributes.get('aria-label') === '实际库存数 L1');
    actual().value = '1';
    actual().oninput();
    button('下一页').onclick();
    assert.equal(selectPage.checked, false);
    assert.equal(button('生成平库单').disabled, false);
    assert.equal(actual(), undefined);
    button('上一页').onclick();
    assert.equal(actual().value, '1');
    assert.equal(selectPage.checked, true);
    assert.equal(requests.length, 2);
    h.context.confirm = () => true;
    button('重置').onclick();
    await settle();
    assert.equal(charging.value, '1');
    assert.deepEqual(requests[2], {dept: 'd1', keyword: '', zero: '', charging: '1'});
});

test('定时任务自动保存，连续编辑按顺序提交，各项任务独立处理', async () => {
    const h = pageHarness();
    await settle();
    const page = new Element('section'), writes = [], timers = new Map();
    let timerID = 0, finishSnapshot, failSnapshot = false;
    let confirmed = false;
    const runs = [];
    h.context.confirm = () => confirmed;
    h.context.setTimeout = callback => {
        timers.set(++timerID, callback);
        return timerID;
    };
    h.context.clearTimeout = id => timers.delete(id);
    h.context.api = async (url, options) => {
        if (url.endsWith('/run')) {
            assert.equal(options.method, 'POST');
            runs.push(url);
            return {message: '已提交'};
        }
        if (url === '/api/scheduled-tasks') return [
            {id: 'material-snapshot', title: '耗材全量更新', enabled: true, interval_minutes: 30, next_run: new Date()},
            {
                id: 'branch-import',
                title: '院区产品一键导入',
                enabled: false,
                interval_minutes: 30,
                notify_enabled: true,
                notify_level: 'passive'
            },
            {
                id: 'adjustment-failure',
                title: '调价单失败告警',
                enabled: true,
                interval_minutes: 1,
                notify_enabled: true,
                notify_level: 'active',
                next_run: new Date()
            },
            {
                id: 'software-update',
                title: '软件自动更新',
                enabled: false,
                daily_time: '03:00'
            }
        ];
        const settings = JSON.parse(options.body);
        writes.push([url, options.method, settings]);
        if (settings.interval_minutes === 45 && url.endsWith('/material-snapshot')) {
            await new Promise(resolve => finishSnapshot = resolve);
        }
        if (failSnapshot && url.endsWith('/material-snapshot')) throw new Error('保存失败');
        return {...settings, next_run: '2027-01-01T04:20:00+08:00'};
    };
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/scheduled-tasks.js'), 'utf8'), h.context);
    h.context.renderScheduledTasks(page);
    await settle();
    const [refresh] = page.querySelectorAll('button');
    const [snapshot, branch, alert, software] = page.querySelectorAll('form');
    assert.equal(refresh.parent.querySelectorAll('button').length, 1);
    assert.equal(page.querySelectorAll('button').length, 5);
    const [runSnapshot, runBranch, runAlert] = [snapshot, branch, alert].map(card => {
        const [run] = card.querySelectorAll('button');
        assert.equal(run.textContent, '立即执行');
        assert.equal(run.type, 'button');
        assert.equal(run.parent.parent.className, 'panel-heading');
        return run;
    });
    assert.equal(runBranch.disabled, true);
    await runBranch.onclick();
    assert.deepEqual(runs, []);
    const [interval, enabled, account, branchNotify] = branch.querySelectorAll('input');
    const [branchLevel] = branch.querySelectorAll('select');
    assert.equal(interval.parent.parent.parent.className, 'panel-heading');
    assert.equal(enabled.parent.tagName, 'label');
    assert.equal(enabled.parent.textContent, '启用');
    assert.equal(enabled.parent.parent, runBranch.parent);
    assert.equal(account.parent.parent.className, 'schedule-body');
    assert.equal(branchNotify.checked, true);
    assert.equal(branchLevel.value, 'passive');
    assert.equal(branchLevel.disabled, false);
    interval.valueAsNumber = 30;
    enabled.checked = true;
    await enabled.onchange();
    assert.ok(account.required);
    assert.equal(writes.length, 0);

    const [minutes, active, notify] = snapshot.querySelectorAll('input');
    const [level] = snapshot.querySelectorAll('select');
    assert.equal(notify.type, 'checkbox');
    assert.equal(notify.parent.parent.parent.className, 'schedule-body');
    assert.equal(level.parent.parent.parent.className, 'schedule-body');
    assert.equal(level.disabled, true);
    assert.equal(level.value, 'active');
    assert.deepEqual(level.querySelectorAll('option').map(option => option.value), ['passive', 'active', 'timeSensitive', 'critical']);
    minutes.valueAsNumber = 0;
    await minutes.onchange();
    assert.equal(writes.length, 0);
    active.checked = false;
    minutes.valueAsNumber = 45;
    const firstSave = active.onchange();
    assert.ok(refresh.disabled);
    assert.ok(runSnapshot.disabled);
    await runSnapshot.onclick();
    await runAlert.onclick();
    assert.deepEqual(runs, ['/api/scheduled-tasks/adjustment-failure/run']);
    assert.equal(writes.length, 1);

    minutes.valueAsNumber = 5;
    minutes.oninput();
    minutes.valueAsNumber = 50;
    minutes.oninput();
    assert.equal(timers.size, 1);
    await [...timers.values()][0]();
    assert.equal(writes.length, 1);

    account.value = ' worker ';
    interval.valueAsNumber = 15;
    account.oninput();
    await [...timers.values()][0]();
    assert.ok(refresh.disabled);
    assert.equal(writes.length, 2);

    finishSnapshot();
    await firstSave;
    assert.equal(refresh.disabled, false);
    assert.deepEqual(writes, [
        ['/api/scheduled-tasks/material-snapshot', 'PUT', {
            enabled: false,
            interval_minutes: 45,
            notify_enabled: false,
            notify_level: 'active'
        }],
        ['/api/scheduled-tasks/branch-import', 'PUT', {
            enabled: true,
            interval_minutes: 15,
            username: 'worker',
            notify_enabled: true,
            notify_level: 'passive'
        }],
        ['/api/scheduled-tasks/material-snapshot', 'PUT', {
            enabled: false,
            interval_minutes: 50,
            notify_enabled: false,
            notify_level: 'active'
        }]
    ]);

    const message = snapshot.querySelectorAll('span').find(node => node.className === 'schedule-note');
    failSnapshot = true;
    active.checked = true;
    await active.onchange();
    assert.equal(message.textContent, '保存失败');
    assert.equal(refresh.disabled, false);
    failSnapshot = false;
    minutes.valueAsNumber = 60;
    await minutes.onchange();
    assert.equal(message.textContent, '已保存');
    assert.deepEqual(writes.at(-1)[2], {
        enabled: true,
        interval_minutes: 60,
        notify_enabled: false,
        notify_level: 'active'
    });

    notify.checked = true;
    await notify.onchange();
    assert.equal(level.disabled, false);
    assert.deepEqual(writes.at(-1)[2], {
        enabled: true,
        interval_minutes: 60,
        notify_enabled: true,
        notify_level: 'active'
    });
    level.value = 'critical';
    await level.onchange();
    assert.deepEqual(writes.at(-1)[2], {
        enabled: true,
        interval_minutes: 60,
        notify_enabled: true,
        notify_level: 'critical'
    });
    notify.checked = false;
    await notify.onchange();
    assert.equal(level.disabled, true);
    assert.deepEqual(writes.at(-1)[2], {
        enabled: true,
        interval_minutes: 60,
        notify_enabled: false,
        notify_level: 'critical'
    });
    assert.equal(alert.querySelectorAll('input').length, 0);
    const [priority] = alert.querySelectorAll('select');
    assert.equal(priority.disabled, false);
    priority.value = 'timeSensitive';
    await priority.onchange();
    assert.deepEqual(writes.at(-1), ['/api/scheduled-tasks/adjustment-failure', 'PUT', {notify_level: 'timeSensitive'}]);
    await runBranch.onclick();
    assert.equal(runs.length, 1);
    confirmed = true;
    const execution = runBranch.onclick();
    assert.ok(runBranch.disabled);
    assert.equal(runSnapshot.disabled, false);
    await runBranch.onclick();
    await runSnapshot.onclick();
    await execution;
    assert.deepEqual(runs, [
        '/api/scheduled-tasks/adjustment-failure/run',
        '/api/scheduled-tasks/branch-import/run',
        '/api/scheduled-tasks/material-snapshot/run'
    ]);
    assert.equal(runBranch.disabled, false);
    assert.equal(message.textContent, '已提交');

    const [daily, updateEnabled] = software.querySelectorAll('input');
    assert.equal(daily.type, 'time');
    assert.equal(daily.parent.textContent, '每日执行时间');
    assert.match(software.querySelectorAll('p')[0].textContent, /每天在所选时间/);
    assert.equal(daily.value, '03:00');
    assert.equal(software.querySelectorAll('select').length, 0);
    daily.value = '04:20';
    daily.validity = {valid: true};
    await daily.onchange();
    updateEnabled.checked = true;
    await updateEnabled.onchange();
    assert.deepEqual(writes.slice(-2), [
        ['/api/scheduled-tasks/software-update', 'PUT', {enabled: false, daily_time: '04:20'}],
        ['/api/scheduled-tasks/software-update', 'PUT', {enabled: true, daily_time: '04:20'}]
    ]);
    assert.ok(software.querySelectorAll('span').some(node => node.textContent.includes('2027-01-01 04:20:00')));
});

test('配置中的开机自启动可独立启用和关闭', async () => {
    const h = pageHarness(), operations = [];
    await settle();
    h.context.api = async (url, options) => {
        assert.equal(url, '/api/settings/autostart');
        if (!options) return {supported: true, enabled: false, method: 'Windows 计划任务'};
        assert.equal(options.method, 'PUT');
        const {enabled} = JSON.parse(options.body);
        operations.push(enabled);
        return {supported: true, enabled, method: 'Windows 计划任务'};
    };
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/config-form.js'), 'utf8'), h.context);
    const startup = h.context.createAutostartSettings();
    await startup.load();
    const [toggle] = startup.section.querySelectorAll('button');
    assert.equal(toggle.textContent, '启用开机自启动');
    await toggle.onclick();
    assert.equal(toggle.textContent, '取消开机自启动');
    await toggle.onclick();
    assert.equal(toggle.textContent, '启用开机自启动');
    assert.deepEqual(operations, [true, false]);
});

test('SPC 导入识别 Excel 物资 ID 并逐行显示两个接口结果', async () => {
    const h = pageHarness();
    const content = new Element('section');
    const {context} = h;
    const ids = ['2', 'h00a2|hosGood-3', '999'];
    const rows = [
        {id: ids[0], hisCode: '000012', spc101: '待执行', spc102: '待执行'},
        {id: ids[1], spc101: '待执行', spc102: '缺少 HIS 编码'},
        {id: ids[2], spc101: '未找到物资', spc102: '未找到物资'}
    ];
    context.XLSX = xlsx;
    context.TextDecoderStream = TextDecoderStream;
    context.confirm = () => true;
    context.renderTabs = () => {
    };
    context.api = async (url, options) => {
        assert.equal(url, '/api/spc-retry/preview');
        assert.deepEqual(JSON.parse(options.body), {ids});
        return rows;
    };
    context.fetch = async (url, options) => {
        assert.equal(url, '/api/spc-retry/run');
        assert.deepEqual(JSON.parse(options.body), {ids: ids.slice(0, 2)});
        assert.equal(content.getAttribute('aria-busy'), 'true');
        const results = [
            {...rows[0], spc101: '成功', spc102: '失败 · -1 编码无效'},
            {...rows[1], spc101: '成功'}
        ];
        const ndjson = results.map(row => JSON.stringify(row) + '\n').join('');
        return new Response(new ReadableStream({
            start(controller) {
                const bytes = new TextEncoder().encode(ndjson);
                controller.enqueue(bytes.slice(0, 23));
                controller.enqueue(bytes.slice(23));
                controller.close();
            }
        }));
    };
    vm.runInContext(fs.readFileSync(path.join(__dirname, '../web/spc-retry.js'), 'utf8'), context);
    context.renderSPCRetry(content);
    const [file] = content.querySelectorAll('input').filter(input => input.type === 'file');
    const run = content.querySelectorAll('button').find(button => button.textContent === '执行');
    file.files = [{
        arrayBuffer: async () => matchWorkbook('xlsx', [
            ['耗材导出清单'], ['备注', '物资ID'], ['', 2], ['', 'h00a2|hosGood-3'], ['', '999']
        ])
    }];
    await file.onchange();
    assert.equal(run.disabled, false);
    await run.onclick();
    assert.equal(run.disabled, true);
    assert.equal(rows[0].spc101, '成功');
    assert.equal(rows[0].spc102, '失败 · -1 编码无效');
    assert.equal(rows[1].spc102, '缺少 HIS 编码');
    assert.equal(rows[2].spc101, '未找到物资');
    assert.equal(content.getAttribute('aria-busy'), null);
});
