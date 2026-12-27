function supplierFrame(seed) {
  'use strict';
  const {ticket, appCode, profile, tag} = seed;
  // The sandbox cannot use the helper's storage. Keep the original SPA's
  // temporary state (including its remember-password field) in this frame only.
  function memoryStorage() {
    const values = new Map();
    return {
      get length() { return values.size; },
      key(i) { return [...values.keys()][i] ?? null; },
      getItem(key) { return values.get(String(key)) ?? null; },
      setItem(key, value) { values.set(String(key), String(value)); },
      removeItem(key) { values.delete(String(key)); },
      clear() { values.clear(); }
    };
  }
  Object.defineProperty(window, 'localStorage', {value: memoryStorage()});
  Object.defineProperty(window, 'sessionStorage', {value: memoryStorage()});
  Object.defineProperty(document, 'cookie', {get: () => '', set: () => {}});
  if (profile && tag) {
    localStorage.setItem(appCode + 'user', JSON.stringify({...profile, xus: tag}));
    localStorage.setItem(appCode + 'userCode', profile.userCode);
    localStorage.setItem(appCode + 'pCode', profile.corpId);
  }

  // Rewrite after Axios computes the original request hash. Never send the
  // frame ticket to a URL supplied by the remote app outside the proxy.
  const open = XMLHttpRequest.prototype.open;
  let logout = Promise.resolve();
  XMLHttpRequest.prototype.open = function(method, url, ...rest) {
    const target = new URL(url, location.href);
    if (target.origin !== location.origin) throw new Error('供应商请求地址无效');
    open.call(this, method, '/spd-supplier/api' + target.pathname + target.search, ...rest);
    this.setRequestHeader('X-Supplier-Frame', ticket);
    if (target.pathname === '/platformService/sys/login/exit') {
      logout = new Promise(resolve => this.addEventListener('loadend', resolve, {once: true}));
    } else if (!target.pathname.startsWith('/platformService/sys/login/')) {
      this.addEventListener('load', () => {
        if (this.status === 401) {
          localStorage.clear();
          location.hash = '/login';
        }
      }, {once: true});
    }
  };

  // The captcha is an <img> in the original form. Use the same ticket as the
  // login request and serialize refreshes to keep the last verCodeKey in sync.
  const setAttribute = Element.prototype.setAttribute;
  let captcha = Promise.resolve(), version = 0;
  Element.prototype.setAttribute = function(key, value) {
    if (!(this instanceof HTMLImageElement && key === 'src' &&
          /^\/platformService\/sys\/login\/captcha(?:\?|$)/.test(value))) {
      return setAttribute.call(this, key, value);
    }
    const current = ++version;
    captcha = Promise.all([captcha, logout]).then(() => new Promise(resolve => {
      if (version !== current) return resolve();
      const request = new XMLHttpRequest();
      request.open('GET', value);
      request.responseType = 'blob';
      request.onloadend = () => {
        if (current === version) {
          if (this.src.startsWith('blob:')) URL.revokeObjectURL(this.src);
          if (request.status === 200 && request.response?.type.startsWith('image/')) {
            setAttribute.call(this, 'src', URL.createObjectURL(request.response));
          } else {
            this.removeAttribute('src');
            this.alt = '点击重试';
          }
        }
        resolve();
      };
      request.send();
    }));
  };
}
