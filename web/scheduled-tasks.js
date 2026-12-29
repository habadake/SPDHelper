'use strict';

function renderScheduledTasks(content) {
    const pending = new Set();
    const endpoint = '/api/scheduled-tasks';
    const page = el('div', 'schedules'), header = el('div', 'schedule-row');
    const refresh = el('button', 'secondary', '刷新状态');
    const list = el('div', 'schedule-list'), notice = el('div', 'schedule-note');
    notice.setAttribute('role', 'status');
    header.append(el('h2', '', '定时任务'), refresh);
    page.append(header, notice, list);
    content.append(page);

    function card(task) {
        const importing = task.id === 'branch-import';
        const alert = task.id === 'adjustment-failure';
        const form = el('form', 'panel schedule-card'), title = el('div', 'panel-heading');
        form.noValidate = true;
        const name = task.title;
        const options = el('div', 'schedule-options');
        const body = el('div', 'schedule-body');
        const enabledLabel = el('label', 'schedule-toggle', '启用');
        const enabled = el('input');
        enabled.type = 'checkbox';
        enabled.checked = task.enabled;
        enabled.setAttribute('aria-label', '启用' + name);
        enabledLabel.prepend(enabled);

        const interval = el('label', 'schedule-interval', '间隔（分钟）'), minutes = el('input');
        Object.assign(minutes, {
            type: 'number',
            min: '1',
            max: '1440',
            required: true,
            value: task.interval_minutes
        });
        interval.append(minutes);
        const message = el('span', 'schedule-note');
        message.setAttribute('role', 'status');
        const frequency = alert ? el('span', 'schedule-interval', '每分钟检查一次') : interval;
        options.append(el('h2', '', name), frequency, message);
        title.append(options, alert ? el('span', 'schedule-note', '始终启用') : enabledLabel);
        const username = el('input');
        body.append(el('p', '', alert
            ? '首次检查只记录已有失败单。发现新的调价单生效失败时，按单号发送 Bark 告警。发送失败后自动重试。'
            : importing
                ? '将全部产品导入该账号的默认院区。请先用该账号登录一次助手。已提交表示 SPD 已受理。'
                : '更新服务端全部耗材快照。停用后仍会在启动时预加载，也可手动刷新。'));
        if (importing) {
            const account = el('label', 'schedule-account', 'SPD 导入账号');
            Object.assign(username, {
                value: task.username || '',
                required: task.enabled,
                maxLength: 200,
                autocomplete: 'off'
            });
            account.append(username);
            body.append(account);
        }

        const notifications = el('div', 'schedule-notifications');
        const notifyLabel = el('label', 'schedule-toggle', '启用 Bark 通知');
        const notify = el('input');
        notify.type = 'checkbox';
        notify.checked = task.notify_enabled === true;
        notifyLabel.prepend(notify);
        const levelLabel = el('label', 'schedule-level', '通知等级');
        const level = el('select');
        for (const [value, label] of [
            ['passive', '静默'],
            ['active', '普通'],
            ['timeSensitive', '时效性'],
            ['critical', '重要警告']
        ]) {
            const option = el('option', '', label);
            option.value = value;
            level.append(option);
        }
        level.value = task.notify_level || 'active';
        level.disabled = !notify.checked;
        levelLabel.append(level);
        notifications.append(alert ? el('span', '', 'Bark 通知始终启用') : notifyLabel, levelLabel);
        body.append(notifications);

        const history = el('div', 'schedule-history');
        body.append(history);
        form.append(title, body);

        function status(data) {
            const format = value => new Date(value).toLocaleString('zh-CN', {hour12: false});
            const last = el('span', '', '上次执行　' + (data.result ? format(data.last_run) + ' · ' + data.result : '本次启动后尚未执行'));
            last.classList.toggle('failed', data.failed || data.result === '执行失败');
            const next = !data.enabled ? '已停用' : data.running ? '执行结束后更新' : format(data.next_run);
            history.replaceChildren(last, el('span', '', '下次执行　' + next));
            if (data.running) history.prepend(el('span', 'schedule-running', '执行中'));
        }

        function readSettings() {
            if (alert) return {notify_level: level.value};
            const settings = {
                enabled: enabled.checked,
                interval_minutes: minutes.valueAsNumber,
                notify_enabled: notify.checked,
                notify_level: level.value
            };
            if (importing) settings.username = username.value.trim();
            return settings;
        }

        function showMessage(text, failed = false) {
            message.textContent = text;
            message.classList.toggle('failed', failed);
        }

        function markPending(active) {
            if (active) pending.add(task.id);
            else pending.delete(task.id);
            refresh.disabled = pending.size > 0;
        }

        let saved = JSON.stringify(readSettings());
        let timer, saving = false;

        async function save() {
            if (saving) return;
            const settings = readSettings();
            const body = JSON.stringify(settings);
            const validInterval = alert || Number.isInteger(settings.interval_minutes)
                && settings.interval_minutes >= Number(minutes.min)
                && settings.interval_minutes <= Number(minutes.max);
            const error = !validInterval ? '请输入有效的间隔分钟数'
                : username.required && !settings.username ? '启用导入时请填写 SPD 账号' : '';
            if (error || body === saved) {
                showMessage(error, Boolean(error));
                markPending(false);
                return;
            }
            saving = true;
            markPending(true);
            showMessage('保存中…');
            try {
                const data = await api(endpoint + '/' + task.id, {method: 'PUT', body});
                saved = body;
                status(data);
                showMessage('已保存');
            } catch (error) {
                if (error.status === 401) {
                    clearTimeout(timer);
                    return showLogin(error.message);
                }
                showMessage(error.message, true);
            }
            saving = false;
            // A response must not replace edits made while its request was in flight.
            if (timer !== undefined) return;
            if (body !== JSON.stringify(readSettings())) return save();
            markPending(false);
        }

        function saveNow() {
            clearTimeout(timer);
            timer = undefined;
            return save();
        }

        status(task);
        enabled.onchange = () => {
            username.required = importing && enabled.checked;
            return saveNow();
        };
        notify.onchange = () => {
            level.disabled = !notify.checked;
            return saveNow();
        };
        level.onchange = saveNow;
        minutes.oninput = username.oninput = () => {
            clearTimeout(timer);
            markPending(true);
            timer = setTimeout(saveNow, 350);
        };
        minutes.onchange = username.onchange = saveNow;
        form.onsubmit = event => {
            event.preventDefault();
            return saveNow();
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
