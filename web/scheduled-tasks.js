'use strict';

function renderScheduledTasks(content) {
    const pending = new Set();
    const endpoint = '/api/scheduled-tasks';
    const page = el('div', 'schedules'), header = el('div', 'schedule-row');
    const refresh = el('button', 'secondary', '刷新状态');
    const list = el('div', 'schedule-list'), notice = el('div', 'schedule-note');
    let submitting = 0;
    notice.setAttribute('role', 'status');
    header.append(el('h2', '', '定时任务'), refresh);
    page.append(header, notice, list);
    content.append(page);

    function updateRefresh() {
        refresh.disabled = list.inert || submitting > 0 || pending.size > 0;
    }

    function card(task) {
        const importing = task.id === 'branch-import';
        const alert = task.id === 'adjustment-failure';
        const automatic = task.id === 'software-update';
        const form = el('form', 'panel schedule-card'), title = el('div', 'panel-heading');
        const taskEndpoint = endpoint + '/' + task.id;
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
        const daily = el('label', 'schedule-interval', '每日执行时间'), time = el('input');
        Object.assign(time, {type: 'time', required: true, value: task.daily_time || ''});
        daily.append(time);
        const message = el('span', 'schedule-note');
        message.setAttribute('role', 'status');
        const frequency = alert ? el('span', 'schedule-interval', '每分钟检查一次') : automatic ? daily : interval;
        options.append(el('h2', '', name), frequency, message);
        const actions = el('div', 'schedule-actions'), run = el('button', '', '立即执行');
        run.type = 'button';
        run.setAttribute('aria-label', '立即执行' + name);
        actions.append(alert ? el('span', 'schedule-note', '始终启用') : enabledLabel, run);
        title.append(options, actions);
        const username = el('input');
        body.append(el('p', '', alert
            ? '首次检查只记录已有失败单。发现新的调价单生效失败时，按单号发送 Bark 告警。发送失败后自动重试。'
            : importing
                ? '将全部产品导入该账号的默认院区。请先用该账号登录一次助手。已提交表示 SPD 已受理。'
                : automatic
                    ? '启用后，每天在所选时间检查 GitHub 正式版本，以服务器本地时间为准。发现可安装的新版本后，自动校验、安装并重启服务。'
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
        if (!automatic) body.append(notifications);

        const history = el('div', 'schedule-history');
        body.append(history);
        form.append(title, body);

        function status(data) {
            const format = value => automatic ? value.slice(0, 19).replace('T', ' ')
                : new Date(value).toLocaleString('zh-CN', {hour12: false});
            const last = el('span', '', '上次执行　' + (data.result ? format(data.last_run) + ' · ' + data.result : '本次启动后尚未执行'));
            last.classList.toggle('failed', data.failed || data.result === '执行失败');
            const next = !data.enabled ? '已停用'
                : data.running ? '执行结束后更新'
                    : data.queued ? '等待执行' : format(data.next_run);
            history.replaceChildren(last, el('span', '', '下次执行　' + next));
            if (data.running) history.prepend(el('span', 'schedule-running', '执行中'));
        }

        function readSettings() {
            if (alert) return {notify_level: level.value};
            if (automatic) return {enabled: enabled.checked, daily_time: time.value};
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
            updateRun();
            updateRefresh();
        }

        let saved = JSON.stringify(readSettings());
        let timer, saving = false, savedEnabled = task.enabled, starting = false;

        function updateRun() {
            run.disabled = !savedEnabled || starting || pending.has(task.id);
        }

        async function save() {
            if (saving) return;
            const settings = readSettings();
            const body = JSON.stringify(settings);
            const validInterval = alert || automatic || Number.isInteger(settings.interval_minutes)
                && settings.interval_minutes >= Number(minutes.min)
                && settings.interval_minutes <= Number(minutes.max);
            const error = automatic && !time.validity.valid ? '请选择有效的每日执行时间'
                : !validInterval ? '请输入有效的间隔分钟数'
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
                const data = await api(taskEndpoint, {method: 'PUT', body});
                saved = body;
                savedEnabled = alert || settings.enabled;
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
        time.onchange = saveNow;
        form.onsubmit = event => {
            event.preventDefault();
            return saveNow();
        };
        updateRun();
        run.onclick = async () => {
            if (run.disabled) return;
            if (importing && !confirm('立即使用已保存的 SPD 账号，向该账号的默认院区提交全部产品的导入？')) return;
            if (automatic && !confirm('立即检查软件更新？发现可用版本后将自动安装并重启服务。')) return;
            starting = true;
            submitting++;
            run.setAttribute('aria-busy', 'true');
            updateRun();
            updateRefresh();
            showMessage('正在提交任务…');
            try {
                const result = await api(taskEndpoint + '/run', {method: 'POST'});
                showMessage(result.message);
            } catch (error) {
                if (error.status === 401) return showLogin(error.message);
                showMessage(error.message, true);
            } finally {
                starting = false;
                submitting--;
                run.removeAttribute('aria-busy');
                updateRun();
                updateRefresh();
            }
        };
        return form;
    }

    refresh.onclick = async () => {
        list.inert = true;
        updateRefresh();
        notice.textContent = '正在读取任务…';
        try {
            const tasks = await api(endpoint);
            list.replaceChildren(...tasks.map(card));
            notice.textContent = '';
        } catch (error) {
            if (error.status === 401) return showLogin(error.message);
            notice.textContent = error.message;
        } finally {
            list.inert = false;
            updateRefresh();
        }
    };
    refresh.onclick();
}
