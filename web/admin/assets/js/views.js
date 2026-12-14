/* 后台视图组件 */
(function () {
  'use strict';

  var mixin = {
    methods: {
      api: function () { return window.AdminAPI; },
      go: function (path) { this.$root.navigate(path); },
      notify: function (msg, type) { this.$root.notify(msg, type); },
      fmtDate: function (s) { return (s || '').slice(0, 16); },
      fmtSize: function (n) {
        n = Number(n || 0);
        if (n < 1024) return n + ' B';
        if (n < 1048576) return (n / 1024).toFixed(1) + ' KB';
        if (n < 1073741824) return (n / 1048576).toFixed(1) + ' MB';
        return (n / 1073741824).toFixed(2) + ' GB';
      },
      statusText: function (s) {
        return { published: '已发布', draft: '草稿', hidden: '隐藏', pending: '待审核', approved: '已通过', rejected: '已拒绝', all: '全部' }[s] || s;
      },
      statusClass: function (s) {
        return { published: 'ok', approved: 'ok', draft: 'warn', pending: 'warn', hidden: 'info', rejected: 'danger' }[s] || '';
      },
      toggleInArray: function (arr, id) {
        var i = arr.indexOf(id);
        if (i >= 0) arr.splice(i, 1); else arr.push(id);
      },
      copyText: function (text) {
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(function () {});
        }
      }
    }
  };
  window.AdminMixin = mixin;

  var Views = window.AdminViews = {};

  Views['admin-modal'] = {
    props: { title: String, wide: Boolean },
    emits: ['close'],
    template: `<div class="modal-mask" @click.self="$emit('close')">
      <div class="modal" :class="{wide: wide}">
        <div class="modal-head"><h3>{{title}}</h3><div class="spacer"></div><button class="icon-btn" @click="$emit('close')">✕</button></div>
        <div class="modal-body"><slot></slot></div>
        <div class="modal-foot"><slot name="foot"></slot></div>
      </div>
    </div>`
  };

  /* ---------------- 仪表盘 ---------------- */
  Views['view-dashboard'] = {
    mixins: [mixin],
    data: function () { return { data: null, loading: true }; },
    mounted: function () { this.load(); },
    computed: {
      cards: function () {
        if (!this.data) return [];
        var s = this.data.stats || {};
        var c = this.data.comments || {};
        return [
          { label: '文章', value: s.posts || 0, hint: '已发布 ' + (s.posts || 0) + ' 篇', tint: 'rgba(79,140,255,.12)' },
          { label: '评论', value: s.comments || 0, hint: '待审核 ' + (c.pending || 0) + ' 条', tint: 'rgba(34,160,107,.12)' },
          { label: '累计浏览', value: s.views || 0, hint: '全部文章', tint: 'rgba(217,131,36,.12)' },
          { label: '友链 / 项目', value: (s.links || 0) + ' / ' + (s.projects || 0), hint: '待审友链 ' + (s.pending_links || 0), tint: 'rgba(139,123,255,.12)' },
          { label: '瞬间', value: s.moments || 0, hint: '碎片记录', tint: 'rgba(217,131,36,.12)' }
        ];
      }
    },
    methods: {
      load: async function () {
        this.loading = true;
        try { this.data = await this.api().get('/dashboard'); }
        catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      }
    },
    template: `<div class="stack">
      <div v-if="loading" class="loading">加载中…</div>
      <template v-else-if="data">
        <div class="stats">
          <div class="stat" v-for="c in cards" :key="c.label" :style="{'--tint': c.tint}">
            <div class="label">{{c.label}}</div><div class="value">{{c.value}}</div><div class="hint">{{c.hint}}</div>
          </div>
        </div>
        <div class="grid-2">
          <div class="card">
            <div class="card-head"><h2>最近评论</h2><div class="spacer"></div><button class="btn btn-sm" @click="go('comments')">全部评论</button></div>
            <div class="table-wrap"><table><thead><tr><th>作者</th><th>内容</th><th>时间</th><th>状态</th></tr></thead><tbody>
              <tr v-for="c in data.recent" :key="c.id">
                <td><strong>{{c.author}}</strong><div class="cell-sub">{{c.ip_location || c.ua_label}}</div></td>
                <td><span class="cell-title">{{c.content}}</span></td>
                <td class="cell-sub">{{fmtDate(c.created_at)}}</td>
                <td><span class="badge" :class="statusClass(c.status)">{{statusText(c.status)}}</span></td>
              </tr>
              <tr v-if="!data.recent || !data.recent.length"><td colspan="4" class="empty">暂无评论</td></tr>
            </tbody></table></div>
          </div>
          <div class="stack">
            <div class="card">
              <div class="card-head"><h2>最近文章</h2><div class="spacer"></div><button class="btn btn-sm" @click="go('posts')">管理</button></div>
              <div class="card-body" style="padding:8px 12px">
                <div v-for="p in data.recent_posts" :key="p.id" class="dash-post">
                  <a href="#" @click.prevent="go('posts/edit/' + p.id)">{{p.title}}</a>
                  <span>{{fmtDate(p.updated_at)}}</span>
                </div>
                <div v-if="!data.recent_posts || !data.recent_posts.length" class="empty">暂无文章</div>
              </div>
            </div>
            <div class="card">
              <div class="card-head"><h2>系统信息</h2></div>
              <div class="card-body kv">
                <div><span>数据库</span><strong>{{fmtSize(data.db_size)}}</strong></div>
                <div><span>页面缓存</span><strong>{{data.cache_files}} 个 / {{fmtSize(data.cache_size)}}</strong></div>
                <div><span>Go 版本</span><strong>{{data.go_version}}</strong></div>
                <div><span>Bark 推送</span><strong>{{data.bark_enabled ? '已启用' : '未启用'}}</strong></div>
                <div><span>AI 助手</span><strong>{{data.ai_enabled ? '已启用' : '未启用'}}</strong></div>
              </div>
            </div>
          </div>
        </div>
        <div class="card">
          <div class="card-head"><h2>最近操作</h2><div class="spacer"></div><button class="btn btn-sm" @click="go('audit')">审计日志</button></div>
          <div class="table-wrap"><table><thead><tr><th>时间</th><th>操作者</th><th>动作</th><th>详情</th></tr></thead><tbody>
            <tr v-for="a in data.audits" :key="a.id"><td class="cell-sub">{{fmtDate(a.created_at)}}</td><td>{{a.actor}}</td><td><span class="badge info">{{a.action}}</span></td><td>{{a.detail}}</td></tr>
            <tr v-if="!data.audits || !data.audits.length"><td colspan="4" class="empty">暂无记录</td></tr>
          </tbody></table></div>
        </div>
      </template>
    </div>`
  };

  /* ---------------- 文章列表 ---------------- */
  Views['view-posts'] = {
    mixins: [mixin],
    data: function () {
      return { items: [], total: 0, page: 1, per: 15, status: 'all', q: '', loading: true, selected: [] };
    },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          var url = this.status === 'trash' ? '/posts/trash' : '/posts?status=' + this.status + '&page=' + this.page + '&per_page=' + this.per + '&q=' + encodeURIComponent(this.q);
          var res = await this.api().get(url);
          this.items = res.items || [];
          this.total = res.total || 0;
          this.selected = [];
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      switchTab: function (s) { this.status = s; this.page = 1; this.load(); },
      batch: async function (action) {
        if (!this.selected.length) return;
        if ((action === 'trash' || action === 'purge') && !confirm('确定要执行该操作吗？')) return;
        try {
          await this.api().post('/posts/batch', { action: action, ids: this.selected });
          this.notify('操作完成', 'ok');
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      remove: async function (p) {
        if (!confirm('将《' + p.title + '》移入回收站？')) return;
        try { await this.api().del('/posts/' + p.id); this.notify('已移入回收站', 'ok'); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      edit: function (p) { this.go('posts/edit/' + p.id); },
      create: function () { this.go('posts/edit/0'); },
      allChecked: function () { return this.items.length > 0 && this.selected.length === this.items.length; },
      toggleAll: function () { this.selected = this.allChecked() ? [] : this.items.map(function (p) { return p.id; }); },
      pages: function () { return Math.max(1, Math.ceil(this.total / this.per)); }
    },
    template: `<div class="card">
      <div class="toolbar">
        <div class="tabs">
          <button class="tab" :class="{active: status==='all'}" @click="switchTab('all')">全部</button>
          <button class="tab" :class="{active: status==='published'}" @click="switchTab('published')">已发布</button>
          <button class="tab" :class="{active: status==='draft'}" @click="switchTab('draft')">草稿</button>
          <button class="tab" :class="{active: status==='hidden'}" @click="switchTab('hidden')">隐藏</button>
          <button class="tab" :class="{active: status==='trash'}" @click="switchTab('trash')">回收站</button>
        </div>
        <div class="spacer"></div>
        <div class="search"><input v-model="q" @keyup.enter="page=1;load()" placeholder="搜索标题或正文"><span class="cell-sub">Enter</span></div>
        <button class="btn" @click="load">刷新</button>
        <button class="btn btn-primary" @click="create">写文章</button>
      </div>
      <div class="batchbar" v-if="selected.length">
        已选择 {{selected.length}} 项
        <button class="btn btn-sm" v-if="status!=='trash'" @click="batch('publish')">发布</button>
        <button class="btn btn-sm" v-if="status!=='trash'" @click="batch('draft')">设为草稿</button>
        <button class="btn btn-sm" v-if="status!=='trash'" @click="batch('featured')">精选</button>
        <button class="btn btn-sm btn-danger" v-if="status!=='trash'" @click="batch('trash')">移入回收站</button>
        <button class="btn btn-sm" v-if="status==='trash'" @click="batch('restore')">恢复</button>
        <button class="btn btn-sm btn-danger" v-if="status==='trash'" @click="batch('purge')">彻底删除</button>
      </div>
      <div v-if="loading" class="loading">加载中…</div>
      <div v-else class="table-wrap">
        <table>
          <thead><tr><th style="width:34px"><input class="check" type="checkbox" :checked="allChecked()" @change="toggleAll"></th><th>标题</th><th>分类</th><th>状态</th><th>浏览</th><th>评论</th><th>更新</th><th></th></tr></thead>
          <tbody>
            <tr v-for="p in items" :key="p.id">
              <td><input class="check" type="checkbox" :value="p.id" v-model="selected"></td>
              <td><a class="cell-title" href="#" @click.prevent="edit(p)">{{p.title}}</a><div class="cell-sub">/post/{{p.id}} · {{p.slug}}</div></td>
              <td>{{p.category_name || '—'}}</td>
              <td><span class="badge" :class="statusClass(p.status)">{{statusText(p.status)}}</span><span v-if="p.featured" class="badge purple" style="margin-left:4px">精选</span></td>
              <td>{{p.views}}</td>
              <td>{{p.comment_count}}</td>
              <td class="cell-sub">{{fmtDate(p.updated_at)}}</td>
              <td><div class="cell-actions"><button class="btn-link" @click="edit(p)">编辑</button><button class="btn-link danger" @click="remove(p)">删除</button></div></td>
            </tr>
            <tr v-if="!items.length"><td colspan="8" class="empty"><strong>没有文章</strong>写一篇新的，或者切换筛选条件</td></tr>
          </tbody>
        </table>
      </div>
      <div class="pager">
        <span>共 {{total}} 篇</span>
        <button class="btn btn-sm" :disabled="page<=1" @click="page--;load()">上一页</button>
        <span>{{page}} / {{pages()}}</span>
        <button class="btn btn-sm" :disabled="page>=pages()" @click="page++;load()">下一页</button>
      </div>
    </div>`
  };

  /* ---------------- 文章编辑 ---------------- */
  Views['view-post-edit'] = {
    mixins: [mixin],
    data: function () {
      return {
        id: 0, loading: true, saving: false, categories: [], preview: '', showPreview: false,
        form: { title: '', slug: '', content: '', excerpt: '', cover: '', tags: [], status: 'published', featured: false, allow_comment: true, category_id: '', created_at: '' }
      };
    },
    computed: {
      tagsText: {
        get: function () { return (this.form.tags || []).join(', '); },
        set: function (v) { this.form.tags = v.split(',').map(function (t) { return t.trim(); }).filter(Boolean); }
      }
    },
    mounted: function () {
      this.id = parseInt(this.$root.route.params.id || '0', 10) || 0;
      this.init();
    },
    methods: {
      init: async function () {
        this.loading = true;
        try {
          var cats = await this.api().get('/categories');
          this.categories = cats.items || [];
          if (this.id) {
            var p = await this.api().get('/posts/' + this.id);
            this.form = {
              title: p.title, slug: p.slug, content: p.content, excerpt: p.excerpt, cover: p.cover,
              tags: p.tags || [], status: p.status, featured: !!p.featured, allow_comment: !!p.allow_comment,
              category_id: p.category_id || '', created_at: p.created_at
            };
          }
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      save: async function (status) {
        if (!this.form.title.trim()) { this.notify('请填写标题', 'error'); return; }
        if (status) this.form.status = status;
        this.saving = true;
        try {
          var payload = Object.assign({}, this.form, { category_id: parseInt(this.form.category_id || '0', 10) || 0 });
          if (this.id) await this.api().put('/posts/' + this.id, payload);
          else {
            var res = await this.api().post('/posts', payload);
            this.id = res.id;
          }
          this.notify('已保存', 'ok');
          this.go('posts');
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.saving = false; }
      },
      doPreview: async function () {
        try {
          var res = await this.api().post('/preview', { content: this.form.content });
          this.preview = res.html;
          this.showPreview = true;
        } catch (e) { this.notify(e.message, 'error'); }
      },
      insert: function (before, after, placeholder) {
        var el = this.$refs.textarea;
        if (!el) return;
        var start = el.selectionStart, end = el.selectionEnd;
        var selected = this.form.content.slice(start, end) || placeholder || '';
        this.form.content = this.form.content.slice(0, start) + before + selected + after + this.form.content.slice(end);
        this.$nextTick(function () {
          el.focus();
          el.selectionStart = start + before.length;
          el.selectionEnd = start + before.length + selected.length;
        });
      },
      uploadCover: async function (e) {
        var file = e.target.files && e.target.files[0];
        if (!file) return;
        var fd = new FormData();
        fd.append('file', file);
        try {
          var res = await this.api().upload('/upload?kind=image', fd);
          this.form.cover = res.url;
          this.notify('封面已上传', 'ok');
        } catch (err) { this.notify(err.message, 'error'); }
      },
      removePost: async function () {
        if (!this.id || !confirm('确定删除这篇文章？')) return;
        try { await this.api().del('/posts/' + this.id); this.notify('已删除', 'ok'); this.go('posts'); }
        catch (e) { this.notify(e.message, 'error'); }
      }
    },
    template: `<div v-if="loading" class="loading">加载中…</div>
    <div v-else class="editor-layout">
      <div class="card editor-main">
        <div style="padding:16px 20px 0"><input class="editor-title" v-model="form.title" placeholder="文章标题"></div>
        <div class="toolbar" style="border-bottom:1px solid var(--line)">
          <button class="btn btn-sm" @click="insert('## ', '', '小标题')">H2</button>
          <button class="btn btn-sm" @click="insert('### ', '', '小标题')">H3</button>
          <button class="btn btn-sm" @click="insert('**', '**', '加粗')">B</button>
          <button class="btn btn-sm" @click="insert('*', '*', '斜体')">I</button>
          <button class="btn btn-sm" @click="insert('[', '](https://)', '链接')">链接</button>
          <button class="btn btn-sm" @click="insert('![', '](https://)', '图片')">图片</button>
          <button class="btn btn-sm" @click="insert('> ', '', '引用')">引用</button>
          <button class="btn btn-sm" @click="insert('- ', '', '列表')">列表</button>
          <button class="btn btn-sm" @click="insert('\`\`\`go\\n', '\\n\`\`\`', '代码')">代码</button>
          <div class="spacer"></div>
          <button class="btn btn-sm" @click="showPreview=!showPreview">{{showPreview ? '关闭预览' : '预览'}}</button>
          <button class="btn btn-sm" @click="doPreview">刷新预览</button>
        </div>
        <div :class="showPreview ? 'split' : ''">
          <textarea ref="textarea" class="editor-textarea" v-model="form.content" placeholder="开始写正文，支持 Markdown…"></textarea>
          <div v-if="showPreview" class="editor-preview"><div class="prose" v-html="preview"></div></div>
        </div>
      </div>
      <div class="editor-side">
        <div class="card card-pad">
          <div class="field"><label>状态</label>
            <select v-model="form.status"><option value="published">发布</option><option value="draft">草稿</option><option value="hidden">隐藏</option></select>
          </div>
          <div class="field" style="margin-top:12px"><label>分类</label>
            <select v-model="form.category_id"><option value="">未分类</option><option v-for="c in categories" :key="c.id" :value="c.id">{{c.name}}</option></select>
          </div>
          <div class="field" style="margin-top:12px"><label>标签（逗号分隔）</label><input type="text" v-model="tagsText" placeholder="Go, 博客"></div>
          <div class="field" style="margin-top:12px"><label>别名</label><input type="text" v-model="form.slug" placeholder="留空自动生成"></div>
          <div class="field" style="margin-top:12px"><label>发布时间</label><input type="text" v-model="form.created_at" placeholder="YYYY-MM-DD HH:MM:SS"></div>
          <div class="field" style="margin-top:12px"><label>摘要</label><textarea v-model="form.excerpt" rows="3" placeholder="留空自动截取"></textarea></div>
          <div class="field" style="margin-top:12px"><label>封面</label>
            <input type="text" v-model="form.cover" placeholder="图片 URL">
            <label class="btn btn-sm" style="margin-top:6px">上传封面<input type="file" accept="image/*" hidden @change="uploadCover"></label>
          </div>
          <label class="switch" style="margin-top:14px"><input type="checkbox" v-model="form.featured"><span class="track"></span>设为精选</label>
          <label class="switch" style="margin-top:10px"><input type="checkbox" v-model="form.allow_comment"><span class="track"></span>允许评论</label>
        </div>
        <div class="card card-pad">
          <div style="display:flex;gap:8px"><button class="btn btn-primary" style="flex:1" :disabled="saving" @click="save('published')">发布</button><button class="btn" style="flex:1" :disabled="saving" @click="save('draft')">存草稿</button></div>
          <button class="btn btn-danger" style="width:100%;margin-top:10px" v-if="id" @click="removePost">删除文章</button>
        </div>
      </div>
    </div>`
  };

  /* ---------------- 评论 ---------------- */
  Views['view-comments'] = {
    mixins: [mixin],
    data: function () {
      return { items: [], total: 0, page: 1, status: 'pending', q: '', selected: [], loading: true, replyTarget: null, replyContent: '', showReply: false };
    },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          var res = await this.api().get('/comments?status=' + this.status + '&page=' + this.page + '&q=' + encodeURIComponent(this.q));
          this.items = res.items || [];
          this.total = res.total || 0;
          this.selected = [];
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      switchTab: function (s) { this.status = s; this.page = 1; this.load(); },
      act: async function (c, action) {
        try {
          if (action === 'delete') { if (!confirm('删除这条评论？')) return; await this.api().del('/comments/' + c.id); }
          else { await this.api().post('/comments/' + c.id + '/status', { status: action }); }
          this.notify('操作完成', 'ok');
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      flags: async function (c, key) {
        var body = { picked: !!c.is_picked, private: !!c.is_private };
        body[key] = !body[key];
        try { await this.api().post('/comments/' + c.id + '/flags', body); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      openReply: function (c) { this.replyTarget = c; this.replyContent = ''; this.showReply = true; },
      sendReply: async function () {
        if (!this.replyContent.trim()) return;
        try {
          await this.api().post('/comments/' + this.replyTarget.id + '/reply', { content: this.replyContent });
          this.notify('回复成功', 'ok');
          this.showReply = false;
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      aiModerate: async function (c) {
        try {
          var res = await this.api().post('/ai/moderate/' + c.id, {});
          this.notify('AI 判定：' + res.verdict + ' · ' + (res.reason || ''), res.verdict === 'approve' ? 'ok' : 'error');
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      aiReply: async function (c) {
        try { await this.api().post('/ai/reply/' + c.id, {}); this.notify('AI 回复已生成', 'ok'); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      batch: async function (action) {
        if (!this.selected.length) return;
        try { await this.api().post('/comments/batch', { action: action, ids: this.selected }); this.notify('操作完成', 'ok'); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      }
    },
    template: `<div class="stack">
      <div class="card">
        <div class="toolbar">
          <div class="tabs">
            <button class="tab" :class="{active: status==='pending'}" @click="switchTab('pending')">待审核</button>
            <button class="tab" :class="{active: status==='approved'}" @click="switchTab('approved')">已通过</button>
            <button class="tab" :class="{active: status==='rejected'}" @click="switchTab('rejected')">已拒绝</button>
            <button class="tab" :class="{active: status==='all'}" @click="switchTab('all')">全部</button>
          </div>
          <div class="spacer"></div>
          <div class="search"><input v-model="q" @keyup.enter="page=1;load()" placeholder="昵称 / 内容 / 邮箱"></div>
          <button class="btn" @click="load">刷新</button>
        </div>
        <div class="batchbar" v-if="selected.length">
          已选择 {{selected.length}} 项
          <button class="btn btn-sm" @click="batch('approve')">通过</button>
          <button class="btn btn-sm" @click="batch('reject')">拒绝</button>
          <button class="btn btn-sm btn-danger" @click="batch('delete')">删除</button>
        </div>
        <div v-if="loading" class="loading">加载中…</div>
        <div v-else class="table-wrap">
          <table>
            <thead><tr><th style="width:34px"></th><th>评论者</th><th>内容</th><th>目标 / 状态</th><th>来源</th><th></th></tr></thead>
            <tbody>
              <tr v-for="c in items" :key="c.id">
                <td><input class="check" type="checkbox" :value="c.id" v-model="selected"></td>
                <td><strong>{{c.author}}</strong><div class="cell-sub">{{c.email}}</div><span v-if="c.is_owner" class="badge info">站长</span><span v-if="c.is_ai" class="badge purple">AI</span></td>
                <td><div style="max-width:360px">{{c.content}}</div><div class="cell-sub" v-if="c.ai_meta">{{c.ai_meta}}</div></td>
                <td><span class="cell-sub">{{c.post_title || c.moment_text || '—'}}</span><div><span class="badge" :class="statusClass(c.status)">{{statusText(c.status)}}</span></div></td>
                <td class="cell-sub">{{c.ip_location || c.ip_text}}<br>{{c.ua_label}}</td>
                <td><div class="cell-actions" style="flex-wrap:wrap">
                  <button class="btn-link" v-if="c.status!=='approved'" @click="act(c,'approved')">通过</button>
                  <button class="btn-link" v-if="c.status==='pending'" @click="act(c,'rejected')">拒绝</button>
                  <button class="btn-link" @click="openReply(c)">回复</button>
                  <button class="btn-link" @click="aiModerate(c)">AI审核</button>
                  <button class="btn-link" @click="aiReply(c)">AI回复</button>
                  <button class="btn-link" @click="flags(c,'picked')">{{c.is_picked ? '取消精选' : '精选'}}</button>
                  <button class="btn-link" @click="flags(c,'private')">{{c.is_private ? '取消私密' : '私密'}}</button>
                  <button class="btn-link danger" @click="act(c,'delete')">删除</button>
                </div></td>
              </tr>
              <tr v-if="!items.length"><td colspan="6" class="empty"><strong>没有评论</strong>切换筛选条件看看</td></tr>
            </tbody>
          </table>
        </div>
        <div class="pager">
          <span>共 {{total}} 条</span>
          <button class="btn btn-sm" :disabled="page<=1" @click="page--;load()">上一页</button>
          <button class="btn btn-sm" :disabled="items.length<20" @click="page++;load()">下一页</button>
        </div>
      </div>
      <admin-modal v-if="showReply" title="回复评论" @close="showReply=false">
        <div class="hint-box" style="margin-bottom:12px">{{replyTarget.author}}：{{replyTarget.content}}</div>
        <div class="field"><label>回复内容</label><textarea v-model="replyContent" rows="5"></textarea></div>
        <template #foot><button class="btn" @click="showReply=false">取消</button><button class="btn btn-primary" @click="sendReply">发送回复</button></template>
      </admin-modal>
    </div>`
  };
})();
