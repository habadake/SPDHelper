'use strict';

function renderScheduledTasks(content) {
    const dirty = new Set();
    const endpoint = '/api/scheduled-tasks';
    const page = el('div', 'schedules'), header = el('div', 'schedule-row');
    const refresh = el('button', 'secondary', '刷新状态');
    const list = el('div', 'schedule-list'), notice = el('div', 'schedule-note');
    notice.setAttribute('role', 'status');
    header.append(el('h2', '', '定时任务'), refresh);
    page.append(header, el('p', '', '设置对整个服务生效。保存后重新计时，停用不会中断正在执行的任务。'), notice, list);
    content.append(page);

    function card(task) {
        const importing = task.id === 'branch-import';
        const form = el('form', 'panel'), title = el('div', 'panel-heading');
        const name = importing ? '院区产品一键导入' : '耗材全量更新';
        const badge = el('span', 'schedule-badge');
        title.append(el('h2', '', name), badge);
        const body = el('div', 'schedule-body');
        const fields = el('div', 'schedule-fields');
        const toggle = el('label', 'schedule-toggle'), enabled = el('input');
        enabled.type = 'checkbox';
        enabled.checked = task.enabled;
        toggle.append(enabled, el('span', '', '启用任务'));
        const interval = el('label', '', '执行间隔（分钟）'), minutes = el('input');
        Object.assign(minutes, {
            type: 'number',
            min: '1',
            max: '153722867',
            required: true,
            value: task.interval_minutes
        });
        interval.append(minutes);
        fields.append(toggle, interval);
        const username = el('input');
        if (importing) {
            const account = el('label', '', 'SPD 导入账号');
            Object.assign(username, {
                value: task.username || '',
                required: task.enabled,
                maxLength: 200,
                autocomplete: 'off'
            });
            account.append(username);
            fields.append(account);
        }
        const history = el('div', 'schedule-history'), footer = el('div', 'schedule-row');
        const message = el('span', 'schedule-note'), save = el('button', '', '保存设置');
        message.setAttribute('role', 'status');
        save.disabled = true;
        footer.append(message, save);
        body.append(el('p', '', importing
            ? '将全部产品导入该账号的默认院区。请先用该账号登录一次助手。已提交表示 SPD 已受理。'
            : '更新服务端全部耗材快照。停用后仍会在启动时预加载，也可手动刷新。'), fields, history, footer);
        form.append(title, body);

        function status(data) {
            const format = value => new Date(value).toLocaleString('zh-CN', {hour12: false});
            badge.textContent = data.running ? '执行中' : data.enabled ? '已启用' : '已停用';
            badge.classList.toggle('active', data.enabled);
            const last = el('span', '', '上次执行　' + (data.result ? format(data.last_run) + ' · ' + data.result : '本次启动后尚未执行'));
            last.classList.toggle('failed', data.result === '执行失败');
            const next = !data.enabled ? '已停用' : data.running ? '执行结束后更新' : format(data.next_run);
            history.replaceChildren(last, el('span', '', '下次执行　' + next));
        }

        status(task);
        form.oninput = () => {
            username.required = enabled.checked;
            save.disabled = false;
            dirty.add(task.id);
            refresh.disabled = true;
            message.textContent = '更改尚未保存';
            message.classList.toggle('failed', false);
        };
        form.onsubmit = async event => {
            event.preventDefault();
            const settings = {enabled: enabled.checked, interval_minutes: minutes.valueAsNumber};
            if (importing) settings.username = username.value.trim();
            const controls = [enabled, minutes, username, save];
            controls.forEach(control => control.disabled = true);
            message.textContent = '保存中…';
            try {
                const data = await api(endpoint + '/' + task.id, {method: 'PUT', body: JSON.stringify(settings)});
                username.value = data.username || '';
                dirty.delete(task.id);
                status(data);
                message.textContent = '已保存';
                message.classList.toggle('failed', false);
            } catch (error) {
                if (error.status === 401) return showLogin(error.message);
                message.textContent = error.message;
                message.classList.add('failed');
                save.disabled = false;
            } finally {
                enabled.disabled = minutes.disabled = username.disabled = false;
                refresh.disabled = dirty.size > 0;
            }
        };
        return form;
    }

    refresh.onclick = async () => {
        refresh.disabled = list.inert = true;
        notice.textContent = '正在读取任务…';
        try {
            const tasks = await api(endpoint);
            list.replaceChildren(...tasks.map(card));
            notice.textContent = '';
        } catch (error) {
            if (error.status === 401) return showLogin(error.message);
            notice.textContent = error.message;
        } finally {
            refresh.disabled = list.inert = false;
        }
    };
    refresh.onclick();
}
