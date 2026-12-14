/* Quvyn Blog 前台交互 */
(function () {
  'use strict';

  var $ = function (sel, root) { return (root || document).querySelector(sel); };
  var $$ = function (sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); };
  var toastTimer = null;
  var reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
  function scrollBehavior() { return reduceMotion.matches ? 'auto' : 'smooth'; }

  function toast(message) {
    var el = $('#toast');
    if (!el) return;
    el.textContent = message;
    el.classList.add('is-show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { el.classList.remove('is-show'); }, 2800);
  }

  function postJSON(url, data) {
    return fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      credentials: 'same-origin',
      body: JSON.stringify(data || {})
    }).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (body) {
        if (!res.ok) {
          throw new Error(body.error || '请求失败（' + res.status + '）');
        }
        return body;
      });
    });
  }

  /* 页面滚动锁：抽屉 / 搜索 / 灯箱共用计数，避免互相解锁 */
  var scrollLock = (function () {
    var depth = 0;
    return {
      lock: function () {
        depth++;
        document.body.style.overflow = 'hidden';
      },
      unlock: function () {
        depth = Math.max(0, depth - 1);
        if (depth === 0) document.body.style.overflow = '';
      }
    };
  })();

  /* 浮层控制器：统一 is-open / aria-hidden / 滚动锁 / 焦点归还 / Escape 关闭。
     抽屉、搜索、站外确认、灯箱、分享、浮窗评论共用同一套开关逻辑。 */
  var overlays = [];

  function createOverlay(el, opts) {
    opts = opts || {};
    var open = false;
    var returnFocus = null;
    var api = {
      element: el,
      isOpen: function () { return open; },
      open: function () {
        if (open) return;
        open = true;
        returnFocus = document.activeElement && document.activeElement.focus ? document.activeElement : null;
        el.classList.add('is-open');
        el.setAttribute('aria-hidden', 'false');
        if (opts.lockScroll !== false) scrollLock.lock();
        if (opts.onOpen) opts.onOpen(el);
        var target = opts.focus ? opts.focus(el) : null;
        if (target && target.focus) {
          if (opts.focusDelay) setTimeout(function () { target.focus(); }, opts.focusDelay);
          else target.focus();
        }
      },
      close: function () {
        if (!open) return;
        open = false;
        el.classList.remove('is-open');
        el.setAttribute('aria-hidden', 'true');
        if (opts.lockScroll !== false) scrollLock.unlock();
        if (opts.onClose) opts.onClose(el);
        var back = returnFocus;
        returnFocus = null;
        if (back && back.focus) back.focus();
      }
    };
    overlays.push(api);
    return api;
  }

  /* Escape 只关闭最上层浮层 */
  document.addEventListener('keydown', function (e) {
    if (e.key !== 'Escape') return;
    for (var i = overlays.length - 1; i >= 0; i--) {
      if (overlays[i].isOpen()) { overlays[i].close(); return; }
    }
  });

  /* 统一滚动监听：所有订阅合并进一个 rAF 帧，避免同步读写布局 */
  var scrollSubs = [];
  var scrollQueued = false;
  function onScrollFrame(fn) { scrollSubs.push(fn); }
  window.addEventListener('scroll', function () {
    if (scrollQueued) return;
    scrollQueued = true;
    requestAnimationFrame(function () {
      scrollQueued = false;
      for (var i = 0; i < scrollSubs.length; i++) scrollSubs[i]();
    });
  }, { passive: true });

  function cssPx(name, fallback) {
    var v = parseInt(getComputedStyle(document.documentElement).getPropertyValue(name), 10);
    return isNaN(v) ? fallback : v;
  }

  /* 安全三角：指针在子菜单矩形 ∪ 三角形 MAB 内时保持打开 */
  function pointInTriangle(px, py, mx, my, ax, ay, bx, by) {
    var v0x = bx - mx, v0y = by - my;
    var v1x = ax - mx, v1y = ay - my;
    var v2x = px - mx, v2y = py - my;
    var dot00 = v0x * v0x + v0y * v0y;
    var dot01 = v0x * v1x + v0y * v1y;
    var dot02 = v0x * v2x + v0y * v2y;
    var dot11 = v1x * v1x + v1y * v1y;
    var dot12 = v1x * v2x + v1y * v2y;
    var den = dot00 * dot11 - dot01 * dot01;
    if (Math.abs(den) < 1e-6) return false;
    var inv = 1 / den;
    var u = (dot11 * dot02 - dot01 * dot12) * inv;
    var v = (dot00 * dot12 - dot01 * dot02) * inv;
    return u >= 0 && v >= 0 && u + v <= 1;
  }

  /* ---------- 导航分组菜单 ---------- */
  function initNavMenus() {
    var groups = $$('.nav-item.has-dropdown');
    if (!groups.length) return;
    var finePointer = window.matchMedia('(hover: hover)').matches;
    var openGroup = null;
    var anchor = null;
    var hoverTimer = null;

    var setExpanded = function (group, on) {
      group.classList.toggle('is-open', on);
      var link = group.querySelector('.nav-link');
      if (link) link.setAttribute('aria-expanded', on ? 'true' : 'false');
    };

    var closeAll = function (except) {
      groups.forEach(function (group) {
        if (group !== except) setExpanded(group, false);
      });
      if (!except) openGroup = null;
    };

    var open = function (group, x, y) {
      groups.forEach(function (other) {
        if (other !== group) setExpanded(other, false);
      });
      setExpanded(group, true);
      openGroup = group;
      anchor = (typeof x === 'number') ? { x: x, y: y } : null;
    };

    var close = function () {
      closeAll(null);
      anchor = null;
      clearTimeout(hoverTimer);
    };

    /* 仅关闭当前项，不清除新项已启动的 300ms 悬停确认 */
    var closeCurrent = function () {
      if (openGroup) setExpanded(openGroup, false);
      openGroup = null;
      anchor = null;
    };

    /* 指针是否仍在当前子菜单的安全区内 */
    var inSafeArea = function (x, y) {
      if (!openGroup) return false;
      var dd = openGroup.querySelector('.nav-dropdown');
      if (!dd) return false;
      var r = dd.getBoundingClientRect();
      if (x >= r.left && x <= r.right && y >= r.top - 8 && y <= r.bottom) return true;
      if (!anchor) return false;
      return pointInTriangle(x, y, anchor.x, anchor.y, r.left, r.top, r.right, r.top);
    };

    groups.forEach(function (group) {
      var link = group.querySelector('.nav-link');
      if (!link) return;
      var pointerFocus = false;

      // 指针触发的焦点不展开菜单（否则点按后会粘住）
      group.addEventListener('pointerdown', function () {
        pointerFocus = true;
        setTimeout(function () { pointerFocus = false; }, 0);
      });
      group.addEventListener('focusin', function () {
        if (pointerFocus) return;
        if (!group.classList.contains('is-open')) open(group);
      });
      group.addEventListener('focusout', function (e) {
        if (e.relatedTarget && group.contains(e.relatedTarget)) return;
        if (group === openGroup) close();
      });

      link.addEventListener('click', function (e) {
        e.preventDefault();
        // 键盘激活（detail === 0）需要切换；鼠标设备依赖 hover
        if (finePointer && e.detail !== 0) { link.blur(); return; }
        if (group.classList.contains('is-open')) close();
        else open(group);
      });

      link.addEventListener('keydown', function (e) {
        var items = $$('.nav-dropdown-link', group);
        if (e.key === 'ArrowDown' || e.key === 'ArrowRight') {
          if (!items.length) return;
          e.preventDefault();
          open(group);
          // 强制样式生效后再聚焦，避免聚焦到 visibility:hidden 的元素
          void group.querySelector('.nav-dropdown').offsetHeight;
          items[0].focus();
        } else if (e.key === 'ArrowUp' || e.key === 'ArrowLeft') {
          var prev = groups.indexOf(group) - 1;
          e.preventDefault();
          close();
          if (prev >= 0) groups[prev].querySelector('.nav-link').focus();
        } else if (e.key === 'Escape') {
          close();
          link.focus();
        } else if ((e.key === 'Enter' || e.key === ' ') && !finePointer) {
          e.preventDefault();
          if (group.classList.contains('is-open')) close();
          else open(group);
        }
      });

      // 子菜单方向键 / Esc
      group.querySelector('.nav-dropdown').addEventListener('keydown', function (e) {
        var items = $$('.nav-dropdown-link', group);
        var i = items.indexOf(document.activeElement);
        if (e.key === 'ArrowDown') {
          e.preventDefault();
          (items[i + 1] || items[0]).focus();
        } else if (e.key === 'ArrowUp') {
          e.preventDefault();
          if (i <= 0) link.focus();
          else items[i - 1].focus();
        } else if (e.key === 'Escape' || e.key === 'ArrowLeft') {
          e.preventDefault();
          close();
          link.focus();
        }
      });

      if (!finePointer) return;

      group.addEventListener('pointerenter', function (e) {
        if (group === openGroup) return;
        if (inSafeArea(e.clientX, e.clientY)) return;
        // 首次进入直接展开；从一个子菜单切到另一个需 300ms 悬停确认
        if (!openGroup) { open(group, e.clientX, e.clientY); return; }
        clearTimeout(hoverTimer);
        var x = e.clientX, y = e.clientY;
        hoverTimer = setTimeout(function () {
          if (!group.matches(':hover')) return;
          open(group, x, y);
        }, 300);
      });

      group.addEventListener('pointerleave', function () { clearTimeout(hoverTimer); });
    });

    document.addEventListener('pointermove', function (e) {
      if (!openGroup) return;
      if (openGroup.contains(e.target)) return;
      if (inSafeArea(e.clientX, e.clientY)) return;
      closeCurrent();
    });
    document.addEventListener('click', function (e) {
      var target = e.target;
      if (!target || !target.closest || !target.closest('.has-dropdown')) close();
    });
    document.addEventListener('keydown', function (e) {
      if (e.key !== 'Escape' || !openGroup) return;
      close();
    });
  }

  /* ---------- 归档柱状图 ---------- */
  function initArchiveChart() {
    var chart = $('#archiveChart');
    if (!chart) return;
    var bars = $$('.chart-bar', chart);
    var max = 0;
    bars.forEach(function (bar) {
      var n = parseInt(bar.getAttribute('data-count'), 10) || 0;
      if (n > max) max = n;
    });
    bars.forEach(function (bar) {
      var n = parseInt(bar.getAttribute('data-count'), 10) || 0;
      var height = max ? Math.max(8, Math.round((n / max) * 96)) : 8;
      var fill = bar.querySelector('.bar');
      if (fill) fill.style.height = height + 'px';
    });
  }

  /* ---------- 评论跳转 ---------- */
  function initCommentShortcut() {
    var btn = $('#commentShortcut');
    var target = $('#comments');
    if (!btn || !target) return;
    btn.addEventListener('click', function () {
      if (document.querySelector('.comments-section.display-floating')) {
        var fab = document.querySelector('.comment-fab');
        if (fab) { fab.click(); return; }
      }
      var navH = cssPx('--ds-topbar-height', 56);
      var top = target.getBoundingClientRect().top + window.scrollY - navH - 16;
      window.scrollTo({ top: Math.max(0, top), behavior: scrollBehavior() });
    });
  }

  /* ---------- 站外链接确认 ---------- */
  function initExternalConfirm() {
    var modal = $('#linkModal');
    if (!modal) return;
    var hostEl = $('#linkModalHost');
    var urlEl = $('#linkModalUrl');
    var goBtn = $('#linkModalGo');
    var ov = createOverlay(modal, { focus: function () { return goBtn; } });

    function open(url) {
      hostEl.textContent = url.host;
      urlEl.textContent = url.href;
      goBtn.setAttribute('href', url.href);
      ov.open();
    }

    document.addEventListener('click', function (e) {
      if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      var link = e.target && e.target.closest ? e.target.closest('a[href]') : null;
      if (!link || modal.contains(link) || link.hasAttribute('download')) return;
      var href = link.getAttribute('href') || '';
      if (!/^https?:\/\//i.test(href)) return;
      var url;
      try { url = new URL(href, window.location.href); } catch (err) { return; }
      if (url.host === window.location.host) return;
      e.preventDefault();
      open(url);
    });

    modal.addEventListener('click', function (e) {
      if (e.target && e.target.hasAttribute('data-close')) ov.close();
    });
    goBtn.addEventListener('click', ov.close);
  }

  /* ---------- 主题 ---------- */
  function initTheme() {
    var btn = $('#themeToggle');
    if (!btn) return;
    btn.addEventListener('click', function () {
      var current = document.documentElement.getAttribute('data-theme');
      var next = current === 'dark' ? 'light' : 'dark';
      document.documentElement.setAttribute('data-theme', next);
      try { localStorage.setItem('qv-theme', next); } catch (e) {}
    });
  }

  /* ---------- 导航滚动 ---------- */
  function initNavbar() {
    var nav = $('#navbar');
    if (!nav) return;
    var hero = document.querySelector('.hero-full');
    var onScroll = function () {
      var overHero = !!hero && window.scrollY < hero.offsetHeight - 90;
      nav.classList.toggle('is-hero', overHero);
      var scrolled = window.scrollY > 64;
      nav.classList.toggle('is-scrolled', scrolled && !overHero);
      nav.setAttribute('data-topbar-state', scrolled ? 'scrolled' : 'top');
      if (scrolled && !overHero && nav.getAttribute('data-cover-ready') === '1') {
        nav.setAttribute('data-cover-tint', '');
      } else {
        nav.removeAttribute('data-cover-tint');
      }
    };
    onScroll();
    onScrollFrame(onScroll);
    window.addEventListener('resize', onScroll, { passive: true });
  }

  /* ---------- 顶栏取色（封面主色） ---------- */
  function initTopbarCover() {
    var nav = $('#navbar');
    var img = document.querySelector('.post-cover img');
    if (!nav || !img) return;
    var run = function () {
      try {
        var c = document.createElement('canvas');
        c.width = 16; c.height = 16;
        var ctx = c.getContext('2d');
        ctx.drawImage(img, 0, 0, 16, 16);
        var d = ctx.getImageData(0, 0, 16, 16).data;
        var map = {}, best = null, bestN = 0;
        for (var i = 0; i < d.length; i += 4) {
          if (d[i + 3] < 128) continue;
          var r = Math.round(d[i] / 16) * 16;
          var g = Math.round(d[i + 1] / 16) * 16;
          var b = Math.round(d[i + 2] / 16) * 16;
          var k = r + ',' + g + ',' + b;
          map[k] = (map[k] || 0) + 1;
          if (map[k] > bestN) { bestN = map[k]; best = [r, g, b]; }
        }
        if (!best) return;
        var lin = function (v) { v /= 255; return v <= .03928 ? v / 12.92 : Math.pow((v + .055) / 1.055, 2.4); };
        var L = .2126 * lin(best[0]) + .7152 * lin(best[1]) + .0722 * lin(best[2]);
        var onBlack = (L + .05) / .05;
        var onWhite = 1.05 / (L + .05);
        // 对比度不足 4.5:1 时放弃取色，回退主题背景
        if (Math.max(onBlack, onWhite) < 4.5) return;
        nav.style.setProperty('--ds-color-topbar-cover', 'rgb(' + best.join(',') + ')');
        nav.style.setProperty('--ds-color-topbar-text', onBlack >= onWhite ? 'var(--ds-color-on-light)' : 'var(--ds-color-on-dark)');
        nav.setAttribute('data-cover-ready', '1');
      } catch (e) {}
    };
    if (img.complete) run();
    else img.addEventListener('load', run, { once: true });
  }

  /* ---------- 宽屏阅读 ---------- */
  function initWideToggle() {
    var btn = $('#wideToggle');
    var layout = document.querySelector('.layout');
    if (!btn || !layout) return;
    var apply = function (on) {
      layout.classList.toggle('is-wide', on);
      btn.classList.toggle('is-active', on);
    };
    var saved = false;
    try { saved = localStorage.getItem('qv-wide') === '1'; } catch (e) {}
    apply(saved);
    btn.addEventListener('click', function () {
      var on = !layout.classList.contains('is-wide');
      apply(on);
      try { localStorage.setItem('qv-wide', on ? '1' : '0'); } catch (e) {}
    });
  }

  /* ---------- 移动抽屉 ---------- */
  function initDrawer() {
    var drawer = $('#mobileDrawer');
    var mask = $('#drawerMask');
    if (!drawer || !mask) return;
    var toggle = $('#drawerToggle');
    var closeBtn = $('#drawerClose');
    var ov = createOverlay(drawer, {
      onOpen: function () {
        drawer.setAttribute('data-state', 'open');
        mask.classList.add('is-open');
        if (toggle) toggle.setAttribute('aria-expanded', 'true');
      },
      onClose: function () {
        drawer.setAttribute('data-state', 'closed');
        mask.classList.remove('is-open');
        if (toggle) toggle.setAttribute('aria-expanded', 'false');
      }
    });
    if (toggle) toggle.addEventListener('click', ov.open);
    if (closeBtn) closeBtn.addEventListener('click', ov.close);
    mask.addEventListener('click', ov.close);
    window.addEventListener('resize', function () { if (window.innerWidth > 900) ov.close(); }, { passive: true });

    // 分组菜单手风琴
    drawer.querySelectorAll('.bar-item.child > .link').forEach(function (link) {
      link.addEventListener('click', function (e) {
        e.preventDefault();
        var item = link.parentNode;
        var opened = item.classList.toggle('is-open');
        link.setAttribute('aria-expanded', opened ? 'true' : 'false');
      });
    });
  }

  /* ---------- 搜索 ---------- */
  function initSearch() {
    var overlay = $('#searchOverlay');
    var input = $('#searchInput');
    var results = $('#searchResults');
    if (!overlay || !input || !results) return;
    var timer = null;
    var ov = createOverlay(overlay, {
      focus: function () { return input; },
      focusDelay: 60
    });
    var openBtn = $('#searchToggle');
    if (openBtn) openBtn.addEventListener('click', ov.open);
    var closeBtn = $('#searchClose');
    if (closeBtn) closeBtn.addEventListener('click', ov.close);

    overlay.addEventListener('click', function (e) { if (e.target === overlay) ov.close(); });
    document.addEventListener('keydown', function (e) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        ov.open();
      }
      if (e.key === '/') {
        var el = document.activeElement;
        var typing = el && (/INPUT|TEXTAREA|SELECT/.test(el.tagName) || el.isContentEditable);
        if (!ov.isOpen() && !typing) {
          e.preventDefault();
          ov.open();
        }
      }
    });

    var searchSeq = 0;
    input.addEventListener('input', function () {
      clearTimeout(timer);
      var seq = ++searchSeq;
      var q = input.value.trim();
      if (!q) {
        results.innerHTML = '<div class="search-hint">输入关键词开始搜索，按 <kbd>Esc</kbd> 关闭</div>';
        return;
      }
      timer = setTimeout(function () {
        fetch('/api/search?q=' + encodeURIComponent(q), { credentials: 'same-origin' })
          .then(function (r) { return r.json(); })
          .then(function (data) {
            if (seq !== searchSeq) return;
            var items = data.items || [];
            if (!items.length) {
              results.innerHTML = '<div class="search-hint">没有找到与“' + escapeHTML(q) + '”相关的内容</div>';
              return;
            }
            results.innerHTML = items.map(function (it) {
              return '<a class="search-item" href="' + escapeAttr(it.url) + '">' +
                '<svg class="icon icon-xs"><use href="#i-file"></use></svg>' +
                '<div><strong>' + escapeHTML(it.title) + '</strong><span>' + escapeHTML(it.date) + '</span></div>' +
                '</a>';
            }).join('');
          })
          .catch(function () {
            if (seq !== searchSeq) return;
            results.innerHTML = '<div class="search-hint">搜索失败，请稍后再试</div>';
          });
      }, 220);
    });
    input.addEventListener('keydown', function (e) {
      if (e.key === 'Enter') {
        e.preventDefault();
        window.location.href = '/search?q=' + encodeURIComponent(input.value.trim());
      }
    });
  }

  function escapeHTML(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }
  function escapeAttr(s) { return escapeHTML(s).replace(/"/g, '&quot;'); }

  /* ---------- 滚动显现 ---------- */
  function initReveal() {
    var items = $$('.reveal');
    if (!items.length) return;
    if (!('IntersectionObserver' in window)) {
      items.forEach(function (el) { el.classList.add('is-visible'); });
      return;
    }
    var io = new IntersectionObserver(function (entries) {
      entries.forEach(function (entry) {
        if (entry.isIntersecting) {
          entry.target.classList.add('is-visible');
          io.unobserve(entry.target);
        }
      });
    }, { rootMargin: '0px 0px -8% 0px', threshold: 0.05 });
    items.forEach(function (el) { io.observe(el); });
  }

  /* ---------- 回到顶部 ---------- */
  function initBackToTop() {
    var btn = $('#backToTop');
    if (!btn) return;
    var onScroll = function () {
      if (window.scrollY > 480) btn.classList.add('is-visible');
      else btn.classList.remove('is-visible');
    };
    onScroll();
    onScrollFrame(onScroll);
    btn.addEventListener('click', function () {
      window.scrollTo({ top: 0, behavior: scrollBehavior() });
    });
  }

  /* ---------- 阅读进度 ---------- */
  function initProgress() {
    var bar = $('#readingProgress');
    if (!bar || document.body.dataset.page !== 'post') return;
    var onScroll = function () {
      var h = document.documentElement;
      var total = h.scrollHeight - h.clientHeight;
      var percent = total > 0 ? (h.scrollTop / total) * 100 : 0;
      bar.style.width = percent + '%';
    };
    onScroll();
    onScrollFrame(onScroll);
  }

  /* ---------- 打字机 ---------- */
  function initTypewriter() {
    var el = $('#typewriter');
    if (!el) return;
    var raw = el.getAttribute('data-texts') || '';
    var texts = raw.split('\n').map(function (t) { return t.trim(); }).filter(Boolean);
    if (!texts.length) return;
    if (reduceMotion.matches) { el.textContent = texts[0]; return; }
    var index = 0, char = 0, deleting = false;
    function tick() {
      var text = texts[index];
      if (!deleting) {
        char++;
        el.textContent = text.slice(0, char);
        if (char >= text.length) {
          deleting = true;
          return setTimeout(tick, 2200);
        }
      } else {
        char--;
        el.textContent = text.slice(0, char);
        if (char <= 0) {
          deleting = false;
          index = (index + 1) % texts.length;
        }
      }
      setTimeout(tick, deleting ? 32 : 78);
    }
    el.textContent = '';
    setTimeout(tick, 400);
  }

  /* ---------- 运行天数 ---------- */
  function initRunDays() {
    $$('.run-days').forEach(function (el) {
      var date = el.getAttribute('data-date');
      if (!date) return;
      var start = new Date(date.replace(/-/g, '/'));
      if (isNaN(start.getTime())) return;
      var days = Math.max(0, Math.floor((Date.now() - start.getTime()) / 86400000));
      el.textContent = days + ' 天';
    });
  }

  /* ---------- 过期提醒 ---------- */
  function initOutdated() {
    var tip = $('#outdatedTip');
    if (!tip) return;
    var date = tip.getAttribute('data-date');
    var limit = parseInt(tip.getAttribute('data-days') || '0', 10);
    if (!date || !limit) return;
    var start = new Date(date.replace(/-/g, '/'));
    if (isNaN(start.getTime())) return;
    var days = Math.floor((Date.now() - start.getTime()) / 86400000);
    if (days > limit) {
      var target = $('#outdatedDays');
      if (target) target.textContent = days;
      tip.hidden = false;
    }
  }

  /* ---------- 目录高亮 ---------- */
  function initTOC() {
    var nav = $('#tocNav');
    if (!nav) return;
    var links = $$('.toc-link', nav);
    if (!links.length) return;
    var headings = links.map(function (link) {
      return document.getElementById(link.getAttribute('data-target'));
    }).filter(Boolean);
    if (!headings.length) return;
    var onScroll = function () {
      var current = headings[0];
      for (var i = 0; i < headings.length; i++) {
        if (headings[i].getBoundingClientRect().top <= 120) current = headings[i];
      }
      links.forEach(function (link) {
        link.classList.toggle('is-active', link.getAttribute('data-target') === current.id);
      });
    };
    onScroll();
    onScrollFrame(onScroll);
    links.forEach(function (link) {
      link.addEventListener('click', function (e) {
        var id = link.getAttribute('data-target');
        var target = document.getElementById(id);
        if (!target) return;
        e.preventDefault();
        var top = target.getBoundingClientRect().top + window.scrollY - cssPx('--ds-topbar-height', 56) - 16;
        window.scrollTo({ top: top, behavior: scrollBehavior() });
        history.replaceState(null, '', '#' + id);
      });
    });
  }

  /* ---------- 代码块 ---------- */
  function initCodeBlocks() {
    if (window.hljs) {
      $$('.prose pre code').forEach(function (block) {
        try { window.hljs.highlightElement(block); } catch (e) {}
      });
    }
    $$('.prose pre').forEach(function (pre) {
      var code = pre.querySelector('code');
      if (!code) return;
      var langClass = Array.prototype.find.call(code.classList, function (c) { return c.indexOf('language-') === 0; });
      if (langClass) {
        var lang = langClass.replace('language-', '');
        var label = document.createElement('span');
        label.className = 'code-lang';
        label.textContent = lang;
        pre.appendChild(label);
      }
      var btn = document.createElement('button');
      btn.className = 'copy-code';
      btn.type = 'button';
      btn.innerHTML = '<svg class="icon icon-xs"><use href="#i-copy"></use></svg>复制';
      btn.addEventListener('click', function () {
        var text = code.innerText;
        var done = function () { btn.textContent = '已复制'; setTimeout(function () { btn.innerHTML = '<svg class="icon icon-xs"><use href="#i-copy"></use></svg>复制'; }, 1400); };
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(done).catch(function () { fallbackCopy(text); done(); });
        } else {
          fallbackCopy(text);
          done();
        }
      });
      pre.appendChild(btn);
    });
  }

  function fallbackCopy(text) {
    var ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand('copy'); } catch (e) {}
    document.body.removeChild(ta);
  }

  /* ---------- 灯箱 ---------- */
  function initLightbox() {
    var box = $('#lightbox');
    if (!box) return;
    if (document.body.getAttribute('data-lightbox') === 'false') return;
    var img = box.querySelector('img');
    var cap = box.querySelector('.lightbox-cap');
    var ov = createOverlay(box, {
      onClose: function () { img.removeAttribute('src'); }
    });
    var open = function (src, caption) {
      img.src = src;
      cap.textContent = caption || '';
      ov.open();
    };
    box.addEventListener('click', ov.close);

    $$('.prose img, .moment-images img, .photo-item').forEach(function (el) {
      el.addEventListener('click', function (e) {
        if (el.tagName === 'A') e.preventDefault();
        var src = el.tagName === 'IMG' ? el.src : el.getAttribute('href');
        var caption = el.getAttribute('data-caption') || el.getAttribute('alt') || '';
        open(src, caption);
      });
    });
  }

  /* ---------- 评论 ---------- */
  function initComments() {
    var form = $('#commentForm');
    if (!form) return;
    var parentInput = $('#parentId');
    var replyBar = $('#replyBar');
    var replyTarget = $('#replyTarget');
    var textarea = $('#commentContent');
    var charCount = $('#charCount');
    var submitBtn = $('#commentSubmit');
    var captchaImage = $('#captchaImage');
    var captchaNonce = $('#captchaNonce');

    function loadCaptcha() {
      if (!captchaImage) return;
      fetch('/api/captcha', { credentials: 'same-origin' })
        .then(function (r) { return r.json(); })
        .then(function (data) {
          if (!data.enabled) return;
          captchaImage.src = data.image;
          if (captchaNonce) captchaNonce.value = data.nonce;
        })
        .catch(function () {});
    }
    if (captchaImage) {
      loadCaptcha();
      captchaImage.addEventListener('click', loadCaptcha);
      captchaImage.addEventListener('keydown', function (e) {
        if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); loadCaptcha(); }
      });
    }

    if (textarea && charCount) {
      var updateCount = function () { charCount.textContent = textarea.value.length; };
      textarea.addEventListener('input', updateCount);
      updateCount();
    }

    $$('.reply-btn').forEach(function (btn) {
      btn.addEventListener('click', function () {
        var id = btn.getAttribute('data-id');
        var author = btn.getAttribute('data-author') || '';
        if (parentInput) parentInput.value = id;
        if (replyTarget) replyTarget.textContent = '@' + author;
        if (replyBar) replyBar.hidden = false;
        form.scrollIntoView({ behavior: 'smooth', block: 'center' });
        setTimeout(function () { if (textarea) textarea.focus(); }, 300);
      });
    });
    var cancelReply = $('#cancelReply');
    if (cancelReply) {
      cancelReply.addEventListener('click', function () {
        if (parentInput) parentInput.value = '0';
        if (replyBar) replyBar.hidden = true;
      });
    }

    var imageBtn = $('#commentImageBtn');
    var imageInput = $('#commentImageInput');
    if (imageBtn && imageInput) {
      imageBtn.addEventListener('click', function () { imageInput.click(); });
      imageInput.addEventListener('change', function () {
        var file = imageInput.files && imageInput.files[0];
        if (!file) return;
        if (file.size > 5 * 1024 * 1024) { toast('图片不能超过 5MB'); return; }
        var fd = new FormData();
        fd.append('file', file);
        imageBtn.disabled = true;
        fetch('/api/upload/comment', { method: 'POST', body: fd, credentials: 'same-origin' })
          .then(function (r) { return r.json(); })
          .then(function (data) {
            if (!data.url) throw new Error(data.error || '上传失败');
            var snippet = '![](' + data.url + ')';
            var start = textarea.selectionStart || textarea.value.length;
            textarea.value = textarea.value.slice(0, start) + snippet + textarea.value.slice(start);
            textarea.dispatchEvent(new Event('input'));
            toast('图片已插入');
          })
          .catch(function (err) { toast(err.message || '上传失败'); })
          .finally(function () { imageBtn.disabled = false; imageInput.value = ''; });
      });
    }

    form.addEventListener('submit', function (e) {
      e.preventDefault();
      var data = {
        post_id: parseInt(form.post_id.value || '0', 10),
        moment_id: parseInt(form.moment_id ? form.moment_id.value || '0' : '0', 10),
        parent_id: parseInt(parentInput ? parentInput.value : '0', 10) || 0,
        author: form.author.value.trim(),
        email: form.email.value.trim(),
        website: form.website.value.trim(),
        content: form.content.value.trim(),
        private: form.private ? form.private.checked : false,
        notify: form.notify ? form.notify.checked : true,
        website_confirm: form.website_confirm.value,
        captcha_nonce: captchaNonce ? captchaNonce.value : '',
        captcha_answer: form.captcha_answer ? form.captcha_answer.value : ''
      };
      if (!data.author) { toast('请填写昵称'); return; }
      if (data.content.length < 2) { toast('评论内容太短'); return; }
      submitBtn.disabled = true;
      postJSON('/api/comments', data)
        .then(function (res) {
          toast(res.message || '评论已提交');
          form.reset();
          if (parentInput) parentInput.value = '0';
          if (replyBar) replyBar.hidden = true;
          setTimeout(function () { window.location.reload(); }, 1200);
        })
        .catch(function (err) {
          toast(err.message || '提交失败');
          if (captchaImage) loadCaptcha();
        })
        .finally(function () { submitBtn.disabled = false; });
    });

    // 评论锚点高亮
    if (window.location.hash.indexOf('#comment-') === 0) {
      var target = document.querySelector(window.location.hash);
      if (target) {
        target.style.transition = 'background .6s ease';
        target.style.background = 'var(--ds-color-accent-soft)';
        setTimeout(function () { target.style.background = ''; }, 2400);
      }
    }
  }

  /* ---------- 瞬间 ---------- */
  function initMoments() {
    $$('.moment-like').forEach(function (btn) {
      btn.addEventListener('click', function () {
        var id = btn.getAttribute('data-id');
        postJSON('/api/moments/' + id + '/like', {})
          .then(function (res) {
            var span = btn.querySelector('span');
            if (span) span.textContent = res.likes;
            btn.classList.add('is-liked');
          })
          .catch(function (err) { toast(err.message || '操作失败'); });
      });
    });
    $$('.moment-comment-toggle').forEach(function (btn) {
      btn.addEventListener('click', function () {
        var form = document.getElementById(btn.getAttribute('data-target'));
        if (form) {
          form.hidden = !form.hidden;
          if (!form.hidden) form.querySelector('input[name="author"]').focus();
        }
      });
    });
    $$('.moment-form').forEach(function (form) {
      form.addEventListener('submit', function (e) {
        e.preventDefault();
        var data = {
          moment_id: parseInt(form.getAttribute('data-moment-id'), 10),
          author: form.author.value.trim(),
          email: form.email.value.trim(),
          content: form.content.value.trim(),
          notify: true
        };
        if (!data.author) { toast('请填写昵称'); return; }
        if (!data.content) { toast('写点什么再发送吧'); return; }
        postJSON('/api/comments', data)
          .then(function (res) {
            toast(res.message || '评论已提交');
            setTimeout(function () { window.location.reload(); }, 1000);
          })
          .catch(function (err) { toast(err.message || '提交失败'); });
      });
    });
  }

  /* ---------- 友链申请 ---------- */
  function initLinkApply() {
    var form = $('#linkApplyForm');
    if (!form) return;
    form.addEventListener('submit', function (e) {
      e.preventDefault();
      var fd = new FormData(form);
      var btn = form.querySelector('button[type="submit"]');
      btn.disabled = true;
      fetch('/links/apply', { method: 'POST', body: fd, credentials: 'same-origin' })
        .then(function (r) { return r.json(); })
        .then(function (data) {
          if (data.ok === false) throw new Error(data.error || '提交失败');
          toast(data.message || '申请已提交');
          form.reset();
        })
        .catch(function (err) { toast(err.message || '提交失败'); })
        .finally(function () { btn.disabled = false; });
    });
  }

  /* ---------- 复制 ---------- */
  function initCopyLinks() {
    $$('.copy-link').forEach(function (btn) {
      btn.addEventListener('click', function () {
        var text = btn.getAttribute('data-url') || '';
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(function () { toast('已复制'); });
        } else {
          fallbackCopy(text);
          toast('已复制');
        }
      });
    });
  }

  /* ---------- 分享 ---------- */
  function initShare() {
    var shareBtn = $('#shareBtn');
    var modal = $('#shareModal');
    if (!shareBtn || !modal) return;
    var closeBtn = $('#shareClose');
    var qrBox = $('#shareQr');
    var linkInput = $('#shareLinkInput');
    var qrDone = false;
    var ov = createOverlay(modal, { lockScroll: false });

    // 二维码由 qrcode-generator（全局 qrcode）生成，首次打开分享时构建
    function buildQr() {
      if (qrDone || !qrBox || typeof window.qrcode !== 'function') return;
      var text = linkInput ? linkInput.value : window.location.href;
      try {
        var qr = window.qrcode(0, 'M');
        qr.addData(text);
        qr.make();
        qrBox.innerHTML = qr.createImgTag(4, 8, '文章链接二维码');
        qrDone = true;
      } catch (e) {}
    }

    shareBtn.addEventListener('click', function () {
      buildQr();
      ov.open();
    });
    if (closeBtn) closeBtn.addEventListener('click', ov.close);
    modal.addEventListener('click', function (e) { if (e.target === modal) ov.close(); });

    var copyBtn = $('#copyShareLink');
    if (copyBtn && linkInput) {
      copyBtn.addEventListener('click', function () {
        linkInput.select();
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(linkInput.value).then(function () { toast('链接已复制'); });
        } else {
          fallbackCopy(linkInput.value);
          toast('链接已复制');
        }
      });
    }
    var nativeBtn = $('#nativeShare');
    if (nativeBtn) {
      nativeBtn.addEventListener('click', function () {
        if (navigator.share) {
          navigator.share({ title: document.title, url: linkInput.value }).catch(function () {});
        } else {
          fallbackCopy(linkInput.value);
          toast('系统分享不可用，链接已复制');
        }
      });
    }
  }

  /* ---------- 浮窗评论 ---------- */
  function initFloatingComments() {
    var section = document.querySelector('.comments-section.display-floating');
    if (!section) return;
    var shape = section.getAttribute('data-fab-shape') || 'capsule';
    var countEl = section.querySelector('.section-head h2 em');
    var count = countEl ? countEl.textContent : '0';
    var fab = document.createElement('button');
    fab.type = 'button';
    fab.className = 'comment-fab' + (shape === 'circle' ? ' circle' : '');
    fab.setAttribute('aria-label', '打开评论');
    fab.innerHTML = '<svg class="icon"><use href="#i-message"></use></svg>' +
      (shape === 'circle' ? '' : '<span>评论</span><em class="count">' + count + '</em>');
    var ov = createOverlay(section, {
      lockScroll: false,
      onOpen: function () {
        fab.setAttribute('aria-expanded', 'true');
        var top = section.getBoundingClientRect().top + window.scrollY - cssPx('--ds-topbar-height', 56) - 16;
        window.scrollTo({ top: top, behavior: scrollBehavior() });
      },
      onClose: function () { fab.setAttribute('aria-expanded', 'false'); }
    });
    fab.addEventListener('click', function () {
      if (ov.isOpen()) ov.close();
      else ov.open();
    });
    document.body.appendChild(fab);
  }


  /* ---------- 启动 ---------- */
  document.addEventListener('DOMContentLoaded', function () {
    initTheme();
    initNavbar();
    initTopbarCover();
    initNavMenus();
    initDrawer();
    initSearch();
    initReveal();
    initBackToTop();
    initWideToggle();
    initArchiveChart();
    initCommentShortcut();
    initExternalConfirm();
    initProgress();
    initTypewriter();
    initRunDays();
    initOutdated();
    initTOC();
    initCodeBlocks();
    initLightbox();
    initComments();
    initFloatingComments();
    initMoments();
    initLinkApply();
    initCopyLinks();
    initShare();
  });
})();
