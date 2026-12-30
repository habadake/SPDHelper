'use strict';

function el(tag, className, content) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (content !== undefined) node.textContent = content;
    return node;
}

async function initializeSetup() {
    const message = document.querySelector('#setup-message');
    const form = document.querySelector('#setup-form');
    const raw = document.querySelector('#setup-raw');
    const editor = document.querySelector('#setup-json');
    const save = document.querySelector('#setup-save');
    const result = document.querySelector('#setup-result');
    try {
        const response = await fetch('config');
        if (!response.ok) throw new Error(await response.text());
        const data = await response.json();
        editor.value = data.content;
        message.textContent = data.message;
    } catch (error) {
        message.textContent = '无法读取初始配置，请刷新页面。' + error.message;
        return;
    }
    const fields = createConfigForm(editor, () => {
        result.textContent = '';
    });
    raw.before(fields.form);

    function sync() {
        try {
            fields.sync();
            fields.form.hidden = false;
            return true;
        } catch (error) {
            fields.form.hidden = true;
            raw.open = true;
            result.textContent = '请在原始 JSON 中修正配置格式。' + error.message;
            return false;
        }
    }

    editor.addEventListener('input', () => {
        result.textContent = '';
        sync();
    });
    form.addEventListener('submit', async event => {
        event.preventDefault();
        if (fields.form.hidden || !fields.valid()) return;
        save.disabled = true;
        fields.form.disabled = true;
        editor.readOnly = true;
        save.setAttribute('aria-busy', 'true');
        result.textContent = '正在保存配置…';
        try {
            const response = await fetch('config', {
                method: 'POST',
                headers: {'Content-Type': 'application/json'},
                body: editor.value
            });
            if (!response.ok) throw new Error(await response.text());
            const data = await response.json();
            location.replace(data.url);
        } catch (error) {
            result.textContent = error.message;
            save.disabled = false;
            fields.form.disabled = false;
            editor.readOnly = false;
            save.removeAttribute('aria-busy');
        }
    });
    form.hidden = false;
    sync();
}

initializeSetup();
