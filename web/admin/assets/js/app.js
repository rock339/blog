/* 后台应用入口 */
(function () {
  'use strict';

  var icons = {
    grid: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>',
    file: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4M9 12h6M9 16h6"/></svg>',
    message: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M21 12a8 8 0 0 1-8 8H4l2-4a8 8 0 1 1 15-4z"/></svg>',
    zap: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M13 2 4 14h7l-1 8 9-12h-7z"/></svg>',
    folder: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M3 6h6l2 3h10v11H3z"/></svg>',
    image: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="2"/><path d="m4 18 5-5 4 4 3-3 4 4"/></svg>',
    link: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M10 14a4 4 0 0 0 6 .5l3-3a4 4 0 0 0-6-6l-1.5 1.5M14 10a4 4 0 0 0-6-.5l-3 3a4 4 0 0 0 6 6l1.5-1.5"/></svg>',
    rss: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M4 11a9 9 0 0 1 9 9M4 4a16 16 0 0 1 16 16"/><circle cx="5" cy="19" r="1.6" fill="currentColor" stroke="none"/></svg>',
    card: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 9h18M7 15h4"/></svg>',
    code: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="m8 8-4 4 4 4M16 8l4 4-4 4M14 5l-4 14"/></svg>',
    clock: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></svg>',
    settings: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1-2.8 2.8-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5V21h-4v-.1a1.7 1.7 0 0 0-1-1.5 1.7 1.7 0 0 0-1.9.3l-.1.1L4.2 17l.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1H3v-4h.1a1.7 1.7 0 0 0 1.5-1 1.7 1.7 0 0 0-.3-1.9L4.2 7 7 4.2l.1.1a1.7 1.7 0 0 0 1.9.3 1.7 1.7 0 0 0 1-1.5V3h4v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.9-.3l.1-.1L19.8 7l-.1.1a1.7 1.7 0 0 0-.3 1.9 1.7 1.7 0 0 0 1.5 1h.1v4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>',
    sparkles: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7"><path d="m12 3 1.8 5.2L19 10l-5.2 1.8L12 17l-1.8-5.2L5 10l5.2-1.8zM19 16l.8 2.2L22 19l-2.2.8L19 22l-.8-2.2L16 19l2.2-.8z"/></svg>',
    shield: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M12 3 5 6v5c0 5 3 8 7 10 4-2 7-5 7-10V6z"/></svg>',
    list: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/></svg>',
    bell: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M6 9a6 6 0 1 1 12 0c0 4 1.5 5.5 2 6H4c.5-.5 2-2 2-6zM10 19a2 2 0 0 0 4 0"/></svg>',
    archive: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M4 4h16v4H4zM5 8v12h14V8M10 12h4"/></svg>',
    home: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M3 10.5 12 3l9 7.5V21h-6v-7H9v7H3z"/></svg>'
  };

  var titles = {
    dashboard: ['仪表盘', '站点概览与最近动态'], posts: ['文章', '管理全部内容'], 'post-edit': ['写文章', 'Markdown 编辑器'],
    comments: ['评论', '审核与回复'], moments: ['瞬间', '碎片化记录'], subscriptions: ['订阅管理', '周期订阅与到期提醒'], todos: ['待办事项', '任务清单'], links: ['友链', '申请与收录'], projects: ['项目', 'GitHub 作品'],
    timeline: ['时间线', '关于页节点'], taxonomy: ['分类与标签', '内容组织'], media: ['媒体库', '上传文件管理'],
    settings: ['设置', '站点与功能配置'], ai: ['AI 助手', '对话与调用记录'],
    security: ['账号与安全', '密码与双因子'], audit: ['审计日志', '后台操作留存'], backups: ['备份与导出', '数据安全']
  };

  var routeNames = ['dashboard', 'posts', 'post-edit', 'comments', 'moments', 'subscriptions', 'todos', 'links', 'projects', 'timeline', 'taxonomy', 'media', 'settings', 'ai', 'security', 'audit', 'backups'];

  function parseRoute() {
    var h = location.hash.replace(/^#\/?/, '');
    var parts = h.split('/').filter(Boolean);
    if (!parts.length) return { name: 'dashboard', params: {} };
    var name = parts[0];
    if (name === 'posts' && parts[1] === 'edit') return { name: 'post-edit', params: { id: parts[2] || '0' } };
    if (name === 'settings') return { name: 'settings', params: { group: parts[1] || '' } };
    if (routeNames.indexOf(name) < 0) return { name: 'dashboard', params: {} };
    return { name: name, params: {} };
  }

  var App = {
    data: function () {
      return {
        initializing: true,
        authed: false,
        user: null,
        site: '',
        version: '',
        pending: 0,
        navOpen: false,
        collapsed: (function () {
          try { return localStorage.getItem('admin.sidebar') === 'mini'; } catch (e) { return false; }
        })(),
        route: { name: 'dashboard', params: {} },
        routeKey: 'dashboard',
        toasts: [],
        toastId: 0,
        logging: false,
        loginError: '',
        needTotp: false,
        captcha: { nonce: '', image: '' },
        login: { username: 'admin', password: '', code: '', captcha_answer: '' },
        icons: icons,
        openNav: (function () {
          try { return JSON.parse(localStorage.getItem('admin.navGroups') || '{}') || {}; } catch (e) { return {}; }
        })(),
        navGroups: [
          { label: '概览', items: [{ key: 'dashboard', label: '仪表盘', icon: 'grid' }] },
          { label: '内容', items: [
            { key: 'posts', label: '文章', icon: 'file' },
            { key: 'comments', label: '评论', icon: 'message', badge: true },
            { key: 'moments', label: '瞬间', icon: 'zap' },
            { key: 'todos', label: '待办事项', icon: 'list' },
            { key: 'taxonomy', label: '分类与标签', icon: 'folder' },
            { key: 'media', label: '媒体库', icon: 'image' }
          ] },
          { label: '站点', items: [
            { key: 'links', label: '友链', icon: 'link' },
            { key: 'projects', label: '项目', icon: 'code' },
            { key: 'subscriptions', label: '订阅管理', icon: 'card' },
            { key: 'timeline', label: '时间线', icon: 'clock' }
          ] },
          { label: '系统', items: [
            { key: 'settings', label: '设置', icon: 'settings' },
            { key: 'ai', label: 'AI 助手', icon: 'sparkles' },
            { key: 'security', label: '账号与安全', icon: 'shield' },
            { key: 'audit', label: '审计日志', icon: 'list' },
            { key: 'backups', label: '备份与导出', icon: 'archive' }
          ] }
        ]
      };
    },
    computed: {
      componentName: function () {
        var name = 'view-' + this.route.name;
        return window.AdminViews[name] ? name : 'view-dashboard';
      },
      title: function () { return (titles[this.route.name] || ['后台', ''])[0]; },
      crumb: function () { return (titles[this.route.name] || ['', ''])[1]; },
      siteURL: function () { return '/'; },
      activeKey: function () {
        if (this.route.name === 'post-edit') return 'posts';
        return this.route.name;
      },
      activeGroup: function () {
        var key = this.activeKey;
        return this.navGroups.filter(function (g) {
          return g.items.some(function (i) { return i.key === key; });
        })[0] || null;
      }
    },
    created: function () {
      var self = this;
      window.AdminAPI.state.onUnauth = function () {
        if (self.authed) {
          self.authed = false;
          self.loginError = '登录已过期，请重新登录';
          self.loadCaptcha();
        }
      };
      this.route = parseRoute();
      this.routeKey = location.hash || '#/dashboard';
      this.syncNavGroup();
      window.addEventListener('hashchange', function () {
        self.route = parseRoute();
        self.routeKey = location.hash || '#/dashboard';
        self.navOpen = false;
        self.syncNavGroup();
        window.scrollTo(0, 0);
      });
      this.init();
    },
    methods: {
      isNavOpen: function (label) {
        return this.openNav[label] === true;
      },
      toggleSidebar: function () {
        this.collapsed = !this.collapsed;
        try { localStorage.setItem('admin.sidebar', this.collapsed ? 'mini' : 'full'); } catch (e) {}
      },
      toggleNavGroup: function (label) {
        var next = Object.assign({}, this.openNav);
        next[label] = !next[label];
        this.openNav = next;
        try { localStorage.setItem('admin.navGroups', JSON.stringify(next)); } catch (e) {}
      },
      syncNavGroup: function () {
        var g = this.activeGroup;
        if (!g || this.openNav[g.label] !== undefined) return;
        var next = Object.assign({}, this.openNav);
        next[g.label] = true;
        this.openNav = next;
        try { localStorage.setItem('admin.navGroups', JSON.stringify(next)); } catch (e) {}
      },
      init: async function () {
        try {
          var s = await window.AdminAPI.get('/session');
          this.site = s.site || '';
          this.version = s.version || '';
          if (s.authenticated) {
            this.authed = true;
            this.user = s.username;
            window.AdminAPI.state.csrf = s.csrf;
            this.refreshPending();
          } else {
            this.loadCaptcha();
          }
        } catch (e) {
          this.loadCaptcha();
        } finally {
          this.initializing = false;
        }
      },
      loadCaptcha: async function () {
        try {
          var c = await window.AdminAPI.get('/captcha');
          this.captcha = { nonce: c.nonce, image: c.image };
          this.login.captcha_answer = '';
        } catch (e) {}
      },
      doLogin: async function () {
        this.loginError = '';
        this.logging = true;
        try {
          var res = await window.AdminAPI.post('/login', {
            username: this.login.username,
            password: this.login.password,
            code: this.login.code,
            captcha_nonce: this.captcha.nonce,
            captcha_answer: this.login.captcha_answer
          });
          window.AdminAPI.state.csrf = res.csrf;
          this.authed = true;
          this.user = res.username;
          this.login.password = '';
          this.login.code = '';
          this.needTotp = false;
          if (res.recovery_used) this.notify('已使用恢复码登录，剩余 ' + res.recovery_left + ' 个', 'error');
          this.notify('欢迎回来，' + res.username, 'ok');
          this.refreshPending();
        } catch (e) {
          this.loginError = e.message;
          if (e.data && e.data.need_totp) this.needTotp = true;
          this.loadCaptcha();
        } finally {
          this.logging = false;
        }
      },
      logout: async function () {
        try { await window.AdminAPI.post('/logout', {}); } catch (e) {}
        window.AdminAPI.state.csrf = '';
        this.authed = false;
        this.user = null;
        this.login.password = '';
        this.login.code = '';
        this.loadCaptcha();
      },
      refreshPending: async function () {
        try {
          var d = await window.AdminAPI.get('/dashboard');
          this.pending = (d.comments && d.comments.pending) || 0;
          if (d.stats) this.pending += d.stats.pending_links || 0;
        } catch (e) {}
      },
      navigate: function (path) {
        var target = '#/' + path;
        if (location.hash === target) {
          this.route = parseRoute();
          this.routeKey = target + ':' + Date.now();
        } else {
          location.hash = target;
        }
      },
      notify: function (msg, type) {
        var id = ++this.toastId;
        this.toasts.push({ id: id, msg: msg, type: type || '' });
        var self = this;
        setTimeout(function () {
          self.toasts = self.toasts.filter(function (t) { return t.id !== id; });
        }, 3200);
      }
    },
    template: `
      <div v-if="initializing" class="boot">正在连接后台…</div>

      <div v-else-if="!authed" class="login-page">
        <div class="login-card">
          <div class="login-brand">
            <div class="logo">Q</div>
            <div><strong>{{site || 'Quvyn Blog'}}</strong><span>内容管理后台</span></div>
          </div>
          <h1>登录</h1>
          <p class="sub">使用管理员账号进入后台</p>
          <div class="login-error" v-if="loginError">{{loginError}}</div>
          <div class="field"><label>用户名</label><input type="text" v-model="login.username" autocomplete="username" @keyup.enter="doLogin"></div>
          <div class="field" style="margin-top:12px"><label>密码</label><input type="password" v-model="login.password" autocomplete="current-password" @keyup.enter="doLogin"></div>
          <div class="field" v-if="needTotp" style="margin-top:12px"><label>动态验证码 / 恢复码</label><input type="text" v-model="login.code" placeholder="6 位数字，或 XXXX-XXXX 恢复码" @keyup.enter="doLogin"></div>
          <div class="captcha-row" style="margin-top:12px" v-if="captcha.image">
            <div class="field"><label>验证码</label><input type="text" v-model="login.captcha_answer" maxlength="4" placeholder="计算结果" @keyup.enter="doLogin"></div>
            <img :src="captcha.image" alt="验证码" title="点击刷新" @click="loadCaptcha">
          </div>
          <button class="btn btn-primary" style="width:100%;margin-top:18px;height:40px" :disabled="logging" @click="doLogin">{{logging ? '登录中…' : '登录后台'}}</button>
          <p class="login-tip">默认账号 admin / admin123，登录后请立即在「账号与安全」中修改</p>
        </div>
      </div>

      <div v-else class="shell" :class="{collapsed: collapsed}">
        <aside class="sidebar" :class="{open: navOpen}">
          <div class="side-brand"><div class="logo">Q</div><div class="brand-text"><strong>{{site || 'Quvyn Blog'}}</strong><span>管理后台 v{{version}}</span></div></div>
          <div class="side-nav">
            <div class="side-group" v-for="g in navGroups" :key="g.label">
              <button type="button" class="side-group-label" :class="{open: isNavOpen(g.label)}" @click="toggleNavGroup(g.label)">
                <span>{{g.label}}</span><span class="chev">›</span>
              </button>
              <div class="side-items" v-show="isNavOpen(g.label)">
                <a class="side-link" v-for="item in g.items" :key="item.key" :class="{active: activeKey===item.key}" :title="item.label" href="#" @click.prevent="navigate(item.key)">
                  <span class="ico" v-html="icons[item.icon]"></span>
                  <span class="label">{{item.label}}</span>
                  <span class="badge" v-if="item.badge && pending">{{pending}}</span>
                </a>
              </div>
            </div>
          </div>
          <div class="side-foot">
            <div class="avatar">{{(user || 'A').slice(0,1).toUpperCase()}}</div>
            <div class="brand-text"><strong>{{user}}</strong><span>管理员</span></div>
            <button @click="logout">退出</button>
          </div>
        </aside>

        <div class="main">
          <header class="topbar">
            <button class="icon-btn menu-toggle" @click="navOpen = !navOpen">☰</button>
            <button class="icon-btn collapse-btn" @click="toggleSidebar" :title="collapsed ? '展开侧栏' : '收起侧栏'">{{collapsed ? '»' : '«'}}</button>
            <div><h1>{{title}}</h1><div class="crumb">{{crumb}}</div></div>
            <div class="spacer"></div>
            <div class="top-actions">
              <a class="btn btn-sm" href="/" target="_blank">访问站点</a>
              <a class="icon-btn" href="#" title="写文章" @click.prevent="navigate('posts/edit/0')">＋</a>
            </div>
          </header>
          <div class="view">
            <component :is="componentName" :key="routeKey"></component>
          </div>
        </div>

        <div class="toast-wrap">
          <div class="toast" :class="t.type" v-for="t in toasts" :key="t.id">{{t.msg}}</div>
        </div>
      </div>
    `
  };

  var app = Vue.createApp(App);
  Object.keys(window.AdminViews).forEach(function (name) {
    app.component(name, window.AdminViews[name]);
  });
  app.mount('#app');
})();
