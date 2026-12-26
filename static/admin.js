/* =========================================================
 * Fool Blog Admin — 01 编辑室 交互脚本
 * 兼容全部后台模板调用的全局函数 + 单左栏高亮 / SPA 局部刷新
 * ========================================================= */

/* ---- 分页跳页（与前台 app.js 同逻辑，后台未引 app.js） ---- */
function pgJump(form, last) {
  var input = form.querySelector('input[name="page"]');
  var n = parseInt(input.value, 10);
  if (isNaN(n)) return false;
  if (n < 1) n = 1;
  if (n > last) n = last;
  var params = new URLSearchParams(location.search);
  params.set('page', n);
  location.search = params.toString();
  return false;
}

/* ---- 自定义确认弹窗 ---- */
function showModal(options) {
  return new Promise(function(resolve) {
    var type = options.type || 'warning';
    var icons = { warning: 'fa-exclamation-triangle', danger: 'fa-trash-o', info: 'fa-info-circle' };
    var overlay = document.createElement('div');
    overlay.className = 'modal-overlay';
    overlay.innerHTML = '<div class="modal-box">'
      + '<div class="modal-title ' + type + '"><i class="fa ' + (icons[type] || icons.warning) + '"></i>' + (options.title || '确认操作') + '</div>'
      + '<p class="modal-msg">' + (options.msg || '确定要执行此操作吗？') + '</p>'
      + '<div class="modal-actions">'
      + '<button type="button" class="btn" id="modal-cancel">取消</button>'
      + '<button type="button" class="btn ' + (type === 'danger' ? 'danger' : 'primary') + '" id="modal-confirm">' + (options.confirmText || '确定') + '</button>'
      + '</div></div>';
    document.body.appendChild(overlay);
    requestAnimationFrame(function() { overlay.classList.add('show'); });

    function close(result) {
      overlay.classList.remove('show');
      setTimeout(function() { overlay.remove(); }, 200);
      resolve(result);
    }

    overlay.querySelector('#modal-cancel').addEventListener('click', function() { close(false); });
    overlay.querySelector('#modal-confirm').addEventListener('click', function() { close(true); });
    overlay.addEventListener('click', function(e) { if (e.target === overlay) close(false); });
    document.addEventListener('keydown', function escClose(e) {
      if (e.key === 'Escape' && document.body.contains(overlay)) { close(false); document.removeEventListener('keydown', escClose); }
      else if (!document.body.contains(overlay)) { document.removeEventListener('keydown', escClose); }
    });
  });
}

function showInputModal(options) {
  return new Promise(function(resolve) {
    var overlay = document.createElement('div');
    overlay.className = 'modal-overlay';
    overlay.innerHTML = '<div class="modal-box" style="max-width:420px">'
      + '<div class="modal-title info"><i class="fa fa-key"></i>' + (options.title || '请输入') + '</div>'
      + '<div style="margin-bottom:16px">'
      + '<p style="margin:0 0 10px;font-size:13.5px;color:var(--text-secondary)">' + (options.msg || '') + '</p>'
      + '<input type="' + (options.type || 'password') + '" id="modal-input" class="modal-input" placeholder="' + (options.placeholder || '') + '">'
      + '<p id="modal-input-error" style="margin:6px 0 0;font-size:12px;color:var(--error);display:none">' + (options.errorMsg || '输入不合法') + '</p>'
      + '</div>'
      + '<div class="modal-actions">'
      + '<button type="button" class="btn" id="modal-cancel">取消</button>'
      + '<button type="button" class="btn primary" id="modal-confirm">' + (options.confirmText || '确定') + '</button>'
      + '</div></div>';
    document.body.appendChild(overlay);
    requestAnimationFrame(function() { overlay.classList.add('show'); });
    var input = overlay.querySelector('#modal-input');
    var error = overlay.querySelector('#modal-input-error');
    setTimeout(function() { input.focus(); }, 100);

    function close(result) {
      overlay.classList.remove('show');
      setTimeout(function() { overlay.remove(); }, 200);
      resolve(result);
    }
    overlay.querySelector('#modal-cancel').addEventListener('click', function() { close(null); });
    overlay.querySelector('#modal-confirm').addEventListener('click', function() {
      var val = input.value.trim();
      if (options.validate && !options.validate(val)) { error.style.display = 'block'; input.focus(); return; }
      error.style.display = 'none';
      close(val);
    });
    input.addEventListener('keydown', function(e) { if (e.key === 'Enter') overlay.querySelector('#modal-confirm').click(); });
    overlay.addEventListener('click', function(e) { if (e.target === overlay) close(null); });
  });
}

/* ---- 删除行（articles 里的 <button onclick="deleteItem(...)"> 调用） ---- */
function deleteItem(url, btn, msg) {
  if (btn) btn.disabled = true;
  showModal({ type: 'danger', title: '确认删除', msg: msg || '删除后无法恢复，确定要删除吗？', confirmText: '删除' })
    .then(function(ok) {
      if (!ok) { if (btn) btn.disabled = false; return; }
      fetch(url, { method: 'POST', redirect: 'follow' })
        .then(function(r) {
          if (r.ok) {
            showToast('删除成功', 'success');
            if (btn && btn.closest) {
              var tr = btn.closest('tr');
              if (tr) { tr.style.opacity = '0'; setTimeout(function() { tr.remove(); }, 240); }
            } else {
              location.reload();
            }
          } else {
            if (btn) btn.disabled = false;
            showToast('操作失败', 'error');
          }
        })
        .catch(function() { if (btn) btn.disabled = false; showToast('网络错误', 'error'); });
    });
}

/* ---- 侧栏当前页匹配与高亮（最长前缀匹配，/admin 单独精确匹配） ---- */
function syncSidebarActive(url) {
  url = url || location.pathname + location.search;
  var cleanPath = url.split('?')[0];
  var params = new URLSearchParams(url.indexOf('?') >= 0 ? url.slice(url.indexOf('?')) : '');
  var isNew = cleanPath === '/admin/articles/new';
  var isTrash = params.get('trash') === '1';
  var best = null, bestScore = -1;
  document.querySelectorAll('#sbNav .nav-item').forEach(function(a) {
    var href = a.getAttribute('href');
    if (!href) return;
    a.classList.remove('active');
    if (href === '/admin/articles' && (isNew || isTrash)) return;
    if (href === '/admin/articles/new' && !isNew) return;
    var hit = false;
    var score = 0;
    if (href === '/admin') { hit = cleanPath === '/admin'; score = 10; }
    else if (cleanPath === href || cleanPath.indexOf(href + '/') === 0) { hit = true; score = href.length; }
    if (hit && score > bestScore) { best = a; bestScore = score; }
  });
  if (best) {
    best.classList.add('active');
    var grp = best.closest('.sb-group');
    if (grp) {
      var catEl = grp.querySelector('.sb-group-lb');
      var crumb = document.querySelector('.admin-topbar .tb-cat');
      if (catEl && crumb) crumb.textContent = catEl.textContent.trim();
    }
  }
}

/* ---- 页面初始化（首次加载与 SPA 局部刷新共用） ---- */
function initAdminDynamic(root) {
  root = root || document;
  // textarea 自动高度（表单辅助输入，不碰 Markdown 编辑器本体）
  root.querySelectorAll('textarea.auto-resize').forEach(function(ta) {
    if (ta.dataset.resizeBound) return;
    ta.dataset.resizeBound = '1';
    function resize() {
      ta.style.height = 'auto';
      if (ta.scrollHeight > 0) ta.style.height = (ta.scrollHeight + 2) + 'px';
    }
    ta.addEventListener('input', resize);
    resize();
  });
  syncSidebarActive();
}

/* ---- SPA 局部刷新（只针对侧栏导航链接与分页/筛选，不拦截表单内嵌脚本特殊页） ---- */
(function() {
  if (window.__adminSPAReady) return;
  window.__adminSPAReady = true;

  var cache = {};
  var spabar = null;
  function setLoading(on) {
    if (!spabar) {
      spabar = document.createElement('div');
      spabar.id = 'admin-spa-bar';
      document.body.appendChild(spabar);
    }
    spabar.classList.toggle('on', !!on);
  }

  function runScripts(container) {
    container.querySelectorAll('script').forEach(function(old) {
      var s = document.createElement('script');
      if (old.src) s.src = old.src;
      else s.textContent = old.textContent;
      old.parentNode.replaceChild(s, old);
    });
  }

  // 含复杂编辑器/裁剪/自定义顶层脚本的页面走整页跳转更稳妥
  function isComplexTarget(href) {
    return href.indexOf('/admin/articles/new') === 0 ||
           (/\/admin\/articles\/\d+\/edit/.test(href));
  }

  function navigate(url, push) {
    if (isComplexTarget(url)) { location.href = url; return; }
    if (push !== false) history.pushState({ spa: true }, '', url);
    setLoading(true);

    function applyHTML(html) {
      var doc = new DOMParser().parseFromString(html, 'text/html');
      var nb = doc.querySelector('.admin-body');
      var title = doc.querySelector('.admin-topbar h1');
      var ttag = doc.querySelector('title');
      if (!nb) { location.href = url; return; }

      var body = document.querySelector('.admin-body');
      body.innerHTML = nb.innerHTML;
      runScripts(body);
      if (title) document.querySelector('.admin-topbar h1').textContent = title.textContent;
      if (ttag) document.title = ttag.textContent;
      window.scrollTo(0, 0);
      document.documentElement.scrollTop = 0;
      syncSidebarActive(url);
      initAdminDynamic(body);
      setLoading(false);
    }

    fetch(url, { credentials: 'same-origin' })
      .then(function(res) {
        if (!res.ok) throw new Error(res.status);
        return res.text();
      })
      .then(applyHTML)
      .catch(function() { setLoading(false); location.href = url; });
  }

  document.addEventListener('click', function(e) {
    // 侧栏链接
    var sbLink = e.target.closest && e.target.closest('#sbNav a.nav-item');
    if (sbLink) {
      closeDrawer();
      if (e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0) return;
      var h = sbLink.getAttribute('href');
      if (!h || h.charAt(0) !== '/') return;
      e.preventDefault();
      navigate(h);
      return;
    }
    // 主区内分页页码/筛选链接（非 /edit /new /preview /export /restore 等写操作或特殊流）
    var mainLink = e.target.closest && e.target.closest('.admin-body .pagination a, .admin-body .art-tabs a');
    if (mainLink && !e.ctrlKey && !e.metaKey && !e.shiftKey && e.button === 0) {
      var mh = mainLink.getAttribute('href');
      if (mh && mh.charAt(0) === '/' && !isComplexTarget(mh)) {
        e.preventDefault();
        navigate(mh);
      }
    }
  });

  window.addEventListener('popstate', function() { navigate(location.pathname + location.search, false); });
  window.__adminSpaNavigate = navigate;

  /* ---- 移动端抽屉 ---- */
  function openDrawer() {
    var sb = document.getElementById('adminSidebar');
    var mask = document.getElementById('sbDrawerMask');
    if (sb) sb.classList.add('open');
    if (mask) mask.classList.add('show');
  }
  function closeDrawer() {
    var sb = document.getElementById('adminSidebar');
    var mask = document.getElementById('sbDrawerMask');
    if (sb) sb.classList.remove('open');
    if (mask) mask.classList.remove('show');
  }
  document.addEventListener('click', function(e) {
    if (e.target.closest && e.target.closest('#sidebarToggle')) {
      e.stopPropagation();
      var sb = document.getElementById('adminSidebar');
      if (sb && sb.classList.contains('open')) closeDrawer(); else openDrawer();
    } else if (e.target.id === 'sbDrawerMask') {
      closeDrawer();
    }
  });

  /* ---- 侧栏搜索过滤 + 快捷键 ---- */
  document.addEventListener('input', function(e) {
    if (e.target.id !== 'sideSearch') return;
    var q = e.target.value.trim().toLowerCase();
    var box = e.target.closest('.sb-search');
    if (box) box.classList.toggle('has-value', q.length > 0);
    var any = false;
    document.querySelectorAll('#sbNav .sb-group').forEach(function(g) {
      var hitG = false;
      g.querySelectorAll('.nav-item').forEach(function(a) {
        var hay = (a.textContent + ' ' + (a.getAttribute('data-kw') || '')).toLowerCase();
        var terms = q ? q.split(/\s+/).filter(Boolean) : [];
        var hit = terms.every(function(t) { return hay.indexOf(t) !== -1; });
        a.style.display = hit ? '' : 'none';
        if (hit) hitG = true;
      });
      g.style.display = (!q || hitG) ? '' : 'none';
      if (hitG) any = true;
    });
    var empty = document.getElementById('sbEmpty');
    if (empty) empty.style.display = (!q || any) ? 'none' : 'block';
  });

  document.addEventListener('keydown', function(e) {
    var inp = document.getElementById('sideSearch');
    if (!inp) return;
    if (e.key === '/' && document.activeElement !== inp && !/INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName)) {
      e.preventDefault();
      inp.focus();
    }
    if (e.target === inp) {
      if (e.key === 'Escape') { inp.value = ''; inp.dispatchEvent(new Event('input', { bubbles: true })); inp.blur(); }
      if (e.key === 'Enter') {
        var first = [...document.querySelectorAll('#sbNav .nav-item')].find(function(a) { return a.style.display !== 'none'; });
        if (first) { e.preventDefault(); location.href = first.getAttribute('href'); }
      }
    }
    // Ctrl+K 聚焦侧栏搜索
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k' && !/INPUT|TEXTAREA/.test(document.activeElement.tagName)) {
      e.preventDefault();
      if (window.innerWidth <= 980) openDrawer();
      inp.focus();
      inp.select();
    }
  });

  document.addEventListener('click', function(e) {
    if (e.target.closest && e.target.closest('#sideSearchClear')) {
      var inp = document.getElementById('sideSearch');
      if (inp) { inp.value = ''; inp.dispatchEvent(new Event('input', { bubbles: true })); inp.focus(); }
    }
  });

  /* ---- 明暗模式 ---- */
  document.addEventListener('DOMContentLoaded', function() {
    var ml = document.getElementById('adminModeLight');
    var md = document.getElementById('adminModeDark');
    function syncMode() {
      var dark = md && md.checked;
      document.documentElement.classList.toggle('dark', !!dark);
      localStorage.setItem('darkMode', dark ? 'true' : 'false');
      if (ml) ml.checked = !dark;
      if (md) md.checked = !!dark;
    }
    if (ml) ml.addEventListener('change', syncMode);
    if (md) md.addEventListener('change', syncMode);
    if (ml && md) { var isDark = document.documentElement.classList.contains('dark'); ml.checked = !isDark; md.checked = isDark; }
    initAdminDynamic(document);
  });
})();
