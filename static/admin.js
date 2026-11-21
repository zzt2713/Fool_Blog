// 自定义模态框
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
      + '<button class="btn" id="modal-cancel">取消</button>'
      + '<button class="btn ' + (type === 'danger' ? 'danger' : 'primary') + '" id="modal-confirm">' + (options.confirmText || '确定') + '</button>'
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
    overlay.addEventListener('click', function(e) {
      if (e.target === overlay) close(false);
    });
  });
}

// 异步删除 + toast
function deleteItem(url, btn, msg) {
  showModal({
    type: 'danger',
    title: '确认删除',
    msg: msg || '删除后无法恢复，确定要删除吗？',
    confirmText: '删除'
  }).then(function(ok) {
    if (!ok) return;
    fetch(url, { method: 'POST', redirect: 'follow' })
      .then(function(r) {
        if (r.ok) {
          showToast('删除成功', 'success');
          var tr = btn.closest('tr');
          if (tr) {
            tr.style.transition = 'opacity 0.3s, transform 0.3s';
            tr.style.opacity = '0';
            tr.style.transform = 'translateX(20px)';
            setTimeout(function() { tr.remove(); }, 300);
          }
        } else {
          r.text().then(function(t) {
            var m = t.match(/<div class="alert[^"]*">([\s\S]*?)<\/div>/);
            showToast(m ? m[1].trim() : '操作失败', 'error');
          });
        }
      })
      .catch(function() { showToast('网络错误', 'error'); });
  });
}

document.addEventListener('DOMContentLoaded', function() {
  // textarea 自动高度
  document.querySelectorAll('textarea.auto-resize').forEach(function(ta) {
    function resize() {
      ta.style.height = 'auto';
      var border = ta.offsetHeight - ta.clientHeight;
      ta.style.height = (ta.scrollHeight + border) + 'px';
    }
    ta.addEventListener('input', resize);
    resize();
  });

  // 明/暗模式分段开关
  var modeLight = document.getElementById('adminModeLight');
  var modeDark = document.getElementById('adminModeDark');
  if (modeLight && modeDark) {
    // 暗黑状态由 head 内联脚本先行恢复，这里把选中项对齐到实际模式
    modeDark.checked = document.documentElement.classList.contains('dark');
    modeLight.checked = !modeDark.checked;
    var onModeChange = function() {
      var isDark = modeDark.checked;
      document.documentElement.classList.toggle('dark', isDark);
      localStorage.setItem('darkMode', isDark);
    };
    modeLight.addEventListener('change', onModeChange);
    modeDark.addEventListener('change', onModeChange);
  }

  // ---- 侧栏会话卡片：当前页高亮 + 导轨分类切换 ----
  var path = location.pathname;
  var convs = document.querySelectorAll('.conv-list .conv');
  var groups = document.querySelectorAll('.conv-group');
  var railBtns = document.querySelectorAll('.admin-rail .rail-btn[data-cat]');
  var activeCat = 'home';

  // 找出当前页对应的会话卡片（最长前缀匹配，避免 /admin 命中一切）
  var best = null, bestLen = -1;
  convs.forEach(function(a) {
    var href = a.getAttribute('href');
    if (!href) return;
    var hit = (href === path || path === href + '/') ||
              (href !== '/admin' && path.indexOf(href) === 0);
    if (hit && href.length > bestLen) { best = a; bestLen = href.length; }
  });
  if (best) {
    best.classList.add('active');
    var g = best.closest('.conv-group');
    if (g) activeCat = g.getAttribute('data-cat') || 'home';
  } else {
    // /admin 本身 -> 仪表盘
    var dash = document.querySelector('.conv[data-key="dash"]');
    if (dash) { dash.classList.add('active'); activeCat = 'home'; }
  }

  function showCat(cat) {
    groups.forEach(function(g) {
      g.classList.toggle('on', g.getAttribute('data-cat') === cat);
    });
    railBtns.forEach(function(b) {
      b.classList.toggle('on', b.getAttribute('data-cat') === cat);
    });
  }

  railBtns.forEach(function(btn) {
    btn.addEventListener('click', function() {
      var cat = this.getAttribute('data-cat');
      showCat(cat);
      // 跳到该分类第一项：优先走 SPA 局部刷新，没有 SPA 时回退整页跳转
      var first = null;
      groups.forEach(function(g) {
        if (first) return;
        if (g.getAttribute('data-cat') === cat) first = g.querySelector('.conv');
      });
      if (!first) return;
      if (window.__adminSpaNavigate) {
        window.__adminSpaNavigate(first.getAttribute('href'));
      } else {
        location.href = first.getAttribute('href');
      }
    });
  });

  showCat(activeCat);

  // ---- 侧栏搜索：输入关键词过滤会话卡片 ----
  var sideSearch = document.getElementById('sideSearch');
  var sideSearchClear = document.getElementById('sideSearchClear');
  var searchBox = sideSearch ? sideSearch.closest('.side-search') : null;
  var convList = document.querySelector('.conv-list');
  var emptyTip = null;

  function runSearch() {
    var q = (sideSearch.value || '').trim().toLowerCase();
    searchBox.classList.toggle('has-value', q.length > 0);

    if (!q) {
      // 清空搜索：恢复当前分类的显示
      showCat(activeCat);
      if (emptyTip) { emptyTip.remove(); emptyTip = null; }
      return;
    }

    // 有搜索词：跨所有分组搜索，按名称/描述匹配
    var anyHit = false;
    groups.forEach(function(g) {
      var grpHit = false;
      g.querySelectorAll('.conv').forEach(function(a) {
        var nm = (a.querySelector('.conv-nm') || {}).textContent || '';
        var pv = (a.querySelector('.conv-pv') || {}).textContent || '';
        var tm = (a.querySelector('.conv-tm') || {}).textContent || '';
        // data-kw 是隐藏的搜索关键词（同义词/功能描述），让「改站点」这类意图也能命中
        var kw = a.getAttribute('data-kw') || '';
        var hay = (nm + ' ' + pv + ' ' + tm + ' ' + kw).toLowerCase();
        // 空格分隔的多词：全部命中才算匹配
        var terms = q.split(/\s+/).filter(Boolean);
        var hit = terms.every(function(t){ return hay.indexOf(t) !== -1; });
        a.style.display = hit ? '' : 'none';
        if (hit) grpHit = true;
      });
      g.classList.toggle('on', grpHit);
      if (grpHit) anyHit = true;
    });

    // 无结果提示
    if (!anyHit) {
      if (!emptyTip) {
        emptyTip = document.createElement('div');
        emptyTip.className = 'conv-empty';
        emptyTip.innerHTML = '<i class="fa fa-search"></i>没有匹配的功能<br>试试「文章」「评论」「设置」';
        convList.appendChild(emptyTip);
      }
    } else if (emptyTip) {
      emptyTip.remove();
      emptyTip = null;
    }
  }

  if (sideSearch) {
    sideSearch.addEventListener('input', runSearch);
    sideSearch.addEventListener('keydown', function(e) {
      if (e.key === 'Escape') { sideSearch.value = ''; runSearch(); sideSearch.blur(); }
      // 回车跳转到第一个命中项
      if (e.key === 'Enter') {
        var firstVisible = null;
        groups.forEach(function(g) {
          if (firstVisible || !g.classList.contains('on')) return;
          g.querySelectorAll('.conv').forEach(function(a) {
            if (!firstVisible && a.style.display !== 'none') firstVisible = a;
          });
        });
        if (firstVisible) location.href = firstVisible.getAttribute('href');
      }
    });
    if (sideSearchClear) {
      sideSearchClear.addEventListener('click', function() {
        sideSearch.value = '';
        runSearch();
        sideSearch.focus();
      });
    }
    // Ctrl/Cmd + K 聚焦搜索
    document.addEventListener('keydown', function(e) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        sideSearch.focus();
        sideSearch.select();
      }
    });
  }

  // 侧边栏折叠切换（移动端）
  var sidebarToggle = document.getElementById('sidebarToggle');
  var sidebar = document.querySelector('.admin-sidebar');
  var adminMain = document.querySelector('.admin-main');
  if (sidebarToggle && sidebar) {
    // 移动端抽屉遮罩
    var mask = document.createElement('div');
    mask.className = 'sidebar-mask';
    document.body.appendChild(mask);

    function openSidebar() {
      sidebar.classList.add('open');
      mask.classList.add('show');
    }
    function closeSidebar() {
      sidebar.classList.remove('open');
      mask.classList.remove('show');
    }

    sidebarToggle.addEventListener('click', function(e) {
      e.stopPropagation();
      if (sidebar.classList.contains('open')) closeSidebar();
      else openSidebar();
    });
    mask.addEventListener('click', closeSidebar);
    // 点击主区关闭（保留原行为）
    if (adminMain) {
      adminMain.addEventListener('click', function() {
        if (sidebar.classList.contains('open')) closeSidebar();
      });
    }
    // 点侧栏里的链接后自动收起抽屉
    sidebar.addEventListener('click', function(e) {
      if (e.target.closest('.conv')) closeSidebar();
    });
  }

  // 数字滚动动画（统计卡片）
  document.querySelectorAll('.stat-card .num').forEach(function(el) {
    var text = el.textContent.trim();
    var num = parseInt(text, 10);
    if (isNaN(num) || num === 0) return;
    var duration = 800;
    var start = performance.now();
    el.textContent = '0';
    function animate(now) {
      var progress = Math.min((now - start) / duration, 1);
      var ease = 1 - Math.pow(1 - progress, 3);
      el.textContent = Math.floor(ease * num).toLocaleString();
      if (progress < 1) requestAnimationFrame(animate);
    }
    requestAnimationFrame(animate);
  });
});

// 自定义输入框模态框（重置密码、设置值等）
function showInputModal(options) {
  return new Promise(function(resolve) {
    var overlay = document.createElement('div');
    overlay.className = 'modal-overlay';
    overlay.innerHTML = '<div class="modal-box" style="max-width:420px">'
      + '<div class="modal-title info"><i class="fa fa-key"></i>' + (options.title || '请输入') + '</div>'
      + '<div style="padding:0 0 20px">'
      + '<p style="margin:0 0 12px;font-size:14px;color:var(--text-secondary)">' + (options.msg || '') + '</p>'
      + '<input type="' + (options.type || 'password') + '" id="modal-input" placeholder="' + (options.placeholder || '') + '" class="modal-input">'
      + '<p id="modal-input-error" style="margin:8px 0 0;font-size:13px;color:var(--danger);display:none">' + (options.errorMsg || '输入不合法') + '</p>'
      + '</div>'
      + '<div class="modal-actions" style="padding:0 0 0">'
      + '<button class="btn" id="modal-cancel">取消</button>'
      + '<button class="btn primary" id="modal-confirm">' + (options.confirmText || '确定') + '</button>'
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
      if (options.validate && !options.validate(val)) {
        error.style.display = 'block';
        input.focus();
        return;
      }
      error.style.display = 'none';
      close(val);
    });
    input.addEventListener('keydown', function(e) {
      if (e.key === 'Enter') {
        overlay.querySelector('#modal-confirm').click();
      }
    });
    overlay.addEventListener('click', function(e) {
      if (e.target === overlay) close(null);
    });
  });
}

/* ============================================================
   侧栏局部刷新（SPA 式导航）
   点侧栏链接时 fetch 目标页，只替换 .admin-body 内容，
   保持外框/侧栏/滚动位置，避免整页白屏重载。
   ============================================================ */
(function () {
  if (window.__adminSPAReady) return;
  window.__adminSPAReady = true;

  var body = document.querySelector('.admin-body');
  if (!body) return;

  // 用「无外框」查询参数也可以，但这里直接解析整页 HTML 取 .admin-body
  var cache = {};

  function setLoading(on) {
    var bar = document.getElementById('admin-spa-bar');
    if (!bar) {
      if (!on) return;
      bar = document.createElement('div');
      bar.id = 'admin-spa-bar';
      document.body.appendChild(bar);
    }
    bar.classList.toggle('on', on);
  }

  function extract(html) {
    var doc = new DOMParser().parseFromString(html, 'text/html');
    var nb = doc.querySelector('.admin-body');
    var title = doc.querySelector('.admin-topbar h1');
    return {
      html: nb ? nb.innerHTML : '',
      title: title ? title.textContent : '',
    };
  }

  function runScripts(container) {
    // 内联 <script> 通过 innerHTML 插入不会执行，需要手动重建
    container.querySelectorAll('script').forEach(function (old) {
      var s = document.createElement('script');
      if (old.src) {
        s.src = old.src;
      } else {
        s.textContent = old.textContent;
      }
      old.parentNode.replaceChild(s, old);
    });
  }

  function navigate(url, push) {
    if (push !== false) history.pushState({ spa: true }, '', url);
    setLoading(true);

    var doIt = function (html) {
      var r = extract(html);
      if (!r.html) { location.href = url; return; }

      body.style.opacity = '0';
      body.style.transition = 'opacity .12s ease';

      setTimeout(function () {
        body.innerHTML = r.html;
        runScripts(body);
        var h1 = document.querySelector('.admin-topbar h1');
        if (h1 && r.title) h1.textContent = r.title;
        body.style.opacity = '1';
        window.scrollTo(0, 0);
        document.documentElement.scrollTop = 0;

        // 同步侧栏激活态
        document.querySelectorAll('.conv-list .conv').forEach(function (a) {
          var href = a.getAttribute('href');
          var hit = (href === url) || (href !== '/admin' && url.indexOf(href) === 0);
          a.classList.toggle('active', hit);
        });
        setLoading(false);
      }, 120);
    };

    if (cache[url]) { doIt(cache[url]); return; }
    fetch(url, { credentials: 'same-origin' })
      .then(function (res) {
        if (!res.ok) throw new Error(res.status);
        return res.text();
      })
      .then(function (html) {
        cache[url] = html;
        doIt(html);
      })
      .catch(function () {
        setLoading(false);
        location.href = url;   // 失败回退整页跳转
      });
  }

  // 拦截侧栏会话卡片点击
  document.addEventListener('click', function (e) {
    var a = e.target.closest && e.target.closest('.conv-list .conv');
    if (!a) return;
    var href = a.getAttribute('href');
    if (!href || href.charAt(0) !== '/') return;
    if (e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0) return;
    e.preventDefault();
    navigate(href);
  });

  // 暴露给导轨等其他入口复用
  window.__adminSpaNavigate = navigate;

  // 浏览器前进/后退
  window.addEventListener('popstate', function () {
    navigate(location.pathname + location.search, false);
  });

  // 加载条样式
  var st = document.createElement('style');
  st.textContent = [
    '#admin-spa-bar{position:fixed;top:0;left:0;right:0;height:2.5px;z-index:9999;',
    'background:linear-gradient(90deg,transparent,var(--primary,#07c160),transparent);',
    'transform:scaleX(0);transform-origin:left;opacity:0;transition:opacity .2s}',
    '#admin-spa-bar.on{opacity:1;animation:spaBar 1s ease-in-out infinite}',
    '@keyframes spaBar{0%{transform:scaleX(0)}50%{transform:scaleX(.7)}100%{transform:scaleX(1)}}'
  ].join('');
  document.head.appendChild(st);
})();
