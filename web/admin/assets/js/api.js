/* 后台 API 封装 */
(function () {
  'use strict';
  var base = (window.__BLOG__ && window.__BLOG__.base) || '/admin';
  var state = { csrf: '', onUnauth: null };

  function request(path, options) {
    options = options || {};
    var headers = Object.assign({}, options.headers || {});
    if (options.body && !(options.body instanceof FormData)) {
      headers['Content-Type'] = 'application/json';
    }
    if (state.csrf) headers['X-CSRF-Token'] = state.csrf;
    return fetch(base + '/api' + path, Object.assign({ credentials: 'same-origin' }, options, { headers: headers }))
      .then(function (res) {
        var ct = res.headers.get('content-type') || '';
        var parse = ct.indexOf('application/json') >= 0 ? res.json() : res.text();
        return parse.catch(function () { return null; }).then(function (data) {
          if (!res.ok) {
            if (res.status === 401 && state.onUnauth) state.onUnauth();
            var msg = (data && data.error) || ('请求失败（' + res.status + '）');
            var err = new Error(msg);
            err.status = res.status;
            err.data = data;
            throw err;
          }
          return data;
        });
      });
  }

  window.AdminAPI = {
    base: base,
    state: state,
    get: function (path) { return request(path); },
    post: function (path, body) { return request(path, { method: 'POST', body: JSON.stringify(body || {}) }); },
    put: function (path, body) { return request(path, { method: 'PUT', body: JSON.stringify(body || {}) }); },
    del: function (path) { return request(path, { method: 'DELETE' }); },
    upload: function (path, formData) { return request(path, { method: 'POST', body: formData }); },
    raw: function (path) { return base + '/api' + path; }
  };
})();
