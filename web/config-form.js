'use strict';

const configGroups = [
  ['server', '服务与会话', [
    ['listen', '监听地址', 'text', '填写主机和端口，例如 :8080 表示在所有网卡监听。', ':8080'],
    ['data_dir', '本地数据目录', 'text', '存放加密会话、密钥和任务记录。相对路径以配置文件所在目录为准。切换目录后可能需要重新登录。', 'data'],
    ['session_hours', '会话有效期（小时）', 'number', '适用于此后新登录的会话，可填 1–8760。', 168, 1, 8760],
    ['cookie_secure', '仅通过 HTTPS 发送登录 Cookie', 'checkbox', '用于新签发的登录 Cookie。通过 HTTPS 部署时启用，普通 HTTP 内网部署请关闭。']
  ]],
  ['spd', 'SPD 原站', [
    ['base_url', '原站基础地址', 'url', '填写含协议的 SPD 原站地址，例如 http://spd-host:58081。'],
    ['center_dept_id', 'SPD 运营中心科室 ID', 'text', '用于定位中心库和科室导入目标。留空使用默认科室。', 'h00a2org-11899'],
    ['timeout_seconds', '接口超时（秒）', 'number', '单次 SPD 接口请求的等待时间，可填 1–120。', 20, 1, 120],
    ['app_code', '应用代码', 'text', 'SPD 应用标识，用于鉴权请求和原站登录状态。', 'gyqx.spdherp'],
    ['project_code', '项目代码', 'text', '登录和业务请求使用的 SPD 项目标识。', 'herp'],
    ['check_path', '登录校验码接口路径', 'text', '获取登录校验码与加密参数的原站路径，以 / 开头。'],
    ['login_path', '登录接口路径', 'text', '提交 SPD 登录请求的原站路径，以 / 开头。'],
    ['validate_path', '会话验证接口路径', 'text', '验证 SPD 登录是否有效的原站路径，以 / 开头。'],
    ['validate_method', '会话验证请求方式', ['GET', 'POST'], '与验证接口支持的 HTTP 方法保持一致。'],
    ['auth_failure_codes', '鉴权失败状态码', 'list', '填写原站返回的鉴权失败代码，用逗号或空格分隔。', '401, 403, -401']
  ]],
  ['database', 'MySQL 只读数据库', [
    ['host', '数据库主机', 'text', '数据库服务器的 IP 或主机名。'],
    ['port', '数据库端口', 'number', 'MySQL 服务监听端口。', 3306, 1, 65535],
    ['name', '数据库名', 'text', '存放 SPD 业务数据的库名。'],
    ['username', '数据库用户名', 'text', '使用有权查询 SPD 数据的只读账号。'],
    ['password', '数据库密码', 'password', '对应只读账号的密码。'],
    ['query_timeout_seconds', '查询超时（秒）', 'number', '单次查询等待时间。留空使用 45 秒。', 45, 1, 300],
    ['export_timeout_seconds', '快照与导出超时（秒）', 'number', '全量快照和数据库导出查询的等待时间。留空使用 120 秒。', 120, 1, 600],
    ['max_export_rows', '单次导出行数上限', 'number', '超过上限时需缩小筛选范围。留空使用 50000 行。', 50000, 1, 200000]
  ]],
    ['his_oracle', 'HIS Oracle 数据库', [
        ['host', '数据库主机', 'text', 'SPC 接口重推使用的 HIS 数据库地址。'],
        ['port', '数据库端口', 'number', 'Oracle 监听端口。', 1521, 1, 65535],
        ['service_name', '服务名', 'text', 'Oracle 监听器注册的服务名。'],
        ['username', '数据库用户名', 'text', '使用具备 SPC101 和 SPC102 存储过程执行权限的账号。'],
        ['password', '数据库密码', 'password', '对应 HIS Oracle 数据库账号的密码。'],
        ['timeout_seconds', '调用超时（秒）', 'number', '单次连接或存储过程调用的等待时间。', 30, 1, 120]
    ]],
  ['soap', 'SPD / HRP 接口', [
    ['spd_wsdl_url', 'SPD WSDL 地址', 'url', '高值库存校验、低值库存校验和高值计费使用的服务定义地址。留空使用附件地址。', 'http://10.10.1.143:8099/spd/service/ws?wsdl'],
    ['hrp_url', 'HRP SOAP 地址', 'url', '资料、结算和发票接口共用的服务地址。留空使用附件地址。', 'http://10.10.1.143:8098/settle/service/ws']
  ]],
  ['supplier_account', '供应商平台自动重登', [
    ['username', '供应商用户名', 'text', '业务接口返回登录失效时，用此账号自动重登。与密码同时留空可关闭。'],
    ['password', '供应商密码', 'password', '与供应商用户名一同填写。']
  ]],
  ['test_account', '测试凭据', [
    ['username', '测试用户名', 'text', '保存在配置文件中，供测试时查阅。'],
    ['password', '测试密码', 'password', '保存在配置文件中，应用不会用它自动登录。']
  ]],
  ['', '软件更新', [
    ['github_repository_url', 'GitHub 仓库地址', 'url', '用于检查公开仓库的正式 Release。留空关闭更新检查。', 'https://github.com/owner/repo']
  ]],
  ['', '通知告警', [
    ['bark_url', 'BARK URL', 'password', '填写包含设备密钥的 Bark 推送地址。留空时调价单失败告警将等待补发，其他任务不推送。'],
    ['bark_icon_url', '告警图标 URL', 'url', '启用 Bark 通知时，填写接收设备可以访问的完整图片地址。', 'https://spd.example.com/favicon.png']
  ]]
];

function configDocument(text) {
  const data = JSON.parse(text);
  if (!data || typeof data !== 'object' || Array.isArray(data)) throw new Error('配置必须是 JSON 对象');
  for (const [group] of configGroups) {
    if (group && data[group] != null && (typeof data[group] !== 'object' || Array.isArray(data[group]))) {
      throw new Error('配置分组必须是 JSON 对象');
    }
  }
  return data;
}

function createConfigForm(editor, changed) {
  const fields = [];
  const form = el('fieldset', 'config-fields');

  for (const [group, heading, definitions] of configGroups) {
    const section = el('section', 'config-group');
    section.append(el('h3', '', heading));
    const grid = el('div', 'config-grid');
    for (const [key, title, type, help, placeholder, min, max] of definitions) {
      const checkbox = type === 'checkbox';
      const select = Array.isArray(type);
      const input = el(select ? 'select' : 'input');
      input.id = ['config', group, key].filter(Boolean).join('-');
      input.setAttribute('aria-describedby', input.id + '-help');
      if (select) {
        for (const value of type) input.add(new Option(value, value));
      } else {
        input.type = type === 'list' ? 'text' : type;
        input.autocomplete = type === 'password' ? 'new-password' : 'off';
        input.spellcheck = false;
        if (placeholder !== undefined) input.placeholder = String(placeholder);
        if (min !== undefined) {
          input.min = min;
          input.max = max;
        }
      }
      const label = el('label', '', title);
      label.htmlFor = input.id;
      const description = el('small', 'muted', help);
      description.id = input.id + '-help';
      const field = el('div', 'config-field' + (checkbox ? ' config-checkbox' : ''));
      field.append(label, input, description);
      grid.append(field);
      fields.push({ group, key, input, type });

      input.addEventListener('input', () => {
        if (input.validity.badInput) {
          changed();
          return;
        }
        const data = configDocument(editor.value);
        const values = group ? (data[group] ||= {}) : data;
        if (checkbox) values[key] = input.checked;
        else if (type === 'list') values[key] = input.value.split(/[\s,，]+/).filter(Boolean);
        else if (type === 'number' && !input.value) delete values[key];
        else if (type === 'number') values[key] = input.valueAsNumber;
        else values[key] = input.value;
        const indent = editor.value.match(/^([\t ]+)"/m)?.[1] || '  ';
        const ending = editor.value.endsWith('\n') ? '\n' : '';
        editor.value = JSON.stringify(data, null, indent) + ending;
        changed();
      });
    }
    section.append(grid);
    form.append(section);
  }
  const sync = () => {
    const data = configDocument(editor.value);
    for (const { group, key, input, type } of fields) {
      const value = (group ? data[group] : data)?.[key];
      if (type === 'checkbox') input.checked = value === true;
      else if (type === 'list') input.value = Array.isArray(value) ? value.join(', ') : '';
      else input.value = value === undefined || value === null || (type === 'number' && value === 0) ? '' : value;
    }
  };
  return { form, sync, valid: () => fields.every(({ input }) => input.reportValidity()) };
}

function createAutostartSettings() {
    const section = el('section', 'config-group config-autostart');
    const heading = el('h3', '', '开机自启动');
    const row = el('div', 'schedule-row');
    const status = el('span', 'schedule-note', '正在读取开机自启动状态…');
    const toggle = el('button', 'secondary');
    const endpoint = '/api/settings/autostart';
    let state;
    section.hidden = true;
    toggle.type = 'button';
    toggle.hidden = true;
    status.setAttribute('role', 'status');
    row.append(status, toggle);
    section.append(heading, row);

    function show(next) {
        state = next;
        toggle.hidden = !state.supported;
        toggle.textContent = state.enabled ? '取消开机自启动' : '启用开机自启动';
        status.textContent = state.supported
            ? state.method + ' · ' + (state.enabled ? '已启用' : '已关闭')
            : '当前平台未提供开机自启动';
    }

    toggle.onclick = async () => {
        toggle.disabled = true;
        toggle.setAttribute('aria-busy', 'true');
        status.textContent = '正在保存开机自启动设置…';
        try {
            show(await api(endpoint, {method: 'PUT', body: JSON.stringify({enabled: !state.enabled})}));
        } catch (error) {
            status.textContent = error.message;
        } finally {
            toggle.disabled = false;
            toggle.removeAttribute('aria-busy');
        }
    };
    return {
        section, async load() {
            section.hidden = false;
            try {
                show(await api(endpoint));
            } catch (error) {
                status.textContent = error.message;
            }
        }
    };
}
