/* 后台视图组件（设置与系统） */
(function () {
  'use strict';
  var mixin = window.AdminMixin;
  var Views = window.AdminViews;

  /* ---------------- 设置 ---------------- */
  Views['view-settings'] = {
    mixins: [mixin],
    data: function () {
      return {
        groups: [], fields: [], values: {}, group: '', loading: true, saving: false, mailTo: '', navItems: []
      };
    },
    mounted: function () { this.init(); },
    computed: {
      currentFields: function () { return this.fields.filter(function (f) { return f.group === this.group; }, this); },
      toggleFields: function () { return this.currentFields.filter(function (f) { return f.type === 'bool'; }); },
      basicFields: function () { return this.currentFields.filter(function (f) { return f.type !== 'bool'; }); },
      currentGroup: function () { return this.groups.filter(function (g) { return g.key === this.group; }, this)[0] || null; }
    },
    methods: {
      init: async function () {
        this.loading = true;
        try {
          var schema = await this.api().get('/schema');
          this.groups = schema.groups || [];
          this.fields = schema.fields || [];
          var vals = await this.api().get('/settings');
          this.values = vals.values || {};
          this.loadNavItems();
          var wanted = this.$root.route.params.group;
          this.group = wanted && this.groups.some(function (g) { return g.key === wanted; }) ? wanted : (this.groups[0] ? this.groups[0].key : '');
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      selectGroup: function (key) {
        this.group = key;
      },
      has: function (key) {
        return this.currentFields.some(function (f) { return f.key === key; });
      },
      loadNavItems: function () {
        var raw = this.values['nav_custom'];
        var list = [];
        if (raw) {
          try { list = JSON.parse(raw) || []; } catch (e) { list = []; }
        }
        this.navItems = (Array.isArray(list) ? list : []).map(function (n) {
          return { label: n.label || '', url: n.url || '', icon: n.icon || 'link', new_tab: !!n.new_tab };
        });
      },
      addNav: function () { this.navItems.push({ label: '', url: '', icon: 'link', new_tab: false }); },
      removeNav: function (i) { this.navItems.splice(i, 1); },
      moveNav: function (i, step) {
        var j = i + step;
        if (j < 0 || j >= this.navItems.length) return;
        var tmp = this.navItems[i];
        this.navItems[i] = this.navItems[j];
        this.navItems[j] = tmp;
      },
      setBool: function (key, checked) { this.values[key] = checked ? '1' : '0'; },
      save: async function () {
        var payload = {};
        var fields = this.currentFields;
        for (var i = 0; i < fields.length; i++) {
          var f = fields[i];
          if (f.key === 'nav_custom') {
            payload[f.key] = JSON.stringify(this.navItems.filter(function (n) { return n.label.trim() && n.url.trim(); }));
            continue;
          }
          var v = this.values[f.key] == null ? '' : String(this.values[f.key]);
          if (f.type === 'json' && v.trim() !== '') {
            try { JSON.parse(v); }
            catch (err) { this.notify(f.label + ' 不是合法 JSON', 'error'); return; }
          }
          payload[f.key] = v;
        }
        this.saving = true;
        try {
          await this.api().put('/settings', payload);
          this.notify('设置已保存', 'ok');
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.saving = false; }
      },
      testMail: async function () {
        try { var res = await this.api().post('/mail/test', { to: this.mailTo }); this.notify(res.message || '已发送', 'ok'); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      pluginAction: async function (kind) {
        try {
          if (kind === 'bark') { var b = await this.api().post('/bark/test', {}); this.notify(b.message, 'ok'); }
          if (kind === 'oss') { var o = await this.api().post('/oss/test', {}); this.notify(o.message, 'ok'); }
          if (kind === 'oss-migrate') { var m = await this.api().post('/oss/migrate', {}); this.notify(m.message, 'ok'); }
          if (kind === 'cache') { await this.api().post('/cache/clear', {}); this.notify('缓存已清空', 'ok'); }
        } catch (e) { this.notify(e.message, 'error'); }
      }
    },
    template: `<div v-if="loading" class="loading">加载中…</div>
    <div v-else class="settings-layout">
      <aside class="settings-nav">
        <button type="button" v-for="g in groups" :key="g.key" :class="{active: group===g.key}" @click="selectGroup(g.key)">{{g.name}}</button>
      </aside>
      <div class="card settings-card">
        <div class="card-head settings-head">
          <div class="settings-title"><h2>{{currentGroup ? currentGroup.name : '设置'}}</h2><div class="cell-sub">{{currentGroup ? currentGroup.intro : ''}}</div></div>
          <div class="spacer"></div>
          <button class="btn btn-sm" v-if="has('bark_enabled')" @click="pluginAction('bark')">测试推送</button>
          <button class="btn btn-sm" v-if="has('oss_enabled')" @click="pluginAction('oss')">测试连接</button>
          <button class="btn btn-sm" v-if="has('oss_enabled')" @click="pluginAction('oss-migrate')">迁移历史文件</button>
          <button class="btn btn-sm" v-if="has('cache_enabled')" @click="pluginAction('cache')">清空缓存</button>
          <button class="btn btn-primary" :disabled="saving" @click="save">{{saving ? '保存中…' : '保存设置'}}</button>
        </div>
        <div class="card-body settings-body">
          <div v-if="toggleFields.length" class="toggle-grid">
            <label class="toggle-tile" v-for="f in toggleFields" :key="f.key">
              <span class="toggle-text"><strong>{{f.label}}</strong><em v-if="f.help">{{f.help}}</em></span>
              <input type="checkbox" :checked="values[f.key]==='1'" @change="setBool(f.key, $event.target.checked)">
              <span class="toggle-track"></span>
            </label>
          </div>
          <div class="form-grid compact" v-if="basicFields.length">
            <div class="field" v-for="f in basicFields" :key="f.key" :class="{full: f.wide || f.type==='textarea' || f.type==='json'}">
              <label>{{f.label}}</label>
              <div v-if="f.key==='nav_custom'" class="nav-editor">
                <div class="nav-editor-row" v-for="(n,i) in navItems" :key="i">
                  <input type="text" v-model="n.label" placeholder="名称">
                  <input type="text" v-model="n.url" placeholder="/path 或 https://">
                  <input type="text" v-model="n.icon" placeholder="图标 link">
                  <label class="switch nav-editor-tab"><input type="checkbox" v-model="n.new_tab"><span class="track"></span>新窗口</label>
                  <button type="button" class="btn btn-sm" @click="moveNav(i,-1)">↑</button>
                  <button type="button" class="btn btn-sm" @click="moveNav(i,1)">↓</button>
                  <button type="button" class="btn btn-sm btn-danger" @click="removeNav(i)">删除</button>
                </div>
                <div v-if="!navItems.length" class="cell-sub">还没有自定义导航项，导航将只显示内置入口。</div>
                <button type="button" class="btn btn-sm" style="margin-top:8px" @click="addNav">添加导航项</button>
              </div>
              <select v-else-if="f.type==='select'" v-model="values[f.key]"><option v-for="o in f.options" :key="o.value" :value="o.value">{{o.label}}</option></select>
              <textarea v-else-if="f.type==='textarea' || f.type==='json'" v-model="values[f.key]" :rows="f.type==='json' ? 4 : 5" :style="f.type==='json' ? 'font-family:var(--mono);font-size:12px' : ''"></textarea>
              <input v-else-if="f.type==='password'" type="password" v-model="values[f.key]">
              <input v-else-if="f.type==='number'" type="number" v-model="values[f.key]">
              <input v-else type="text" v-model="values[f.key]">
              <span class="help" v-if="f.help">{{f.help}}</span>
            </div>
          </div>
          <div v-if="!toggleFields.length && !basicFields.length" class="empty">该分组暂无设置</div>
          <div v-if="has('smtp_host')" class="hint-box" style="margin-top:16px;display:flex;gap:8px;align-items:center">
            <input type="text" v-model="mailTo" placeholder="收件邮箱，留空使用通知收件人" style="flex:1;padding:8px 10px;border:1px solid var(--line-strong);border-radius:8px">
            <button class="btn btn-sm" @click="testMail">发送测试邮件</button>
          </div>
          <div v-if="has('theme_preset')" class="hint-box" style="margin-top:16px">主题预设会在保存时展开为具体参数：选择「自定义」后，下方强调色、圆角等设置才会生效。</div>
          <div v-if="has('nav_custom')" class="hint-box" style="margin-top:16px">导航分「内容 / 发现 / 友邻 / 关于本站」四组，自定义项会追加在导航末尾，可上下调整顺序。</div>
          <div v-if="has('feed_mode')" class="hint-box" style="margin-top:16px">RSS 地址 <code>/feed.xml</code>，Atom 地址 <code>/atom.xml</code>；全文模式会在阅读器中输出完整 HTML。</div>
          <div v-if="has('bark_enabled')" class="hint-box" style="margin-top:16px">Bark 已内置到站点，无需安装插件。支持 Bark V2 接口；安全事件会忽略静默时段并响铃。保存后点击右上角「测试推送」。</div>
          <div v-if="has('oss_enabled')" class="hint-box" style="margin-top:16px">兼容 S3 协议（AWS SigV4）。启用后新上传文件会自动同步，历史文件可点击「迁移历史文件」。</div>
          <div v-if="has('cache_enabled')" class="hint-box" style="margin-top:16px">仅缓存匿名访客的 GET 页面，登录后台或提交评论后不会命中缓存；发布内容会自动清空。</div>
        </div>
      </div>
    </div>`
  };

  /* ---------------- AI 助手 ---------------- */
  Views['view-ai'] = {
    mixins: [mixin],
    data: function () {
      return { messages: [{ role: 'assistant', content: '你好，我是博客后台的 AI 助手。可以帮你梳理评论、起草文章或解释站点数据。' }], input: '', sending: false, logs: [], total: 0 };
    },
    mounted: function () { this.loadLogs(); },
    methods: {
      loadLogs: async function () {
        try {
          var res = await this.api().get('/ai/logs');
          this.logs = res.items || [];
          this.total = res.total || 0;
        } catch (e) { this.notify(e.message, 'error'); }
      },
      send: async function () {
        var text = this.input.trim();
        if (!text || this.sending) return;
        this.messages.push({ role: 'user', content: text });
        this.input = '';
        this.sending = true;
        this.scrollBottom();
        try {
          var history = this.messages.filter(function (m) { return m.role !== 'system'; }).map(function (m) { return { role: m.role, content: m.content }; });
          var res = await this.api().post('/ai/chat', { messages: history });
          this.messages.push({ role: 'assistant', content: res.reply || '（空回复）', tools: res.tools || [] });
          this.loadLogs();
        } catch (e) {
          this.messages.push({ role: 'assistant', content: '请求失败：' + e.message });
        } finally {
          this.sending = false;
          this.scrollBottom();
        }
      },
      scrollBottom: function () {
        var el = this.$refs.chatMessages;
        this.$nextTick(function () { if (el) el.scrollTop = el.scrollHeight; });
      },
      usePrompt: function (p) { this.input = p; this.send(); }
    },
    template: `<div class="chat">
      <div class="card chat-window">
        <div class="card-head"><h2>AI 助手</h2><div class="spacer"></div><button class="btn btn-sm" @click="messages=messages.slice(0,1)">清空对话</button></div>
        <div class="chat-messages" ref="chatMessages">
          <div class="chat-msg" :class="m.role" v-for="(m,i) in messages" :key="i">
            <div>
              <div class="bubble">{{m.content}}</div>
              <div class="chat-tools" v-if="m.tools && m.tools.length">
                <span class="chat-tool" :class="t.ok ? 'ok' : 'err'" v-for="(t,j) in m.tools" :key="j" :title="t.args + ' → ' + t.result">{{t.name}} · {{t.ok ? '成功' : '失败'}}</span>
              </div>
            </div>
          </div>
          <div class="chat-msg assistant" v-if="sending"><div class="bubble">正在思考…</div></div>
        </div>
        <div class="chat-input">
          <textarea v-model="input" @keydown.enter.exact.prevent="send" placeholder="问点什么，Enter 发送，Shift+Enter 换行"></textarea>
          <button class="btn btn-primary" :disabled="sending" @click="send">发送</button>
        </div>
        <div style="padding:0 14px 4px"><div class="quick-prompts">
          <button @click="usePrompt('用工具看一下站点统计和待审核评论')">站点概况</button>
          <button @click="usePrompt('列出最新 5 篇文章')">最近文章</button>
          <button @click="usePrompt('帮我想 5 个技术博客选题')">想选题</button>
          <button @click="usePrompt('写一篇 800 字的技术文章并保存为草稿')">起草文章</button>
          <button @click="usePrompt('把待审核的评论都通过')">批量审核</button>
        </div></div>
        <div style="padding:0 14px 6px"><div class="cell-sub" style="font-size:11.5px">AI 可以直接读写站点内容，执行结果会显示在气泡下方。</div></div>
      </div>
      <div class="stack">
        <div class="card">
          <div class="card-head"><h2>调用记录</h2><div class="spacer"></div><span class="cell-sub">{{total}} 条</span></div>
          <div class="card-body" style="max-height:320px;overflow-y:auto;padding:8px 12px">
            <div v-for="l in logs" :key="l.id" style="padding:8px 0;border-bottom:1px solid var(--line)">
              <div style="display:flex;gap:6px;align-items:center"><span class="badge" :class="l.ok?'ok':'danger'">{{l.scene}}</span><span class="cell-sub">{{fmtDate(l.created_at)}}</span></div>
              <div class="cell-sub" style="margin-top:3px">{{l.verdict || l.reply}}</div>
            </div>
            <div v-if="!logs.length" class="empty">还没有调用记录</div>
          </div>
        </div>
        <div class="card card-pad">
          <div class="hint-box">AI 需要在设置中配置模型（API Key、Base URL、模型名）。评论审核与自动回复也在这里控制。</div>
          <button class="btn" style="margin-top:10px;width:100%" @click="go('settings/system')">打开 AI 设置</button>
        </div>
      </div>
    </div>`
  };

  /* ---------------- 安全 ---------------- */
  Views['view-security'] = {
    mixins: [mixin],
    data: function () {
      return {
        info: null, loading: true, busy: '',
        pwd: { current: '', next: '' }, name: { username: '', password: '' },
        totp: { secret: '', uri: '', code: '', password: '' }, recoveryCodes: []
      };
    },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          this.info = await this.api().get('/security');
          this.name.username = this.info.username;
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      changePassword: async function () {
        if (this.pwd.next.length < 8) { this.notify('新密码至少 8 位', 'error'); return; }
        this.busy = 'pwd';
        try {
          await this.api().post('/security/password', { current: this.pwd.current, new: this.pwd.next });
          this.notify('密码已更新', 'ok');
          this.pwd = { current: '', next: '' };
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.busy = ''; }
      },
      changeUsername: async function () {
        this.busy = 'name';
        try {
          await this.api().post('/security/username', { username: this.name.username, password: this.name.password });
          this.notify('用户名已更新', 'ok');
          this.name.password = '';
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.busy = ''; }
      },
      setupTOTP: async function () {
        try {
          var res = await this.api().post('/security/totp/setup', {});
          this.totp.secret = res.secret;
          this.totp.uri = res.uri;
        } catch (e) { this.notify(e.message, 'error'); }
      },
      enableTOTP: async function () {
        try {
          var res = await this.api().post('/security/totp/enable', { secret: this.totp.secret, code: this.totp.code });
          this.recoveryCodes = res.recovery_codes || [];
          this.notify('双因子已启用，请保存恢复码', 'ok');
          this.totp = { secret: '', uri: '', code: '', password: '' };
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      disableTOTP: async function () {
        if (!this.totp.password) { this.notify('请输入密码', 'error'); return; }
        try {
          await this.api().post('/security/totp/disable', { password: this.totp.password });
          this.notify('双因子已关闭', 'ok');
          this.totp.password = '';
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      regenRecovery: async function () {
        if (!this.totp.password) { this.notify('请输入密码', 'error'); return; }
        try {
          var res = await this.api().post('/security/recovery', { password: this.totp.password });
          this.recoveryCodes = res.recovery_codes || [];
          this.notify('恢复码已重新生成', 'ok');
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      }
    },
    template: `<div v-if="loading" class="loading">加载中…</div>
    <div v-else class="stack">
      <div class="grid-2-even">
        <div class="card card-pad">
          <div class="section-title"><h2>修改密码</h2></div>
          <div class="field"><label>当前密码</label><input type="password" v-model="pwd.current"></div>
          <div class="field" style="margin-top:12px"><label>新密码</label><input type="password" v-model="pwd.next" placeholder="至少 8 位"></div>
          <button class="btn btn-primary" style="margin-top:14px" :disabled="busy==='pwd'" @click="changePassword">更新密码</button>
        </div>
        <div class="card card-pad">
          <div class="section-title"><h2>管理员账号</h2></div>
          <div class="field"><label>用户名</label><input type="text" v-model="name.username"></div>
          <div class="field" style="margin-top:12px"><label>当前密码（验证）</label><input type="password" v-model="name.password"></div>
          <button class="btn" style="margin-top:14px" :disabled="busy==='name'" @click="changeUsername">更新用户名</button>
          <div class="hint-box" style="margin-top:14px">后台入口：/{{info.admin_path}}/ · 修改入口请到「设置 → 账号与安全」，重启后生效。</div>
        </div>
      </div>

      <div class="card card-pad">
        <div class="section-title"><h2>双因子登录（TOTP）</h2><div class="spacer"></div><span class="badge" :class="info.totp_enabled ? 'ok' : 'warn'">{{info.totp_enabled ? '已启用' : '未启用'}}</span></div>
        <div v-if="!info.totp_enabled">
          <p class="cell-sub" style="margin-bottom:12px">推荐使用 1Password / Authy / Google Authenticator 等应用扫描或手动添加密钥。</p>
          <button class="btn btn-primary" @click="setupTOTP" v-if="!totp.secret">生成密钥</button>
          <div v-if="totp.secret" style="margin-top:14px">
            <div class="hint-box" style="word-break:break-all"><strong>密钥：</strong>{{totp.secret}}<br><span style="font-size:11px">{{totp.uri}}</span></div>
            <div class="field" style="margin-top:12px;max-width:260px"><label>输入 6 位动态验证码</label><input type="text" v-model="totp.code" maxlength="6"></div>
            <button class="btn btn-primary" style="margin-top:12px" @click="enableTOTP">启用双因子</button>
          </div>
        </div>
        <div v-else>
          <p class="cell-sub">剩余恢复码：{{info.recovery_left}} 个</p>
          <div class="form-grid" style="margin-top:12px;max-width:520px">
            <div class="field"><label>密码（关闭 / 重生成恢复码）</label><input type="password" v-model="totp.password"></div>
            <div class="field" style="justify-content:flex-end;flex-direction:row;gap:8px;align-items:flex-end"><button class="btn btn-danger" @click="disableTOTP">关闭双因子</button><button class="btn" @click="regenRecovery">重生成恢复码</button></div>
          </div>
        </div>
        <div v-if="recoveryCodes.length" class="hint-box" style="margin-top:16px">
          <strong>恢复码（只显示一次，请立即保存）：</strong>
          <div style="display:grid;grid-template-columns:repeat(4,1fr);gap:6px;margin-top:8px;font-family:var(--mono)"><span v-for="c in recoveryCodes" :key="c">{{c}}</span></div>
        </div>
      </div>
    </div>`
  };

  /* ---------------- 审计 ---------------- */
  Views['view-audit'] = {
    mixins: [mixin],
    data: function () { return { items: [], total: 0, page: 1, action: '', q: '', from: '', to: '', loading: true }; },
    mounted: function () { this.load(); },
    computed: {
      exportUrl: function () {
        return this.api().raw('/audit.csv?action=' + encodeURIComponent(this.action) + '&q=' + encodeURIComponent(this.q) + '&from=' + this.from + '&to=' + this.to);
      }
    },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          var res = await this.api().get('/audit?page=' + this.page + '&action=' + encodeURIComponent(this.action) + '&q=' + encodeURIComponent(this.q) + '&from=' + this.from + '&to=' + this.to);
          this.items = res.items || [];
          this.total = res.total || 0;
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      }
    },
    template: `<div class="card">
      <div class="toolbar">
        <div class="search"><input v-model="q" @keyup.enter="page=1;load()" placeholder="搜索详情 / 对象"></div>
        <select v-model="action" @change="page=1;load()" style="height:36px;border:1px solid var(--line-strong);border-radius:9px;padding:0 10px">
          <option value="">全部动作</option><option value="login">登录</option><option value="login_fail">登录失败</option><option value="post_create">新建文章</option><option value="post_update">更新文章</option><option value="settings_update">更新设置</option><option value="comment_approve">通过评论</option><option value="backup_create">创建备份</option>
        </select>
        <input type="date" v-model="from" style="height:36px;border:1px solid var(--line-strong);border-radius:9px;padding:0 10px">
        <input type="date" v-model="to" style="height:36px;border:1px solid var(--line-strong);border-radius:9px;padding:0 10px">
        <button class="btn" @click="page=1;load()">筛选</button>
        <div class="spacer"></div>
        <a class="btn btn-sm" :href="exportUrl" target="_blank">导出 CSV</a>
      </div>
      <div v-if="loading" class="loading">加载中…</div>
      <div v-else class="table-wrap"><table><thead><tr><th>时间</th><th>操作者</th><th>动作</th><th>对象</th><th>详情</th><th>IP</th></tr></thead><tbody>
        <tr v-for="a in items" :key="a.id"><td class="cell-sub">{{fmtDate(a.created_at)}}</td><td>{{a.actor}}</td><td><span class="badge info">{{a.action}}</span></td><td class="cell-sub">{{a.target_type}} {{a.target_id || ''}}</td><td>{{a.detail}}</td><td class="cell-sub">{{a.ip}}</td></tr>
        <tr v-if="!items.length"><td colspan="6" class="empty">没有审计记录</td></tr>
      </tbody></table></div>
      <div class="pager"><span>共 {{total}} 条</span><button class="btn btn-sm" :disabled="page<=1" @click="page--;load()">上一页</button><span>{{page}}</span><button class="btn btn-sm" :disabled="items.length<30" @click="page++;load()">下一页</button></div>
    </div>`
  };

  /* ---------------- 备份 ---------------- */
  Views['view-backups'] = {
    mixins: [mixin],
    data: function () { return { items: [], loading: true, busy: false }; },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try { var res = await this.api().get('/backups'); this.items = res.items || []; }
        catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      create: async function () {
        this.busy = true;
        try { await this.api().post('/backups', {}); this.notify('备份已创建', 'ok'); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
        finally { this.busy = false; }
      },
      remove: async function (b) {
        if (!confirm('删除备份 ' + b.name + '？')) return;
        try { await this.api().del('/backups?name=' + encodeURIComponent(b.name)); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      downloadUrl: function (b) { return this.api().raw('/backups/download?name=' + encodeURIComponent(b.name)); },
      exportUrl: function (format) { return this.api().raw('/export?format=' + format); }
    },
    template: `<div class="stack">
      <div class="card">
        <div class="toolbar">
          <h2 style="font-size:15px">数据备份</h2><div class="spacer"></div>
          <button class="btn" @click="create" :disabled="busy">创建备份</button>
          <a class="btn" :href="exportUrl('json')" target="_blank">导出 JSON</a>
          <a class="btn" :href="exportUrl('md')" target="_blank">导出 Markdown</a>
        </div>
        <div v-if="loading" class="loading">加载中…</div>
        <div v-else class="table-wrap"><table><thead><tr><th>文件名</th><th>大小</th><th>时间</th><th></th></tr></thead><tbody>
          <tr v-for="b in items" :key="b.name"><td>{{b.name}}</td><td>{{fmtSize(b.size)}}</td><td class="cell-sub">{{b.time}}</td><td><div class="cell-actions"><a class="btn-link" :href="downloadUrl(b)">下载</a><button class="btn-link danger" @click="remove(b)">删除</button></div></td></tr>
          <tr v-if="!items.length"><td colspan="4" class="empty">还没有备份</td></tr>
        </tbody></table></div>
      </div>
      <div class="card card-pad">
        <div class="hint-box">SQLite 备份使用 VACUUM INTO 生成一致性快照；JSON / Markdown 导出适合迁移到其它系统。备份文件存放在 data/backups。</div>
      </div>
    </div>`
  };
})();
