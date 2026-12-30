'use strict';
const $ = id => document.getElementById(id);
const modules = [
  { name: '工作台', groups: [{ name: '工作空间', items: [['overview', '工作台概览', '查看工作台和收藏夹'], ['spd-intranet', 'SPD内网', '打开 SPD 内网工作平台'], ['spd-supplier', 'SPD供应商', '打开 SPD 供应商平台']] }] },
  { name: '物资管理', groups: [
          {
              name: '医疗耗材',
              items: [['goods', '耗材维护', '按耗材资料与业务状态组合筛选，支持导出全部查询结果。'], ['change-bills', '产品变更单管理', '查询和处理产品变更单'], ['change-details', '产品变更明细', '按产品和生效时间查询、导出变更明细']]
          },
          {
            name: '库存管理', items: [
              ['secondary-stock', '二级库存管理', '查询和导出二级库存明细'],
                  ['level-stock', '三级库库存查询', '按科室和物资 ID 汇总三级库库存数量'],
                  ['level-adjust', '三级库平账', '核对三级库实际库存并生成平库单']
              ]
          },
    { name: '后勤物资', items: [['logistics-catalog', '后勤物资目录', '查询与维护后勤物资资料'], ['logistics-suppliers', '后勤供应商管理', '查询与维护后勤供应商资料']] }
  ] },
  { name: '采购管理', groups: [{ name: '采购业务', items: [['purchase-orders', '采购单管理', '查询采购单及明细'], ['stop', '批量停采', '批量提交停采变更'], ['transit', '关闭在途采购单', '采购单、科室申购单查询与关闭', '/spdHERPService/order/purchase/getPurchase/{bill_id} · /spdHERPService/order/purchase/closePurchaseList · /spdHERPService/applyMgr/deptBuySub/listVo/']] }] },
  { name: '高值管理', groups: [{ name: '追溯与消耗', items: [['epc', 'EPC 追溯', 'EPC 流转追溯查询', 'GET /spdHERPService/stockPile/epcTracability'], ['exception', '高值异常查询', '高值柜异常领用查询与 EPC 追溯'], ['consume', '批量补消耗', '高值耗材补消耗', 'POST /spdHERPService/stockMgr/uniqueConsume/sickerBillingQuery · POST /spdHERPService/stockMgr/uniqueConsume/saveSickerBilling']] }, { name: '价表管理', items: [['price', 'EPC 价表激活', 'EPC 关联产品查询及 HIS 价表操作']] }] },
  { name: '报表中心', groups: [{ name: '消耗报表', items: [['summary', '消耗查询汇总表', '按科室和产品汇总消耗数量与金额'], ['consumption-detail', '消耗查询明细表', '按计费科室、产品查看消耗明细']] }, { name: '耗材入出库报表', items: [['stock-in', '入库明细表', '按记账时间查询耗材入库'], ['stock-out', '出库明细表', '按记账时间查询耗材出库']] }, { name: '专项报表', items: [['logistics', '后勤报表', '查询中心库后勤物资出入库流水'], ['stock-classification', '物资入库分类汇总三', '按结算月份和供应商汇总物资分类金额']] }] },
    {
        name: '系统工具',
        groups: [{
            name: '基础工具',
            items: [['dept', '科室管理', '查询、新增和编辑科室资料'], ['dept-staff', '科室人员管理', '按科室查询人员、重置密码'], ['scheduled-tasks', '定时任务', '管理耗材全量更新、院区一键导入和软件自动更新'], ['rfid', 'RFID 与二维码', '瑞华 RFID 打印、唯一码二维码']]
        }, {
            name: '权限管理',
            items: [['user-roles', '用户角色管理', '按科室查询用户并批量分配或回收角色'], ['role-permissions', '角色权限分配', '维护角色及其菜单与功能权限']]
        }, {
            name: '接口协同',
            items: [['spc', 'SPC 接口重推', 'SPC101 / SPC102 批量重推'], ['his', 'HIS 价表维护', '价表启停、调价及高值标识维护'], ['soap', 'SPD / HRP 接口', '查询与调用 SPD 和 HRP 接口']]
        }]
    }
];
const overviewId = 'overview';
let activeModule = 0, activeItem = overviewId, currentUser = null, checking = false;
const openTabs = new Map();
const pageDirectory = new Map(modules.flatMap((module, moduleIndex) => module.groups.flatMap(group =>
    group.items.map(item => [item[0], {item, moduleIndex, path: [module.name, group.name, item[1]].join(' / ')}])
)));
let favorites = null;
async function api(path, options = {}) {
  const { timeoutMs = 380000, ...request } = options;
  const controller = new AbortController(); const timeout = setTimeout(() => controller.abort(), timeoutMs);
  try { const res = await fetch(path, { credentials: 'same-origin', ...request, signal: controller.signal, headers: { 'Content-Type': 'application/json', ...request.headers } }); let data; try { data = await res.json(); } catch { data = { message: '服务器响应异常，请稍后重试' }; } if (!res.ok) throw Object.assign(new Error(data.message || '请求失败'), { status: res.status }); return data; }
  catch (e) { if (e.status) throw e; throw new Error('连接服务失败，请检查网络后重试'); } finally { clearTimeout(timeout); }
}
function show(id) {
  if (id !== 'shell') $('config-dialog')?.close();
  for (const name of ['loading', 'connection', 'login', 'shell']) $(name).hidden = name !== id;
}
function showCurrentUser(user) {
  const version = user.app_version || '';
  $('app-version').textContent = version && user.app_release_date ? `${version} (${user.app_release_date})` : version;
  $('check-update').hidden = $('edit-config').hidden = user.can_manage_application !== true;
  if (user.spd_storage_key) sessionStorage.setItem('spdhelper-spd-storage-key', user.spd_storage_key);
  $('current-user').textContent = (user.display_name || user.username) + (user.origin_org_name ? `（${user.origin_org_name}）` : '');
}
function showLogin(message = '') { const storageKey = currentUser?.spd_storage_key || sessionStorage.getItem("spdhelper-spd-storage-key"); if (storageKey) localStorage.removeItem(storageKey); sessionStorage.removeItem("spdhelper-spd-storage-key"); currentUser = null; favorites = null; resetMaterials(); openTabs.clear(); $('page-content').replaceChildren(); activeModule = 0; activeItem = overviewId; $('password').value = ''; $('login-error').textContent = message; $('login-error').hidden = !message; show('login'); $('username').focus(); }
async function restore(initial = true) {
  if (checking) return; checking = true;
  try { const user = await api('/api/auth/me'); currentUser = user; showCurrentUser(user); $('session-warning').hidden = true; show('shell'); if (initial) restoreTabs(); }
  catch (e) { if (e.status === 401) showLogin(); else if (currentUser) { $('session-warning').textContent = e.message; $('session-warning').hidden = false; } else { $('connection-message').textContent = e.message; show('connection'); } }
  finally { checking = false; }
}
$('login-form').addEventListener('submit', async e => {
  e.preventDefault(); const button = $('login-button'); button.disabled = true; button.setAttribute('aria-busy', 'true'); button.textContent = '正在登录…'; $('login-error').hidden = true;
  try { currentUser = await api('/api/auth/login', { method: 'POST', body: JSON.stringify({ username: $('username').value, password: $('password').value }) }); $('password').value = ''; showCurrentUser(currentUser); $('session-warning').hidden = true; show('shell'); restoreTabs(); }
  catch (e) { $('login-error').textContent = e.message; $('login-error').hidden = false; $('password').value = ''; $('password').focus(); }
  finally { button.disabled = false; button.setAttribute('aria-busy', 'false'); button.textContent = '登录'; }
});
async function logout() { try { await api('/api/auth/logout', { method: 'POST', body: '{}' }); showLogin(); } catch (e) { if (currentUser) { $('session-warning').textContent = e.message; $('session-warning').hidden = false; } else { $('connection-message').textContent = e.message; } } }
$('logout').addEventListener('click', logout); $('return-login').addEventListener('click', logout); $('retry').addEventListener('click', () => { show('loading'); restore(); });
function el(tag, cls, text) { const n = document.createElement(tag); if (cls) n.className = cls; if (text !== undefined) n.textContent = text; return n; }

function canOpenPage(id) {
    return pageDirectory.has(id) && (id !== 'scheduled-tasks' || currentUser?.can_manage_application === true);
}
function openPage(moduleIndex, itemId = modules[moduleIndex].groups[0].items[0][0]) {
  activeModule = moduleIndex;
  activeItem = itemId;
  render();
}
function closePage(itemId) {
    if (itemId === overviewId || openTabs.get(itemId)?.panel.getAttribute('aria-busy') === 'true') return;
  const tabs = [...openTabs.values()];
  const index = tabs.findIndex(tab => tab.item[0] === itemId);
  if (index === -1) return;
  tabs[index].panel.remove();
  openTabs.delete(itemId);
  if (activeItem === itemId) {
    const next = tabs[index + 1] || tabs[index - 1];
    activeItem = next ? next.item[0] : null;
    if (next) activeModule = next.moduleIndex;
  }
  render();
}

function setTabbarCollapsed(collapsed) {
    const toggle = $('tabbar-toggle');
    const label = collapsed ? '展开标签栏' : '收起标签栏';
    $('tabbar').hidden = collapsed;
    toggle.setAttribute('aria-expanded', String(!collapsed));
    toggle.setAttribute('aria-label', label);
    toggle.title = label;
    toggle.firstElementChild.textContent = collapsed ? '↓' : '↑';
}

$('tabbar-toggle').addEventListener('click', () => {
    const bar = $('tabbar');
    setTabbarCollapsed(!bar.hidden);
    if (!bar.hidden) bar.querySelector('.page-tab.active')?.scrollIntoView({block: 'nearest', inline: 'nearest'});
    saveTabs();
});
function renderTabs() {
  const bar = $('tabbar');
  bar.replaceChildren();
  let draggedTab = null;
  let dropMarker = null;
  let activeTab = null;
  function clearDropMarker() {
    dropMarker?.classList.remove('tab-drop-before', 'tab-drop-after');
    dropMarker = null;
  }
  function findDropPosition(clientX) {
    const tabs = [...bar.children].slice(1).filter(tab => tab !== draggedTab);
    const before = tabs.find(tab => {
      const rect = tab.getBoundingClientRect();
      return clientX < rect.left + rect.width / 2;
    });
    return { before: before || null, marker: before || tabs.at(-1) };
  }
  bar.ondragover = e => {
    if (!draggedTab) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    clearDropMarker();
    const { before, marker } = findDropPosition(e.clientX);
    dropMarker = marker;
    dropMarker?.classList.add(before ? 'tab-drop-before' : 'tab-drop-after');
  };
  bar.ondragleave = e => {
    if (!bar.contains(e.relatedTarget)) clearDropMarker();
  };
  bar.ondrop = e => {
    if (!draggedTab) return;
    e.preventDefault();
    const { before } = findDropPosition(e.clientX);
    const movedTab = draggedTab;
    draggedTab = null;
    movedTab.classList.remove('tab-dragging');
    clearDropMarker();
    if (movedTab.nextElementSibling === before) return;
    bar.insertBefore(movedTab, before);
    const tabs = [...bar.children].map(tab => {
      const id = tab.getAttribute('data-item-id');
      return [id, openTabs.get(id)];
    });
    openTabs.clear();
    for (const [id, tab] of tabs) openTabs.set(id, tab);
    saveTabs();
  };
  for (const page of openTabs.values()) {
    const { item, moduleIndex, panel } = page;
    const active = item[0] === activeItem;
    const tab = el('div', 'page-tab' + (active ? ' active' : ''));
    tab.setAttribute('data-item-id', item[0]);
    const label = el('button', 'tab-label', item[1]);
    label.type = 'button';
    label.setAttribute('aria-controls', panel.id);
    if (active) label.setAttribute('aria-current', 'page');
    label.onclick = () => openPage(moduleIndex, item[0]);
    tab.append(label);
    bar.append(tab);
    panel.hidden = !active;
    if (active) activeTab = tab;
    if (item[0] === overviewId) continue;

    label.draggable = true;
    label.ondragstart = e => {
      draggedTab = tab;
      e.dataTransfer.effectAllowed = 'move';
      e.dataTransfer.setData('text/plain', item[0]);
      const rect = tab.getBoundingClientRect();
      e.dataTransfer.setDragImage(tab, e.clientX - rect.left, e.clientY - rect.top);
      tab.classList.add('tab-dragging');
    };
    label.ondragend = () => {
      draggedTab = null;
      tab.classList.remove('tab-dragging');
      clearDropMarker();
    };
    const star = el('button', 'tab-favorite');
    star.type = 'button';
    star.setAttribute('aria-label', '收藏 ' + item[1]);
    updateFavoriteButton(star, item);
    star.onclick = () => setFavorite(item[0], !favorites?.ids.has(item[0]));
    page.favoriteButton = star;
    const close = el('button', 'tab-close', '×');
    close.type = 'button';
    close.title = '关闭 ' + item[1];
    close.setAttribute('aria-label', close.title);
      close.disabled = page.panel.getAttribute('aria-busy') === 'true';
    close.onclick = () => closePage(item[0]);
    tab.append(star, close);
  }
    if (!bar.hidden) activeTab?.scrollIntoView({block: 'nearest', inline: 'nearest'});
}
function render() {
  const mod = modules[activeModule]; $('top-nav').replaceChildren();
  modules.forEach((m, i) => { const b = el('button', i === activeModule ? 'active' : '', m.name); b.type = 'button'; if (i === activeModule) b.setAttribute('aria-current', 'page'); b.onclick = () => openPage(i); $('top-nav').append(b); });
  $('section-title').textContent = mod.name; $('side-nav').replaceChildren();
  let selected = null;
    mod.groups.forEach(group => {
        const details = el('details');
        details.open = true;
        details.append(el('summary', '', group.name));
        group.items.forEach(item => {
            if (!canOpenPage(item[0])) return;
            if (item[0] === activeItem) selected = item;
            const b = el('button', item[0] === activeItem ? 'active' : '', item[1]);
            b.type = 'button';
            if (item[0] === activeItem) b.setAttribute('aria-current', 'page');
            b.onclick = () => openPage(activeModule, item[0]);
            details.append(b);
        });
        $('side-nav').append(details);
    });
    $('breadcrumb').textContent = selected ? pageDirectory.get(activeItem).path : mod.name;
  if (selected) ensureTab(activeModule, selected);
  renderTabs();
  saveTabs();
}
function saveTabs() {
    writePreference('tabs', {items: [...openTabs.keys()], activeItem, activeModule, collapsed: $('tabbar').hidden});
}
function ensureTab(moduleIndex, item) {
  if (openTabs.has(item[0])) return;
  const panel = el('section', 'tab-page');
  panel.id = 'page-' + item[0];
  panel.hidden = item[0] !== activeItem;
  panel.setAttribute('aria-label', item[1]);
  openTabs.set(item[0], { item, moduleIndex, panel });
  $('page-content').append(panel);
  renderPage(panel, item);
}
function restoreTabs() {
  favorites = { ids: new Set(), pending: new Set(), ready: false, loading: false, sorting: false, error: '' };
  loadFavorites();
  const saved = readPreference('tabs');
    setTabbarCollapsed(saved?.collapsed === true);
  const storedIds = Array.isArray(saved?.items) ? saved.items : [];
    const tabs = [...new Set([overviewId, ...storedIds])].filter(canOpenPage);
  activeItem = tabs.includes(saved?.activeItem) ? saved.activeItem : overviewId;
  activeModule = pageDirectory.get(activeItem).moduleIndex;
  for (const id of tabs) { const { item, moduleIndex } = pageDirectory.get(id); ensureTab(moduleIndex, item); }
  render();
}
async function loadFavorites() {
  const state = favorites;
  if (!state || state.loading) return;
  state.loading = true;
  state.error = '';
  refreshFavorites();
  try {
    const ids = await api('/api/favorites');
    if (state !== favorites) return;
      state.ids = new Set(ids.filter(id => id !== overviewId && canOpenPage(id)));
    state.ready = true;
  } catch (error) {
    if (state !== favorites) return;
    if (error.status === 401) { showLogin(error.message); return; }
    state.error = error.message;
    showFavoriteError(error.message);
  } finally {
    state.loading = false;
    if (state === favorites) refreshFavorites();
  }
}
async function setFavorite(id, saved) {
  const state = favorites;
  if (id === overviewId || !state?.ready || state.sorting || state.pending.has(id)) return;
  state.pending.add(id);
  refreshFavorites();
  try {
    await api('/api/favorites/' + encodeURIComponent(id), { method: saved ? 'PUT' : 'DELETE' });
    if (state !== favorites) return;
    if (saved) state.ids.add(id);
    else state.ids.delete(id);
  } catch (error) {
    if (state !== favorites) return;
    if (error.status === 401) showLogin(error.message);
    else showFavoriteError(error.message);
  } finally {
    state.pending.delete(id);
    if (state === favorites) refreshFavorites();
  }
}
async function moveFavorite(id, target, after) {
  const state = favorites;
  if (!state?.ready || state.sorting || state.pending.size || !state.ids.has(id) || !state.ids.has(target) || id === target) return;
  const previous = state.ids;
  const previousOrder = [...previous];
  const order = previousOrder.filter(item => item !== id);
  order.splice(order.indexOf(target) + Number(after), 0, id);
  if (order.every((item, index) => item === previousOrder[index])) return;
  state.ids = new Set(order);
  state.sorting = true;
  refreshFavorites();
  try {
    await api('/api/favorites', { method: 'PUT', body: JSON.stringify(order) });
  } catch (error) {
    if (state !== favorites) return;
    state.ids = previous;
    if (error.status === 401) showLogin(error.message);
    else showFavoriteError(error.message);
  } finally {
    state.sorting = false;
    if (state === favorites) refreshFavorites();
  }
}
function showFavoriteError(message) {
  const warning = $('session-warning');
  warning.textContent = message;
  warning.hidden = false;
}
function updateFavoriteButton(button, item) {
  const saved = favorites?.ids.has(item[0]) ?? false;
  button.textContent = saved ? '★' : '☆';
  button.title = (saved ? '取消收藏 ' : '收藏 ') + item[1];
  button.setAttribute('aria-pressed', String(saved));
  button.disabled = !favorites?.ready || favorites.sorting || favorites.pending.has(item[0]);
}
function refreshFavorites() {
  for (const { item, favoriteButton } of openTabs.values()) {
    if (favoriteButton) updateFavoriteButton(favoriteButton, item);
  }
  const list = $('favorite-list');
  if (list) renderFavorites(list);
}
function renderFavorites(list) {
  list.replaceChildren();
  if (favorites?.error) {
    const retry = el('button', 'secondary', '重试');
    retry.type = 'button';
    retry.onclick = loadFavorites;
    list.append(el('p', 'error-message', favorites.error), retry);
    return;
  }
  if (!favorites?.ready || favorites.ids.size === 0) {
    list.append(el('p', 'muted', favorites?.ready ? '点击标签页上的 ☆ 收藏功能。' : '正在读取收藏夹…'));
    return;
  }
  let draggedId = null;
  const canDrag = favorites.ids.size > 1 && !favorites.sorting && !favorites.pending.size;
  for (const id of favorites.ids) {
    const { item, path, moduleIndex } = pageDirectory.get(id);
    const card = el('div', 'favorite-card');
    const open = el('button', 'favorite-open');
    open.type = 'button';
    open.append(el('strong', 'favorite-title', item[1]), el('span', 'favorite-path', path), el('span', 'favorite-description', item[2]));
    open.onclick = () => openPage(moduleIndex, id);
    if (canDrag) {
      open.draggable = true;
      open.ondragstart = e => {
        draggedId = id;
        e.dataTransfer.effectAllowed = 'move';
        e.dataTransfer.setData('text/plain', id);
        const rect = card.getBoundingClientRect();
        e.dataTransfer.setDragImage(card, e.clientX - rect.left, e.clientY - rect.top);
        card.classList.add('favorite-dragging');
      };
      open.ondragend = () => {
        draggedId = null;
        card.classList.remove('favorite-dragging');
        for (const child of list.children) child.removeAttribute('data-drop-side');
      };
      const dropAfter = e => {
        const rect = card.getBoundingClientRect();
        return e.clientX >= rect.left + rect.width / 2;
      };
      card.ondragover = e => {
        if (!draggedId || draggedId === id) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        card.setAttribute('data-drop-side', dropAfter(e) ? 'after' : 'before');
      };
      card.ondragleave = e => {
        if (!card.contains(e.relatedTarget)) card.removeAttribute('data-drop-side');
      };
      card.ondrop = e => {
        if (!draggedId || draggedId === id) return;
        e.preventDefault();
        card.removeAttribute('data-drop-side');
        moveFavorite(draggedId, id, dropAfter(e));
      };
    }
    const remove = el('button', 'favorite-remove');
    remove.type = 'button';
    remove.setAttribute('aria-label', '取消收藏 ' + item[1]);
    updateFavoriteButton(remove, item);
    remove.onclick = () => setFavorite(id, false);
    card.append(open, remove);
    list.append(card);
  }
}
function renderPage(content, selected) {
  if (selected[0] === 'spd-intranet' || selected[0] === 'spd-supplier') {
    const frame = el('iframe', 'spd-intranet-frame');
    frame.title = selected[1];
    frame.src = '/' + selected[0];
    content.append(frame);
  } else if (selected[0] === 'soap') renderSOAP(content);
  else if (selected[0] === 'spc') renderSPCRetry(content);
  else if (selected[0] === 'logistics') renderLogistics(content);
  else if (selected[0] === 'stock-classification') renderStockClassification(content);
  else if (selected[0] === 'summary') renderConsumptionSummary(content);
  else if (selected[0] === 'consumption-detail') renderConsumptionReport(content,true);
  else if (selected[0] === 'stock-in' || selected[0] === 'stock-out') renderStockReport(content,selected[0] === 'stock-in' ? 'in' : 'out');
  else if (selected[0] === 'secondary-stock') renderSecondaryStock(content);
  else if (selected[0] === 'level-stock') renderLevelStock(content);
  else if (selected[0] === 'level-adjust') renderLevelAdjust(content);
  else if (selected[0] === 'logistics-catalog') renderLogisticsCatalog(content);
  else if (selected[0] === 'dept') renderDepartments(content);
  else if (selected[0] === 'scheduled-tasks') renderScheduledTasks(content);
  else if (selected[0] === 'dept-staff') renderDepartmentStaff(content);
  else if (selected[0] === 'user-roles') renderUserRoles(content);
  else if (selected[0] === 'role-permissions') renderRolePermissions(content);
  else if (selected[0] === 'logistics-suppliers') renderLogisticsSuppliers(content);
  else if (selected[0] === 'purchase-orders') renderPurchaseOrders(content);
  else if (selected[0] === 'consume') renderConsume(content); else if (selected[0] === 'exception') renderCabinetExceptions(content); else if (selected[0] === 'epc') renderEPC(content); else if (selected[0] === 'change-details') renderChangeDetails(content); else if (selected[0] === 'change-bills') renderChangeBills(content); else if (selected[0] === 'goods' || selected[0] === 'export') renderMaterials(content); else if (selected[0] === 'overview') renderOverview(content); else {
    const panel = el('div', 'panel'), empty = el('div', 'empty'); empty.append(el('div', 'empty-icon', '▤'), el('h2', '', '功能待开发'), el('p', '', selected[2] + '。相关脚本已归档，后续在此接入。')); panel.append(empty);
    if (selected[3]) panel.append(el('div', 'endpoint', selected[3])); content.append(panel);
  }
}
function renderOverview(content) {
  const welcome = el('div', 'welcome'); welcome.append(el('h2', '', '欢迎使用 SPD 辅助工作平台'), el('p', '', '当前账号已通过 SPD 鉴权。耗材数据库检索与 XLSX 导出已接入，其余扩展功能可从上方菜单查看。')); content.append(welcome);
  const cards = el('div', 'cards');[['物资管理', '耗材查询、基础资料与批量维护', 1, '▦'], ['高值管理', 'EPC 追溯、异常核查与补消耗', 3, '◇'], ['报表中心', '各类数据报表调取', 4, '▤']].forEach(([title, desc, index, icon]) => { const card = el('button', 'feature-card'); card.type = 'button'; card.append(el('span', 'feature-icon', icon), el('h3', '', title), el('p', '', desc)); card.onclick = () => openPage(index); cards.append(card); }); content.append(cards);
  const panel = el('div', 'panel'), heading = el('div', 'panel-heading');
  heading.append(el('h2', '', '收藏夹'));
  const list = el('div', 'favorite-grid');
  list.id = 'favorite-list';
  renderFavorites(list);
  panel.append(heading, list);
  content.append(panel);
}

$('edit-config').addEventListener('click', async () => {
  const dialog = el('dialog', 'material-dialog config-dialog');
  dialog.id = 'config-dialog';
  dialog.setAttribute('aria-labelledby', 'config-title');
  const header = el('div', 'material-dialog-header');
  const title = el('h2', '', '编辑配置文件');
  title.id = 'config-title';
  header.append(title);
  const body = el('div', 'config-editor');
  const status = el('div', 'muted', '正在读取配置文件…');
  status.setAttribute('role', 'status');
  const editor = el('textarea');
  editor.setAttribute('aria-label', '配置文件 JSON');
  editor.setAttribute('autocomplete', 'off');
  editor.setAttribute('autocapitalize', 'off');
  editor.spellcheck = false;
  editor.wrap = 'off';
  const raw = el('details', 'config-raw');
  raw.append(el('summary', '', '编辑原始 JSON'), editor);
  raw.hidden = true;
  const footer = el('div', 'material-dialog-footer');
  const close = el('button', 'secondary', '关闭');
  const save = el('button', '', '保存');
  save.disabled = true;
  footer.append(status, close, save);
  dialog.append(header, body, footer);
  document.body.append(dialog);

  let revision, savedText, lineEnding, saving = false, stale = false;
  const updateSave = () => { save.disabled = saving || stale || !revision || editor.value === savedText; };
  const configForm = createConfigForm(editor, () => {
    status.textContent = '保存后立即生效。';
    updateSave();
  });
    const startup = createAutostartSettings();
  configForm.form.hidden = true;
    body.append(startup.section, raw, configForm.form);
  const syncForm = () => {
    try {
      configForm.sync();
      configForm.form.disabled = saving;
      status.textContent = '保存后立即生效。';
    } catch {
      configForm.form.disabled = true;
      status.textContent = '请先修正原始 JSON，表单才能继续编辑。';
    }
  };
  editor.addEventListener('input', () => {
    syncForm();
    updateSave();
  });
  close.onclick = () => dialog.close();
  dialog.addEventListener('cancel', event => { if (saving) event.preventDefault(); });
  dialog.addEventListener('close', () => {
    editor.value = '';
    savedText = '';
    dialog.remove();
  });
  save.onclick = async () => {
    try {
      configDocument(editor.value);
    } catch {
      status.textContent = '请先修正原始 JSON。';
      raw.open = true;
      editor.focus();
      return;
    }
    if (!configForm.valid()) return;
    saving = true;
    updateSave();
    close.disabled = editor.readOnly = configForm.form.disabled = true;
    save.setAttribute('aria-busy', 'true');
    status.textContent = '正在保存配置…';
    try {
      const result = await api('/api/settings/config', {
        method: 'PUT',
        headers: { 'If-Match': revision },
        body: editor.value.replaceAll('\n', lineEnding)
      });
      revision = result.revision;
      savedText = editor.value;
      status.textContent = '配置已保存并生效。';
      if (result.refresh_data && currentUser?.username) {
        try {
          await MaterialData.invalidate(currentUser.username);
        } catch {
          status.textContent = '配置已生效。耗材缓存清理失败，请在耗材维护中全量刷新。';
          if (!result.listen_address) return;
        }
      }
      if (result.listen_address) {
        const target = new URL('http://' + result.listen_address);
        if (target.hostname === '[::]' || target.hostname === '0.0.0.0') target.hostname = location.hostname;
        location.assign(target.href);
      } else if (result.refresh_data || result.refresh_page) {
        location.reload();
      }
    } catch (error) {
      stale = error.status === 409;
      status.textContent = error.message;
    } finally {
      saving = false;
      close.disabled = editor.readOnly = configForm.form.disabled = false;
      save.removeAttribute('aria-busy');
      updateSave();
    }
  };
  dialog.showModal();
  try {
    const result = await api('/api/settings/config');
    if (!dialog.open) return;
    revision = result.revision;
    lineEnding = result.content.includes('\r\n') ? '\r\n' : '\n';
    editor.value = result.content;
    savedText = editor.value;
    configForm.form.hidden = raw.hidden = false;
    syncForm();
      void startup.load();
  } catch (error) {
    status.textContent = error.message;
  }
});

$('check-update').addEventListener('click', async () => {
  const dialog = el('dialog', 'material-dialog update-dialog');
  const header = el('div', 'material-dialog-header');
  const body = el('div', 'update-body');
  const footer = el('div', 'material-dialog-footer');
  const status = el('p', 'muted', '正在检查 GitHub Release…');
  status.setAttribute('role', 'status');
  const notes = el('pre', 'update-notes');
  notes.hidden = true;
  const close = el('button', 'secondary', '关闭');
  const install = el('button', '', '更新并重启');
    const download = el('a', '', '从 GitHub 下载到本地');
    download.target = '_blank';
    download.rel = 'noopener noreferrer';
    download.hidden = true;
    const upload = el('button', 'secondary', '上传安装包并重启');
    upload.hidden = true;
    const filePicker = el('input');
    filePicker.type = 'file';
    filePicker.hidden = true;
  install.hidden = true;
  let busy = false;
  header.append(el('h2', '', '软件更新'));
    body.append(status, download, notes, filePicker);
    footer.append(close, upload, install);
  dialog.append(header, body, footer);
  document.body.append(dialog);
  close.onclick = () => dialog.close();
  dialog.addEventListener('close', () => dialog.remove());
  dialog.addEventListener('cancel', e => { if (busy) e.preventDefault(); });
  dialog.showModal();
  try {
    const info = await api('/api/update/check');
    status.textContent = '当前版本 ' + info.current + (info.latest ? ' · 最新版本 ' + info.latest : '') + (info.message ? '\n' + info.message : '');
    if (info.available && info.notes) {
      notes.textContent = info.notes;
      notes.hidden = false;
    }
    install.hidden = !info.installable;
      if (info.download_url) {
          download.href = info.download_url;
          download.hidden = false;
          upload.hidden = !info.installable;
      }
      install.onclick = () => runInstall();
      upload.onclick = () => filePicker.click();
      filePicker.onchange = () => {
          const file = filePicker.files[0];
          filePicker.value = '';
          if (file) runInstall(file);
      };

      async function runInstall(file) {
          if (busy) return;
      if (!confirm('更新将重启 SPD Helper 服务，请确认所有业务操作已完成。是否继续？')) return;
      busy = true;
          close.disabled = install.disabled = upload.disabled = true;
          const action = file ? upload : install;
          action.setAttribute('aria-busy', 'true');
          status.textContent = file ? '正在上传安装包并校验 SHA256，请勿关闭页面…' : '正在下载安装包并校验，请勿关闭页面…';
      try {
          if (file) {
              await api(`/api/update/upload?version=${encodeURIComponent(info.latest)}`, {
                  method: 'POST', body: file, headers: {'Content-Type': 'application/octet-stream'}, timeoutMs: 910000,
              });
          } else {
              await api('/api/update/install', {method: 'POST', body: JSON.stringify({version: info.latest})});
          }
        status.textContent = '正在重启服务，请稍候…';
        const deadline = Date.now() + 90000;
        while (Date.now() < deadline) {
          await new Promise(resolve => setTimeout(resolve, 1500));
          try {
            const result = await fetch('/api/version', { cache: 'no-store', signal: AbortSignal.timeout(3000) });
            if (result.ok && (await result.json()).current === info.latest) {
              location.reload();
              return;
            }
          } catch {}
        }
        status.textContent = '未检测到新版本启动，请重新检查更新或查看服务端更新日志。';
      } catch (e) {
        status.textContent = e.message;
      } finally {
        busy = false;
          close.disabled = install.disabled = upload.disabled = false;
          action.removeAttribute('aria-busy');
      }
      }
  } catch (e) {
    status.textContent = e.message;
  }
});

document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') restore(!currentUser); });
setInterval(() => { if (currentUser && document.visibilityState === 'visible') restore(false); }, 5 * 60 * 1000);
restore();
