/* 后台视图组件（内容与系统） */
(function () {
  'use strict';
  var mixin = window.AdminMixin;
  var Views = window.AdminViews;

  /* ---------------- 瞬间 ---------------- */
  Views['view-moments'] = {
    mixins: [mixin],
    data: function () {
      return { items: [], total: 0, loading: true, modal: false, editingId: 0, form: { content: '', images: [], tags: [], location: '', private: false, pinned: false, status: 'published' }, tagsText: '' };
    },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          var res = await this.api().get('/moments?page=1&per_page=50');
          this.items = res.items || [];
          this.total = res.total || 0;
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      openNew: function () {
        this.editingId = 0;
        this.form = { content: '', images: [], tags: [], location: '', private: false, pinned: false, status: 'published' };
        this.tagsText = '';
        this.modal = true;
      },
      openEdit: function (m) {
        this.editingId = m.id;
        this.form = { content: m.content, images: (m.images || []).slice(), tags: (m.tags || []).slice(), location: m.location, private: !!m.private, pinned: !!m.pinned, status: m.status };
        this.tagsText = (m.tags || []).join(', ');
        this.modal = true;
      },
      save: async function () {
        this.form.tags = this.tagsText.split(',').map(function (t) { return t.trim(); }).filter(Boolean);
        try {
          if (this.editingId) await this.api().put('/moments/' + this.editingId, this.form);
          else await this.api().post('/moments', this.form);
          this.notify('已保存', 'ok');
          this.modal = false;
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      remove: async function (m) {
        if (!confirm('删除这条瞬间？')) return;
        try { await this.api().del('/moments/' + m.id); this.notify('已删除', 'ok'); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      upload: async function (e) {
        var file = e.target.files && e.target.files[0];
        if (!file) return;
        var fd = new FormData();
        fd.append('file', file);
        try {
          var res = await this.api().upload('/upload?kind=image', fd);
          this.form.images.push(res.url);
        } catch (err) { this.notify(err.message, 'error'); }
        e.target.value = '';
      },
      removeImage: function (i) { this.form.images.splice(i, 1); }
    },
    template: `<div class="stack">
      <div class="section-title"><h2>瞬间</h2><span class="cell-sub">共 {{total}} 条</span><div class="spacer"></div><button class="btn btn-primary" @click="openNew">发布瞬间</button></div>
      <div v-if="loading" class="loading">加载中…</div>
      <div v-else class="grid-2-even">
        <div class="card card-pad" v-for="m in items" :key="m.id">
          <div style="white-space:pre-wrap;line-height:1.8">{{m.content}}</div>
          <div v-if="m.images && m.images.length" style="display:grid;grid-template-columns:repeat(3,1fr);gap:6px;margin-top:10px">
            <img v-for="(img, i) in m.images" :key="i" :src="img" style="width:100%;aspect-ratio:1;object-fit:cover;border-radius:8px">
          </div>
          <div class="cell-sub" style="margin-top:10px">{{fmtDate(m.created_at)}} · 赞 {{m.likes}} · 评论 {{m.comments}}<span v-if="m.location"> · {{m.location}}</span></div>
          <div style="display:flex;gap:8px;margin-top:10px">
            <span class="badge" v-if="m.pinned">置顶</span>
            <span class="badge" v-if="m.private">私密</span>
            <span class="badge info" v-for="t in m.tags" :key="t">#{{t}}</span>
            <div class="spacer" style="flex:1"></div>
            <button class="btn-link" @click="openEdit(m)">编辑</button>
            <button class="btn-link danger" @click="remove(m)">删除</button>
          </div>
        </div>
        <div v-if="!items.length" class="card empty" style="grid-column:1/-1"><strong>还没有瞬间</strong>记录一些碎片吧</div>
      </div>
      <admin-modal v-if="modal" :title="editingId ? '编辑瞬间' : '发布瞬间'" wide @close="modal=false">
        <div class="field"><label>内容（支持 Markdown、#标签，- [ ] 任务会同步为待办）</label><textarea v-model="form.content" rows="5" placeholder="此刻的想法…"></textarea></div>
        <div class="field" style="margin-top:12px"><label>图片</label>
          <div style="display:flex;flex-wrap:wrap;gap:8px">
            <div v-for="(img, i) in form.images" :key="i" style="position:relative;width:76px;height:76px"><img :src="img" style="width:100%;height:100%;object-fit:cover;border-radius:8px"><button class="btn-link danger" style="position:absolute;right:2px;top:2px" @click="removeImage(i)">×</button></div>
            <label class="upload-zone" style="width:76px;height:76px;padding:0;display:grid;place-items:center;font-size:11px">上传<input type="file" accept="image/*" hidden @change="upload"></label>
          </div>
        </div>
        <div class="form-grid" style="margin-top:12px">
          <div class="field"><label>标签（逗号分隔）</label><input type="text" v-model="tagsText"></div>
          <div class="field"><label>位置</label><input type="text" v-model="form.location"></div>
        </div>
        <label class="switch" style="margin-top:12px"><input type="checkbox" v-model="form.private"><span class="track"></span>仅自己可见</label>
        <label class="switch" style="margin-top:12px;margin-left:16px"><input type="checkbox" v-model="form.pinned"><span class="track"></span>置顶</label>
        <template #foot><button class="btn" @click="modal=false">取消</button><button class="btn btn-primary" @click="save">保存</button></template>
      </admin-modal>
    </div>`
  };

  /* ---------------- 友链 ---------------- */
  Views['view-links'] = {
    mixins: [mixin],
    data: function () {
      return { items: [], tab: 'pending', loading: true, modal: false, form: null, removals: [], removalModal: false, removalForm: null };
    },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          var res = await this.api().get('/links?status=' + this.tab);
          this.items = res.items || [];
          var rem = await this.api().get('/removals');
          this.removals = rem.items || [];
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      switchTab: function (t) { this.tab = t; this.load(); },
      openNew: function () {
        this.form = { id: 0, name: '', url: '', description: '', avatar: '', email: '', sort_order: 0, status: 'approved' };
        this.modal = true;
      },
      openEdit: function (l) {
        this.form = Object.assign({}, l);
        this.modal = true;
      },
      save: async function () {
        if (!this.form.name || !this.form.url) { this.notify('名称和地址必填', 'error'); return; }
        try {
          if (this.form.id) await this.api().put('/links/' + this.form.id, this.form);
          else await this.api().post('/links', this.form);
          this.notify('已保存', 'ok');
          this.modal = false;
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      batch: async function (action) {
        if (!this.form) return;
        try { await this.api().post('/links/batch', { action: action, ids: [this.form.id] }); this.modal = false; this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      remove: async function (l) {
        if (!confirm('删除友链 ' + l.name + '？')) return;
        try { await this.api().del('/links/' + l.id); this.notify('已删除', 'ok'); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      setStatus: async function (l, status) {
        try { await this.api().post('/links/batch', { action: status, ids: [l.id] }); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      openNewRemoval: function () {
        this.removalForm = { id: 0, name: '', url: '', reason: '', archive_url: '', removed_at: '' };
        this.removalModal = true;
      },
      openEditRemoval: function (l) {
        this.removalForm = Object.assign({}, l);
        this.removalModal = true;
      },
      saveRemoval: async function () {
        var f = this.removalForm;
        if (!f.name.trim()) { this.notify('站点名称必填', 'error'); return; }
        try {
          if (f.id) await this.api().put('/removals/' + f.id, f);
          else await this.api().post('/removals', f);
          this.notify('已保存', 'ok');
          this.removalModal = false;
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      removeRemoval: async function (l) {
        if (!confirm('删除已解除记录 ' + l.name + '？')) return;
        try { await this.api().del('/removals/' + l.id); this.notify('已删除', 'ok'); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      }
    },
    template: `<div class="stack"><div class="card">
      <div class="toolbar">
        <div class="tabs">
          <button class="tab" :class="{active: tab==='pending'}" @click="switchTab('pending')">待审核</button>
          <button class="tab" :class="{active: tab==='approved'}" @click="switchTab('approved')">已通过</button>
          <button class="tab" :class="{active: tab==='rejected'}" @click="switchTab('rejected')">已拒绝</button>
          <button class="tab" :class="{active: tab==='all'}" @click="switchTab('all')">全部</button>
        </div>
        <div class="spacer"></div>
        <button class="btn btn-primary" @click="openNew">添加友链</button>
      </div>
      <div v-if="loading" class="loading">加载中…</div>
      <div v-else class="table-wrap">
        <table><thead><tr><th>站点</th><th>描述</th><th>状态</th><th></th></tr></thead><tbody>
          <tr v-for="l in items" :key="l.id">
            <td><strong>{{l.name}}</strong><div class="cell-sub">{{l.url}}</div></td>
            <td><div style="max-width:320px">{{l.description}}</div><div class="cell-sub">{{l.email}}</div></td>
            <td><span class="badge" :class="statusClass(l.status)">{{statusText(l.status)}}</span></td>
            <td><div class="cell-actions" style="flex-wrap:wrap">
              <button class="btn-link" v-if="l.status!=='approved'" @click="setStatus(l,'approve')">通过</button>
              <button class="btn-link" v-if="l.status==='pending'" @click="setStatus(l,'reject')">拒绝</button>
              <button class="btn-link" @click="openEdit(l)">编辑</button>
              <button class="btn-link danger" @click="remove(l)">删除</button>
            </div></td>
          </tr>
          <tr v-if="!items.length"><td colspan="4" class="empty"><strong>没有友链</strong>可以手动添加，或等待访客申请</td></tr>
        </tbody></table>
      </div>
      <admin-modal v-if="modal" :title="form.id ? '编辑友链' : '添加友链'" @close="modal=false">
        <div class="form-grid">
          <div class="field"><label>站点名称</label><input type="text" v-model="form.name"></div>
          <div class="field"><label>站点地址</label><input type="text" v-model="form.url"></div>
          <div class="field"><label>头像 URL</label><input type="text" v-model="form.avatar"></div>
          <div class="field"><label>联系邮箱</label><input type="text" v-model="form.email"></div>
          <div class="field"><label>排序</label><input type="number" v-model.number="form.sort_order"></div>
          <div class="field"><label>状态</label><select v-model="form.status"><option value="approved">已通过</option><option value="pending">待审核</option><option value="rejected">已拒绝</option></select></div>
          <div class="field full"><label>描述</label><textarea v-model="form.description" rows="3"></textarea></div>
        </div>
        <template #foot><button class="btn" @click="modal=false">取消</button><button class="btn btn-primary" @click="save">保存</button></template>
      </admin-modal>
      </div>
      <div class="card">
        <div class="toolbar">
          <h2 style="font-size:15px">已解除契约</h2>
          <div class="spacer"></div>
          <span class="cell-sub">{{removals.length}} 条</span>
          <button class="btn btn-primary" @click="openNewRemoval">新增记录</button>
        </div>
        <div class="hint-box" style="margin:0 16px 12px">记录因长期无法访问、移除本站链接等原因解除的友链，会展示在前台「友链」页底部。</div>
        <div class="table-wrap"><table><thead><tr><th>网站</th><th>解除时间</th><th>理由</th><th>快照 / 原站</th><th></th></tr></thead><tbody>
          <tr v-for="l in removals" :key="l.id">
            <td><strong>{{l.name}}</strong><div class="cell-sub">{{l.url}}</div></td>
            <td class="cell-sub">{{l.removed_at || '—'}}</td>
            <td>{{l.reason || '—'}}</td>
            <td class="cell-sub" style="max-width:240px;word-break:break-all">{{l.archive_url || l.url}}</td>
            <td><div class="cell-actions"><button class="btn-link" @click="openEditRemoval(l)">编辑</button><button class="btn-link danger" @click="removeRemoval(l)">删除</button></div></td>
          </tr>
          <tr v-if="!removals.length"><td colspan="5" class="empty">还没有已解除记录</td></tr>
        </tbody></table></div>
      </div>
      <admin-modal v-if="removalModal && removalForm" :title="removalForm.id ? '编辑已解除记录' : '新增已解除记录'" @close="removalModal=false">
        <div class="form-grid">
          <div class="field"><label>站点名称</label><input type="text" v-model="removalForm.name"></div>
          <div class="field"><label>原站地址</label><input type="text" v-model="removalForm.url"></div>
          <div class="field"><label>解除时间</label><input type="text" v-model="removalForm.removed_at" placeholder="2026-01-01"></div>
          <div class="field"><label>快照地址</label><input type="text" v-model="removalForm.archive_url" placeholder="可选，互联网档案馆链接"></div>
          <div class="field full"><label>理由</label><input type="text" v-model="removalForm.reason" placeholder="网站 404 / 移除本站链接"></div>
        </div>
        <template #foot><button class="btn" @click="removalModal=false">取消</button><button class="btn btn-primary" @click="saveRemoval">保存</button></template>
      </admin-modal>
    </div>`
  };

  /* ---------------- 项目 ---------------- */
  Views['view-projects'] = {
    mixins: [mixin],
    data: function () {
      return { items: [], loading: true, modal: false, form: null, topicsText: '', syncing: false };
    },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          var res = await this.api().get('/projects');
          this.items = res.items || [];
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      openNew: function () {
        this.form = { id: 0, name: '', description: '', url: '', github_repo: '', stars: 0, language: '', featured: false, sort_order: 0 };
        this.topicsText = '';
        this.modal = true;
      },
      openEdit: function (p) {
        this.form = { id: p.id, name: p.name, description: p.description, url: p.url, github_repo: p.github_repo, stars: p.stars, language: p.language, featured: !!p.featured, sort_order: p.sort_order };
        this.topicsText = (p.topics || []).join(', ');
        this.modal = true;
      },
      save: async function () {
        if (!this.form.name) { this.notify('项目名称必填', 'error'); return; }
        var payload = Object.assign({}, this.form, { topics: this.topicsText.split(',').map(function (t) { return t.trim(); }).filter(Boolean) });
        try {
          if (payload.id) await this.api().put('/projects/' + payload.id, payload);
          else await this.api().post('/projects', payload);
          this.notify('已保存', 'ok');
          this.modal = false;
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      remove: async function (p) {
        if (!confirm('删除项目 ' + p.name + '？')) return;
        try { await this.api().del('/projects/' + p.id); this.notify('已删除', 'ok'); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      sync: async function (id) {
        this.syncing = true;
        try {
          var res = await this.api().post('/projects/sync', { id: id || 0 });
          this.notify(res.message || '同步完成', 'ok');
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.syncing = false; }
      }
    },
    template: `<div class="card">
      <div class="toolbar"><h2 style="font-size:15px">项目</h2><div class="spacer"></div><button class="btn" :disabled="syncing" @click="sync(0)">{{syncing ? '同步中…' : '同步 GitHub'}}</button><button class="btn btn-primary" @click="openNew">添加项目</button></div>
      <div v-if="loading" class="loading">加载中…</div>
      <div v-else class="table-wrap"><table><thead><tr><th>项目</th><th>仓库</th><th>语言</th><th>Stars</th><th>精选</th><th></th></tr></thead><tbody>
        <tr v-for="p in items" :key="p.id">
          <td><strong>{{p.name}}</strong><div class="cell-sub">{{p.description}}</div></td>
          <td><a :href="p.url" target="_blank" class="btn-link">{{p.github_repo || p.url || '站内'}}</a></td>
          <td>{{p.language || '—'}}</td>
          <td>{{p.stars}}</td>
          <td><span class="badge purple" v-if="p.featured">精选</span></td>
          <td><div class="cell-actions"><button class="btn-link" @click="sync(p.id)">同步</button><button class="btn-link" @click="openEdit(p)">编辑</button><button class="btn-link danger" @click="remove(p)">删除</button></div></td>
        </tr>
        <tr v-if="!items.length"><td colspan="6" class="empty"><strong>还没有项目</strong>配置 GitHub 用户名后可一键同步</td></tr>
      </tbody></table></div>
      <admin-modal v-if="modal" :title="form.id ? '编辑项目' : '添加项目'" @close="modal=false">
        <div class="form-grid">
          <div class="field"><label>项目名称</label><input type="text" v-model="form.name"></div>
          <div class="field"><label>GitHub 仓库</label><input type="text" v-model="form.github_repo" placeholder="owner/repo"></div>
          <div class="field"><label>项目地址</label><input type="text" v-model="form.url"></div>
          <div class="field"><label>主要语言</label><input type="text" v-model="form.language"></div>
          <div class="field"><label>Stars</label><input type="number" v-model.number="form.stars"></div>
          <div class="field"><label>排序</label><input type="number" v-model.number="form.sort_order"></div>
          <div class="field full"><label>标签（逗号分隔）</label><input type="text" v-model="topicsText"></div>
          <div class="field full"><label>描述</label><textarea v-model="form.description" rows="3"></textarea></div>
        </div>
        <label class="switch" style="margin-top:12px"><input type="checkbox" v-model="form.featured"><span class="track"></span>设为精选</label>
        <template #foot><button class="btn" @click="modal=false">取消</button><button class="btn btn-primary" @click="save">保存</button></template>
      </admin-modal>
    </div>`
  };

  /* ---------------- 时间线 ---------------- */
  Views['view-timeline'] = {
    mixins: [mixin],
    data: function () { return { items: [], loading: true, modal: false, form: null }; },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try { var res = await this.api().get('/timeline'); this.items = res.items || []; }
        catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      openNew: function () { this.form = { id: 0, date: '', content: '', sort_order: 0 }; this.modal = true; },
      openEdit: function (t) { this.form = Object.assign({}, t); this.modal = true; },
      save: async function () {
        if (!this.form.date || !this.form.content) { this.notify('日期和内容必填', 'error'); return; }
        try {
          if (this.form.id) await this.api().put('/timeline/' + this.form.id, this.form);
          else await this.api().post('/timeline', this.form);
          this.notify('已保存', 'ok'); this.modal = false; this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      remove: async function (t) {
        if (!confirm('删除这条时间线？')) return;
        try { await this.api().del('/timeline/' + t.id); this.load(); } catch (e) { this.notify(e.message, 'error'); }
      }
    },
    template: `<div class="card">
      <div class="toolbar"><h2 style="font-size:15px">时间线</h2><div class="spacer"></div><button class="btn btn-primary" @click="openNew">添加节点</button></div>
      <div v-if="loading" class="loading">加载中…</div>
      <div v-else class="table-wrap"><table><thead><tr><th>日期</th><th>内容</th><th>排序</th><th></th></tr></thead><tbody>
        <tr v-for="t in items" :key="t.id"><td>{{t.date}}</td><td>{{t.content}}</td><td>{{t.sort_order}}</td><td><div class="cell-actions"><button class="btn-link" @click="openEdit(t)">编辑</button><button class="btn-link danger" @click="remove(t)">删除</button></div></td></tr>
        <tr v-if="!items.length"><td colspan="4" class="empty"><strong>还没有时间线</strong>记录一些重要节点</td></tr>
      </tbody></table></div>
      <admin-modal v-if="modal" :title="form.id ? '编辑节点' : '添加节点'" @close="modal=false">
        <div class="form-grid"><div class="field"><label>日期</label><input type="text" v-model="form.date" placeholder="2024-01-01"></div><div class="field"><label>排序</label><input type="number" v-model.number="form.sort_order"></div><div class="field full"><label>内容</label><textarea v-model="form.content" rows="3"></textarea></div></div>
        <template #foot><button class="btn" @click="modal=false">取消</button><button class="btn btn-primary" @click="save">保存</button></template>
      </admin-modal>
    </div>`
  };

  /* ---------------- 分类与标签 ---------------- */
  Views['view-taxonomy'] = {
    mixins: [mixin],
    data: function () { return { categories: [], tags: [], loading: true, modal: false, form: null }; },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          var c = await this.api().get('/categories');
          var t = await this.api().get('/tags');
          this.categories = c.items || [];
          this.tags = t.items || [];
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      openNew: function () { this.form = { id: 0, name: '', slug: '', description: '', sort_order: 0 }; this.modal = true; },
      openEdit: function (c) { this.form = { id: c.id, name: c.name, slug: c.slug, description: c.description, sort_order: c.sort_order }; this.modal = true; },
      save: async function () {
        if (!this.form.name) { this.notify('分类名称必填', 'error'); return; }
        try {
          if (this.form.id) await this.api().put('/categories/' + this.form.id, this.form);
          else await this.api().post('/categories', this.form);
          this.notify('已保存', 'ok'); this.modal = false; this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      remove: async function (c) {
        if (!confirm('删除分类 ' + c.name + '？文章会变为未分类。')) return;
        try { await this.api().del('/categories/' + c.id); this.load(); } catch (e) { this.notify(e.message, 'error'); }
      }
    },
    template: `<div v-if="loading" class="loading">加载中…</div>
    <div v-else class="grid-2-even">
      <div class="card">
        <div class="toolbar"><h2 style="font-size:15px">分类</h2><div class="spacer"></div><button class="btn btn-sm btn-primary" @click="openNew">新建分类</button></div>
        <div class="table-wrap"><table><thead><tr><th>名称</th><th>别名</th><th>文章</th><th></th></tr></thead><tbody>
          <tr v-for="c in categories" :key="c.id"><td><strong>{{c.name}}</strong><div class="cell-sub">{{c.description}}</div></td><td class="cell-sub">{{c.slug}}</td><td>{{c.count}}</td><td><div class="cell-actions"><button class="btn-link" @click="openEdit(c)">编辑</button><button class="btn-link danger" @click="remove(c)">删除</button></div></td></tr>
          <tr v-if="!categories.length"><td colspan="4" class="empty">还没有分类</td></tr>
        </tbody></table></div>
      </div>
      <div class="card">
        <div class="card-head"><h2>标签</h2><div class="spacer"></div><span class="cell-sub">{{tags.length}} 个</span></div>
        <div class="card-body" style="display:flex;flex-wrap:wrap;gap:8px">
          <span class="badge info" v-for="t in tags" :key="t.name" style="font-size:12px">#{{t.name}} · {{t.count}}</span>
          <div v-if="!tags.length" class="empty" style="width:100%">标签由文章自动生成</div>
        </div>
      </div>
      <admin-modal v-if="modal" :title="form.id ? '编辑分类' : '新建分类'" @close="modal=false">
        <div class="form-grid"><div class="field"><label>名称</label><input type="text" v-model="form.name"></div><div class="field"><label>别名</label><input type="text" v-model="form.slug" placeholder="留空自动生成"></div><div class="field"><label>排序</label><input type="number" v-model.number="form.sort_order"></div><div class="field full"><label>描述</label><textarea v-model="form.description" rows="2"></textarea></div></div>
        <template #foot><button class="btn" @click="modal=false">取消</button><button class="btn btn-primary" @click="save">保存</button></template>
      </admin-modal>
    </div>`
  };

  /* ---------------- 媒体库 ---------------- */
  Views['view-media'] = {
    mixins: [mixin],
    data: function () {
      return { kind: 'image', items: [], total: 0, page: 1, loading: true, uploading: false, drag: false, fmt: 'markdown', preview: null, orphans: null, showOrphans: false, formats: { url: '纯链接', markdown: 'Markdown', html: 'HTML', bbcode: 'BBCode' } };
    },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          var res = await this.api().get('/uploads?kind=' + this.kind + '&page=' + this.page + '&per_page=36');
          this.items = res.items || [];
          this.total = res.total || 0;
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      doUpload: async function (file) {
        var fd = new FormData();
        fd.append('file', file);
        try { await this.api().upload('/upload?kind=' + this.kind, fd); return true; }
        catch (err) { this.notify(file.name + '：' + err.message, 'error'); return false; }
      },
      upload: async function (e) {
        var files = Array.prototype.slice.call(e.target.files || []);
        if (!files.length) return;
        this.uploading = true;
        for (var i = 0; i < files.length; i++) await this.doUpload(files[i]);
        this.uploading = false;
        e.target.value = '';
        this.notify('上传完成', 'ok');
        this.load();
      },
      onDrop: async function (e) {
        e.preventDefault();
        this.drag = false;
        var files = Array.prototype.slice.call(e.dataTransfer.files || []);
        if (!files.length) return;
        this.uploading = true;
        var ok = 0;
        for (var i = 0; i < files.length; i++) if (await this.doUpload(files[i])) ok++;
        this.uploading = false;
        this.notify(ok ? '已上传 ' + ok + ' 个文件' : '没有可上传的文件', ok ? 'ok' : 'error');
        this.load();
      },
      onPaste: async function (e) {
        var items = (e.clipboardData && e.clipboardData.items) ? e.clipboardData.items : [];
        for (var i = 0; i < items.length; i++) {
          if (items[i].type && items[i].type.indexOf('image/') === 0) {
            var f = items[i].getAsFile();
            if (f) { f.name = 'paste-' + Date.now() + '.' + (f.type.split('/')[1] || 'png'); await this.doUpload(f); }
          }
        }
        this.load();
      },
      openDims: function (ev, item) {
        if (item.w && item.h) { item.dims = item.w + '×' + item.h; return; }
        item.dims = '';
        var img = ev.target;
        if (img && img.naturalWidth) { item.dims = img.naturalWidth + '×' + img.naturalHeight; }
      },
      build: function (item, fmt) {
        var name = (item.name || 'image').replace(/"/g, '&quot;');
        if (fmt === 'markdown') return '![' + (name || '') + '](' + item.url + ')';
        if (fmt === 'html') return '<img src="' + item.url + '" alt="' + name + '">';
        if (fmt === 'bbcode') return '[img]' + item.url + '[/img]';
        return item.url;
      },
      copy: function (item, fmt) {
        this.copyText(this.build(item, fmt || this.fmt));
        this.notify('已复制 ' + (fmt ? this.formats[fmt] : this.formats[this.fmt]), 'ok');
      },
      copyAll: function (item) {
        var list = [this.build(item, 'url'), this.build(item, 'markdown'), this.build(item, 'html'), this.build(item, 'bbcode')];
        this.copyText(list.join('\n'));
        this.notify('四种格式已复制', 'ok');
      },
      remove: async function (item) {
        if (!confirm('删除这个文件？')) return;
        try { await this.api().del('/uploads?path=' + encodeURIComponent(item.url)); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      scan: async function () {
        try {
          var res = await this.api().get('/orphans');
          this.orphans = res.items || [];
          this.showOrphans = true;
        } catch (e) { this.notify(e.message, 'error'); }
      },
      clean: async function () {
        if (!confirm('清理未被引用且超过保留天数的文件？')) return;
        try {
          var res = await this.api().post('/orphans/clean', {});
          this.notify('已清理 ' + res.removed + ' 个文件', 'ok');
          this.scan();
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      }
    },
    template: `<div class="stack">
      <div class="card">
        <div class="toolbar">
          <div class="tabs"><button class="tab" :class="{active: kind==='image'}" @click="kind='image';page=1;load()">图片</button><button class="tab" :class="{active: kind==='media'}" @click="kind='media';page=1;load()">媒体</button><button class="tab" :class="{active: kind==='file'}" @click="kind='file';page=1;load()">文件</button></div>
          <div class="spacer"></div>
          <span class="cell-sub">共 {{total}} 个文件</span>
          <button class="btn" @click="scan">扫描孤儿文件</button>
        </div>
        <div class="card-body">
          <label class="upload-zone" style="display:block" @dragover.prevent="drag=true" @dragleave.prevent="drag=false" @drop.prevent="onDrop" @paste.prevent="onPaste" tabindex="0" :class="{drag: drag}">
            <input type="file" multiple hidden @change="upload">
            {{uploading ? '上传中…' : '点击选择 / 拖拽到此处 / 粘贴图片上传'}}
          </label>
          <div style="margin-top:10px;font-size:12px;color:#6b7280">
            复制格式：
            <span v-for="(label, key) in formats" :key="key" class="link" @click="fmt=key" style="margin-left:8px"
              :style="{fontWeight: fmt===key?'700':'400', color: fmt===key?'#2563eb':'inherit'}">{{label}}</span>
          </div>
          <div v-if="loading" class="loading">加载中…</div>
          <div v-else class="media-grid" style="margin-top:16px">
            <div class="media-item" v-for="f in items" :key="f.url">
              <template v-if="kind==='image'">
                <img :src="f.url" :alt="f.name" style="cursor:zoom-in" @click="preview=f" @load="openDims($event, f)">
                <span class="dims-badge" v-if="f.dims">{{f.dims}}</span>
              </template>
              <div v-else class="file">{{f.name}}<br>{{fmtSize(f.size)}}</div>
              <div class="ops">
                <button @click="copy(f)">复制</button>
                <a class="btn" :href="f.url" target="_blank" rel="noopener">外链</a>
                <button class="danger" @click="remove(f)">删除</button>
              </div>
            </div>
            <div v-if="!items.length" class="empty" style="grid-column:1/-1">还没有上传文件</div>
          </div>
        </div>
        <div class="pager"><span>{{page}} / {{Math.max(1, Math.ceil(total/36))}} · {{formats[fmt]}}</span>
          <button class="btn btn-sm" :disabled="page<=1" @click="page--;load()">上一页</button><button class="btn btn-sm" :disabled="items.length<36" @click="page++;load()">下一页</button></div>
      </div>
      <div class="lightbox" v-if="preview" @click.self="preview=null">
        <div class="lightbox-inner">
          <img :src="preview.url" :alt="preview.name">
          <div class="lightbox-bar">
            <span>{{preview.name}} · {{preview.dims}}</span>
            <div class="spacer"></div>
            <button v-for="(label, key) in formats" :key="key" class="btn btn-sm" @click="copy(preview, key)">{{label}}</button>
            <button class="btn btn-sm" @click="copyAll(preview)">全部</button>
            <button class="btn btn-sm" @click="preview=null">关闭</button>
          </div>
        </div>
      </div>
      </div>
      <div class="card" v-if="showOrphans">
        <div class="card-head"><h2>孤儿文件</h2><div class="spacer"></div><button class="btn btn-sm btn-danger" @click="clean">清理</button><button class="btn btn-sm" @click="showOrphans=false">关闭</button></div>
        <div class="table-wrap"><table><thead><tr><th>文件</th><th>大小</th><th>时间</th></tr></thead><tbody>
          <tr v-for="o in orphans" :key="o.url"><td>{{o.url}}</td><td>{{fmtSize(o.size)}}</td><td class="cell-sub">{{o.time}}</td></tr>
          <tr v-if="!orphans || !orphans.length"><td colspan="3" class="empty">没有发现孤儿文件</td></tr>
        </tbody></table></div>
      </div>
    </div>`
  };

  /* ---------------- 订阅管理 ---------------- */
  var cycleOptions = [['monthly', '每月'], ['yearly', '每年'], ['quarterly', '每季'], ['weekly', '每周'], ['daily', '每日'], ['once', '一次性']];
  var priorityOptions = [['high', '高'], ['normal', '普通'], ['low', '低']];
  function optionText(options, value) {
    for (var i = 0; i < options.length; i++) {
      if (options[i][0] === value) return options[i][1];
    }
    return value;
  }
  Views['view-subscriptions'] = {
    mixins: [mixin],
    data: function () {
      return { items: [], summary: {}, loading: true, modal: false, form: null, cycles: cycleOptions };
    },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          var res = await this.api().get('/subscriptions');
          this.items = res.items || [];
          this.summary = res.summary || {};
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      cycleText: function (c) { return optionText(cycleOptions, c); },
      openNew: function () {
        this.form = { id: 0, name: '', category: '', amount: 0, currency: 'CNY', cycle: 'monthly', next_due: '', remind_days: 3, notes: '', enabled: true };
        this.modal = true;
      },
      openEdit: function (s) { this.form = Object.assign({}, s); this.modal = true; },
      save: async function () {
        if (!this.form.name) { this.notify('名称必填', 'error'); return; }
        try {
          if (this.form.id) await this.api().put('/subscriptions/' + this.form.id, this.form);
          else await this.api().post('/subscriptions', this.form);
          this.notify('已保存', 'ok'); this.modal = false; this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      toggle: async function (s) {
        var body = Object.assign({}, s, { enabled: !s.enabled });
        try { await this.api().put('/subscriptions/' + s.id, body); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      remove: async function (s) {
        if (!confirm('删除订阅「' + s.name + '」？')) return;
        try { await this.api().del('/subscriptions/' + s.id); this.notify('已删除', 'ok'); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      }
    },
    template: `<div class="stack">
      <div class="section-title"><h2>订阅管理</h2><span class="cell-sub">共 {{summary.total || 0}} 项 · 启用 {{summary.enabled || 0}}</span><div class="spacer"></div><button class="btn btn-primary" @click="openNew">添加订阅</button></div>
      <div class="stats stats-3">
        <div class="stat"><div class="label">每月支出（折算）</div><div class="value">¥{{(summary.monthly || 0).toFixed(2)}}</div></div>
        <div class="stat"><div class="label">每年支出（折算）</div><div class="value">¥{{(summary.yearly || 0).toFixed(2)}}</div></div>
        <div class="stat"><div class="label">即将到期 / 已逾期</div><div class="value" :style="{color: 'var(--amber)'}">{{summary.due_soon || 0}}</div></div>
      </div>
      <div class="card">
        <div v-if="loading" class="loading">加载中…</div>
        <div v-else class="table-wrap"><table><thead><tr><th>名称</th><th>分类</th><th>金额</th><th>周期</th><th>下次到期</th><th>提醒</th><th>状态</th><th></th></tr></thead><tbody>
          <tr v-for="s in items" :key="s.id">
            <td><strong>{{s.name}}</strong><div class="cell-sub" v-if="s.notes">{{s.notes}}</div></td>
            <td>{{s.category || '-'}}</td>
            <td>{{s.currency}} {{s.amount}}</td>
            <td>{{cycleText(s.cycle)}}</td>
            <td>{{s.next_due || '-'}}</td>
            <td>{{s.remind_days}} 天</td>
            <td><span class="badge" :class="s.enabled ? 'ok' : ''">{{s.enabled ? '启用' : '停用'}}</span></td>
            <td><div class="cell-actions"><button class="btn-link" @click="toggle(s)">{{s.enabled ? '停用' : '启用'}}</button><button class="btn-link" @click="openEdit(s)">编辑</button><button class="btn-link danger" @click="remove(s)">删除</button></div></td>
          </tr>
          <tr v-if="!items.length"><td colspan="8" class="empty"><strong>还没有订阅</strong>添加 iCloud、QQ 音乐等周期订阅</td></tr>
        </tbody></table></div>
      </div>
      <admin-modal v-if="modal" :title="form.id ? '编辑订阅' : '添加订阅'" @close="modal=false">
        <div class="form-grid">
          <div class="field"><label>名称 *</label><input type="text" v-model="form.name" placeholder="如 iCloud+"></div>
          <div class="field"><label>分类</label><input type="text" v-model="form.category" placeholder="云存储 / 影音 / 工具"></div>
          <div class="field"><label>金额</label><input type="number" step="0.01" v-model.number="form.amount"></div>
          <div class="field"><label>币种</label><input type="text" v-model="form.currency" placeholder="CNY"></div>
          <div class="field"><label>周期</label><select v-model="form.cycle"><option v-for="c in cycles" :key="c[0]" :value="c[0]">{{c[1]}}</option></select></div>
          <div class="field"><label>下次到期</label><input type="date" v-model="form.next_due"></div>
          <div class="field"><label>提前提醒（天）</label><input type="number" v-model.number="form.remind_days"></div>
          <div class="field full"><label>备注</label><textarea v-model="form.notes" rows="2"></textarea></div>
        </div>
        <label class="switch" style="margin-top:12px"><input type="checkbox" v-model="form.enabled"><span class="track"></span>启用</label>
        <template #foot><button class="btn" @click="modal=false">取消</button><button class="btn btn-primary" @click="save">保存</button></template>
      </admin-modal>
    </div>`
  };

  /* ---------------- 待办事项 ---------------- */
  Views['view-todos'] = {
    mixins: [mixin],
    data: function () {
      return { items: [], total: 0, done: 0, loading: true, modal: false, form: null, newTitle: '', priorities: priorityOptions };
    },
    mounted: function () { this.load(); },
    methods: {
      load: async function () {
        this.loading = true;
        try {
          var res = await this.api().get('/todos');
          this.items = res.items || [];
          this.total = res.total || 0;
          this.done = res.done || 0;
        } catch (e) { this.notify(e.message, 'error'); }
        finally { this.loading = false; }
      },
      addQuick: async function () {
        var title = (this.newTitle || '').trim();
        if (!title) return;
        try {
          await this.api().post('/todos', { title: title, priority: 'normal' });
          this.newTitle = '';
          this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      toggle: async function (t) {
        try { await this.api().post('/todos/' + t.id + '/toggle', {}); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      openNew: function () { this.form = { id: 0, title: '', priority: 'normal', due_date: '', done: false }; this.modal = true; },
      openEdit: function (t) { this.form = Object.assign({}, t); this.modal = true; },
      save: async function () {
        if (!this.form.title) { this.notify('标题必填', 'error'); return; }
        try {
          if (this.form.id) await this.api().put('/todos/' + this.form.id, this.form);
          else await this.api().post('/todos', this.form);
          this.notify('已保存', 'ok'); this.modal = false; this.load();
        } catch (e) { this.notify(e.message, 'error'); }
      },
      remove: async function (t) {
        if (!confirm('删除待办「' + t.title + '」？')) return;
        try { await this.api().del('/todos/' + t.id); this.notify('已删除', 'ok'); this.load(); }
        catch (e) { this.notify(e.message, 'error'); }
      },
      priorityText: function (p) { return optionText(priorityOptions, p); },
      priorityClass: function (p) { return p === 'high' ? 'danger' : (p === 'low' ? 'info' : ''); }
    },
    template: `<div class="stack">
      <div class="section-title"><h2>待办事项</h2><span class="cell-sub">未完成 {{total - done}} · 已完成 {{done}}</span><div class="spacer"></div><button class="btn btn-primary" @click="openNew">新建待办</button></div>
      <div class="card card-pad" style="display:flex;gap:8px">
        <input type="text" v-model="newTitle" placeholder="快速添加一条待办，回车保存" style="flex:1" @keyup.enter="addQuick">
        <button class="btn" @click="addQuick">添加</button>
      </div>
      <div class="card">
        <div v-if="loading" class="loading">加载中…</div>
        <div v-else class="table-wrap"><table><thead><tr><th style="width:36px"></th><th>标题</th><th>优先级</th><th>截止日期</th><th>来源</th><th></th></tr></thead><tbody>
          <tr v-for="t in items" :key="t.id" :style="t.done ? 'opacity:.55' : ''">
            <td><input type="checkbox" :checked="t.done" @change="toggle(t)"></td>
            <td :style="t.done ? 'text-decoration:line-through' : ''">{{t.title}}</td>
            <td><span class="badge" :class="priorityClass(t.priority)">{{priorityText(t.priority)}}</span></td>
            <td>{{t.due_date || '-'}}</td>
            <td><span class="cell-sub" v-if="t.moment_id">来自瞬间 #{{t.moment_id}}</span><span class="cell-sub" v-else>手动</span></td>
            <td><div class="cell-actions"><button class="btn-link" @click="openEdit(t)">编辑</button><button class="btn-link danger" @click="remove(t)">删除</button></div></td>
          </tr>
          <tr v-if="!items.length"><td colspan="6" class="empty"><strong>没有待办</strong>添加一条，或在瞬间中写 - [ ] 任务</td></tr>
        </tbody></table></div>
      </div>
      <admin-modal v-if="modal" :title="form.id ? '编辑待办' : '新建待办'" @close="modal=false">
        <div class="form-grid">
          <div class="field full"><label>标题 *</label><input type="text" v-model="form.title"></div>
          <div class="field"><label>优先级</label><select v-model="form.priority"><option v-for="p in priorities" :key="p[0]" :value="p[0]">{{p[1]}}</option></select></div>
          <div class="field"><label>截止日期</label><input type="date" v-model="form.due_date"></div>
        </div>
        <template #foot><button class="btn" @click="modal=false">取消</button><button class="btn btn-primary" @click="save">保存</button></template>
      </admin-modal>
    </div>`
  };
})();
