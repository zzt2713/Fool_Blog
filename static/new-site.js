/* =========================================================
 * Fool Blog — 02 现代蓝调 (_new) 前端交互脚本
 * 独立自包含，调用现有后端接口，不影响原页面
 * ========================================================= */
(function () {
  'use strict';

  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  function toast(msg, type) {
    var old = document.querySelectorAll('.ns-toast');
    old.forEach(function (el) { el.remove(); });
    var t = document.createElement('div');
    t.className = 'ns-toast';
    if (type === 'err') t.style.background = '#dc2626';
    t.textContent = msg;
    document.body.appendChild(t);
    setTimeout(function () { t.style.opacity = '0'; setTimeout(function () { t.remove(); }, 250); }, 2400);
  }

  window.nsToast = toast;

  function goUrl(url) { window.location.href = url; }

  /* ---- 明暗模式（与全站 darkMode localStorage 保持一致） ---- */
  function applyDark(dark) {
    document.documentElement.classList.toggle('dark', dark);
    localStorage.setItem('darkMode', dark ? 'true' : 'false');
    document.querySelectorAll('[data-ns-mode]').forEach(function (b) {
      b.classList.toggle('on', (b.getAttribute('data-ns-mode') === 'dark') === dark);
    });
    if (typeof applyPickerColors === 'function') applyPickerColors();
  }

  document.querySelectorAll('[data-ns-mode]').forEach(function (b) {
    b.addEventListener('click', function () {
      applyDark(b.getAttribute('data-ns-mode') === 'dark');
    });
  });
  applyDark(document.documentElement.classList.contains('dark'));

  /* ---- 壁纸背景：与经典版共用 wallpaper / wallpaperOff / wallpaperSource / wallpaperCategory ---- */
  var wpStyleEl = document.getElementById('nsWpStyle');
  var wpDevice = /Android|iPhone|iPad|iPod|Mobile/i.test(navigator.userAgent) ? 'mb' : 'pc';
  var wpSource = localStorage.getItem('wallpaperSource') || 'uapis';
  var wpCategory = localStorage.getItem('wallpaperCategory') || '';
  function wpEnabled() {
    var box = document.getElementById('nsWpCats');
    return !box || box.getAttribute('data-enabled') !== '0';
  }
  function wpURL() {
    var u = '/api/wallpaper?device=' + wpDevice + '&source=' + encodeURIComponent(wpSource);
    if (wpCategory) u += '&category=' + encodeURIComponent(wpCategory);
    return u;
  }
  function ensureWpLayer() {
    var img = document.getElementById('nsWpLayer');
    if (!img) {
      img = document.createElement('img');
      img.id = 'nsWpLayer';
      img.alt = '';
      img.setAttribute('aria-hidden', 'true');
      img.decoding = 'async';
      document.body.insertBefore(img, document.body.firstChild);
    }
    return img;
  }
  function applyWp(url) {
    if (!url) {
      document.body.classList.remove('has-wallpaper');
      document.body.style.backgroundImage = '';
      if (wpStyleEl) wpStyleEl.textContent = '';
      var gone = document.getElementById('nsWpLayer');
      if (gone) gone.remove();
      return;
    }
    document.body.classList.add('has-wallpaper');
    document.documentElement.style.setProperty('--ns-wp-image', 'url("' + String(url).replace(/"/g, '%22') + '")');
    document.documentElement.classList.add('ns-wp-ready');
    var layer = ensureWpLayer();
    if (layer.getAttribute('src') !== url) layer.src = url;
    if (!wpStyleEl) {
      wpStyleEl = document.createElement('style');
      wpStyleEl.id = 'nsWpStyle';
      document.head.appendChild(wpStyleEl);
    }
    var dark = document.documentElement.classList.contains('dark');
    var bg = dark ? (localStorage.getItem('darkBgColor') || '#0d121c') : (localStorage.getItem('lightBgColor') || '#f6f8fb');
    var overlay = dark
      ? 'linear-gradient(180deg,' + bg + 'b8,' + bg + 'cc)'
      : 'linear-gradient(180deg,' + bg + 'b3,' + bg + 'c7)';
    document.body.style.backgroundImage = '';
    wpStyleEl.textContent = '';
  }
  function saveAndApplyWp(url) {
    if (!url) return;
    localStorage.setItem('wallpaper', url);
    localStorage.removeItem('wallpaperOff');
    applyWp(url);
  }
  function refreshWallpaper() {
    return fetch(wpURL()).then(function (r) {
      if (!r.ok) throw new Error('HTTP ' + r.status);
      return r.json();
    }).then(function (d) {
      var u = d && d.data && d.data.url;
      if (!u) throw new Error('wallpaper api no url');
      saveAndApplyWp(u);
      return u;
    });
  }
  var savedWp = localStorage.getItem('wallpaper');
  if (savedWp && savedWp.indexOf('/api/wallpaper') !== 0) {
    applyWp(savedWp);
  } else if (wpEnabled() && (!savedWp || savedWp.indexOf('/api/wallpaper') === 0) && !localStorage.getItem('wallpaperOff')) {
    refreshWallpaper().catch(function () {});
  }

  window.nsSetWallpaper = function (url) {
    if (!url) {
      localStorage.removeItem('wallpaper');
      localStorage.setItem('wallpaperOff', '1');
      applyWp('');
      toast('已关闭壁纸背景');
    } else {
      saveAndApplyWp(url);
      toast('壁纸已更新');
    }
    closeAllPops();
  };
  window.nsRefreshWallpaper = function () {
    refreshWallpaper().then(function () { toast('壁纸已更新'); }).catch(function () { toast('壁纸获取失败', 'err'); });
  };
  window.nsPickWpSource = function (src) {
    wpSource = src;
    localStorage.setItem('wallpaperSource', wpSource);
    refreshWallpaper().then(function () { toast('壁纸已更新'); closeAllPops(); }).catch(function () { toast('壁纸获取失败', 'err'); });
  };
  window.nsPickWpCategory = function (cat) {
    wpSource = 'uapis';
    wpCategory = cat;
    localStorage.setItem('wallpaperSource', wpSource);
    localStorage.setItem('wallpaperCategory', wpCategory);
    refreshWallpaper().then(function () { toast('壁纸已更新'); closeAllPops(); }).catch(function () { toast('壁纸获取失败', 'err'); });
  };

  /* ---- 弹出浮层（通知预览、壁纸、语言、移动端菜单） ---- */
  function closeAllPops() {
    document.querySelectorAll('.ns-pop').forEach(function (p) { p.remove(); });
  }
  function openPop(anchor, innerHtml, width) {
    closeAllPops();
    var r = anchor.getBoundingClientRect();
    var d = document.createElement('div');
    d.className = 'ns-pop';
    d.style.width = (width || 250) + 'px';
    d.innerHTML = innerHtml;
    document.body.appendChild(d);
    var w = d.offsetWidth;
    var left = Math.max(10, Math.min(window.innerWidth - w - 10, r.right - w));
    var top = r.bottom + 8;
    if (top + d.offsetHeight > window.innerHeight - 10) top = Math.max(10, r.top - d.offsetHeight - 8);
    d.style.left = left + 'px';
    d.style.top = top + 'px';
    d.addEventListener('click', function (e) { e.stopPropagation(); });
  }

  document.addEventListener('click', function (e) {
    var t = e.target;
    if (!e.target.closest('.ns-pop')) closeAllPops();

    // 搜索滑出
    var sb = t.closest('[data-ns-search-btn]');
    if (sb) {
      var box = sb.closest('.ns-search-box');
      var inp = box && box.querySelector('input');
      if (box && inp) {
        if (box.classList.toggle('open')) { inp.style.width = '170px'; inp.style.opacity = '1'; inp.style.padding = '0 10px'; inp.focus(); }
        else { inp.style.width = '0'; inp.style.opacity = '0'; inp.style.padding = '0'; if (inp.value.trim()) window.location.href = (box.dataset.searchUrl || '/search_new') + '?q=' + encodeURIComponent(inp.value.trim()); }
      }
      return;
    }

    // 弹出层按钮
    var pb = t.closest('[data-ns-pop]');
    if (pb) {
      e.preventDefault();
      var kind = pb.dataset.nsPop;
      var suffix = document.body.dataset.uiSuffix || '_new';
      if (kind === 'color') {
        openColorPicker(pb);
        return;
      }
      if (kind === 'wp') {
        openPop(pb, wallpaperPanelHtml(), 280);
      } else if (kind === 'lang') {

        var path = window.location.pathname;
        openPop(pb,
          '<div class="ns-gh-label" style="margin-bottom:6px">语言 Language</div>' +
          '<a class="ns-btn ns-btn-sm" style="width:100%;margin-bottom:5px;justify-content:flex-start" href="/api/language?lang=zh-CN&next=' + encodeURIComponent(path) + '">简体中文</a>' +
          '<a class="ns-btn ns-btn-sm" style="width:100%;margin-bottom:5px;justify-content:flex-start" href="/api/language?lang=zh-TW&next=' + encodeURIComponent(path) + '">繁體中文</a>' +
          '<a class="ns-btn ns-btn-sm" style="width:100%;justify-content:flex-start" href="/api/language?lang=en&next=' + encodeURIComponent(path) + '">English</a>',
          190);
      } else if (kind === 'bell') {
        openPop(pb, '<div class="ns-gh-label">站内通知</div><p style="font-size:12.5px;color:var(--ns-muted);margin:8px 0 10px">进入通知中心查看回复、点赞与系统成就消息</p><a class="ns-btn ns-btn-sm ns-btn-pri" style="width:100%" href="/me_new/notifications">进入通知中心</a>', 240);
      } else if (kind === 'menu') {
        var links = [['/_new', '首页'], ['/archive_new', '归档'], ['/album_new', '相册'], ['/tags_new', '标签'], ['/about_new', '关于'], ['/guestbook_new', '留言板'], ['/posts_new', '全部文章'], ['/ai_new', 'AI 专区'], ['/search_new', '搜索']];
        if (document.querySelector('.ns-user-menu')) links.push(['/me_new', '个人中心']);
        var html = '';
        if (document.querySelector('a[href="/register_new"]')) {
          html += '<div class="ns-menu-auth"><a class="ns-btn ns-btn-sm" href="/login_new?next=' + encodeURIComponent(location.pathname + location.search) + '">登录</a><a class="ns-btn ns-btn-sm ns-btn-pri" href="/register_new">注册</a></div>';
        }
        html += links.map(function (l) { return '<a class="ns-btn ns-btn-sm" style="width:100%;margin-bottom:5px;justify-content:flex-start" href="' + l[0] + '">' + l[1] + '</a>'; }).join('');
        html += '<div class="ns-menu-tools">' +
          '<button type="button" data-ns-menu-tool="color">背景颜色</button>' +
          '<button type="button" data-ns-menu-tool="wp">壁纸</button>' +
          '<button type="button" data-ns-menu-tool="lang">语言</button>' +
          '<button type="button" data-ns-menu-tool="mode">明暗切换</button>' +
          '</div>';
        openPop(pb, html, 230);
      }
      return;
    }

    /* ---- 点赞文章 ---- */
    var likeBtn = t.closest('[data-ns-like]');
    if (likeBtn) {
      var aid = likeBtn.dataset.nsLike;
      fetch('/article/' + aid + '/like', { method: 'POST' })
        .then(function (r) { return r.json(); })
        .then(function (d) {
          if (d.code === 401) { toast('请先登录后再点赞', 'err'); return; }
          if (d.code === 0) {
            likeBtn.classList.add('ns-btn-pri');
            var cnt = (d.data && (d.data.like_count || d.data.count)) || (likeBtn.dataset.cnt ? +likeBtn.dataset.cnt + 1 : '');
            likeBtn.querySelector('.like-cnt').textContent = cnt;
            toast('点赞成功！');
          } else {
            toast(d.msg || '你已经点过赞了');
            if (d.data && d.data.liked) likeBtn.classList.add('ns-btn-pri');
          }
        })
        .catch(function () { toast('网络错误，请稍后重试', 'err'); });
      return;
    }

    /* ---- 收藏文章 ---- */
    var favBtn = t.closest('[data-ns-fav]');
    if (favBtn) {
      var fid = favBtn.dataset.nsFav;
      fetch('/article/' + fid + '/favorite', { method: 'POST' })
        .then(function (r) { return r.json(); })
        .then(function (d) {
          if (d.code === 401) { toast('请先登录后再收藏', 'err'); return; }
          if (d.code === 0 && d.data) {
            var on = d.data.favorited;
            favBtn.classList.toggle('ns-btn-pri', on);
            favBtn.querySelector('.fav-txt').textContent = on ? '已收藏' : '收藏';
            toast(on ? '已加入收藏' : '已取消收藏');
          } else toast(d.msg || '操作失败', 'err');
        })
        .catch(function () { toast('网络错误', 'err'); });
      return;
    }

    /* ---- 评论点赞 ---- */
    var cl = t.closest('[data-ns-like-cm]');
    if (cl) {
      fetch('/comment/' + cl.dataset.nsLikeCm + '/like', { method: 'POST' })
        .then(function (r) { return r.json(); })
        .then(function (d) {
          if (d.code === 401) { toast('请先登录', 'err'); return; }
          if (d.code === 0 || d.ok) {
            cl.classList.add('ns-btn-pri');
            if (d.data && d.data.like_count != null) cl.querySelector('.cm-like-n').textContent = d.data.like_count;
          } else toast(d.msg || '已点过赞');
        });
      return;
    }

    /* ---- 评论回复框展开 ---- */
    var rp = t.closest('[data-ns-reply]');
    if (rp) {
      var cid = rp.dataset.nsReply;
      var box = document.getElementById('reply-box-' + cid);
      if (box) {
        box.hidden = !box.hidden;
        var ta = box.querySelector('textarea');
        if (ta && !box.hidden) ta.focus();
      }
      return;
    }
    var replySend = t.closest('[data-ns-send-reply]');
    if (replySend) {
      var cid2 = replySend.dataset.nsSendReply;
      var rbox = document.getElementById('reply-box-' + cid2);
      var rta = rbox && rbox.querySelector('textarea');
      if (rta && rta.value.trim()) submitComment(rbox.dataset.articleId, cid2, rta.value.trim());
      else toast('请输入回复内容', 'err');
      return;
    }
    var mainCm = t.closest('[data-ns-post-comment]');
    if (mainCm) {
      var aid2 = mainCm.dataset.nsPostComment;
      var ta2 = document.getElementById('nsCommentInput');
      if (!ta2 || !ta2.value.trim()) { toast('请输入评论内容', 'err'); return; }
      submitComment(aid2, 0, ta2.value.trim());
      return;
    }

    /* ---- 个人中心签到 ---- */
    var ck = t.closest('[data-ns-checkin]');
    if (ck && !ck.disabled) {
      fetch('/me/checkin', { method: 'POST' })
        .then(function (r) { return r.json(); })
        .then(function (d) {
          if (d.code === 0) {
            ck.textContent = '今日已签到';
            ck.classList.remove('ns-btn-pri');
            ck.disabled = true;
            toast('签到成功！');
            setTimeout(function () { window.location.reload(); }, 900);
          } else {
            toast(d.msg || '今天已签到');
            ck.textContent = '今日已签到';
            ck.disabled = true;
          }
        });
      return;
    }

    /* ---- 随机头像 ---- */
    var ra = t.closest('[data-ns-random-ava]');
    if (ra) {
      ra.disabled = true;
      fetch('/me/avatar/random', { method: 'POST' })
        .then(function (r) { return r.json(); })
        .then(function (d) {
          ra.disabled = false;
          if (d.code === 0) { toast('头像已更新'); setTimeout(function () { window.location.reload(); }, 600); }
          else toast(d.msg || '获取失败，请重试', 'err');
        });
      return;
    }

    /* ---- 选择头像框 ---- */
    var fr = t.closest('[data-ns-frame]');
    if (fr) {
      var fd = new FormData();
      fd.append('frame', fr.dataset.nsFrame);
      fetch('/me/avatar/frame', { method: 'POST', body: fd })
        .then(function (r) { return r.json(); })
        .then(function (d) {
          if (d.code === 0) { toast('头像框已更换'); setTimeout(function () { window.location.reload(); }, 600); }
          else toast(d.msg || '保存失败', 'err');
        });
      return;
    }

    /* ---- 发资料验证码 ---- */
    var ec = t.closest('[data-ns-email-code]');
    if (ec) {
      var emailInput = document.getElementById('nsEmailInput');
      var emailVal = emailInput ? emailInput.value.trim() : '';
      if (!emailVal) { toast('请先填写新邮箱', 'err'); return; }
      fetch('/me/email/send-code', { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: 'email=' + encodeURIComponent(emailVal) })
        .then(function (r) { return r.json(); })
        .then(function (d) {
          if (d.error) { toast(d.error, 'err'); return; }
          toast('验证码已发送，请查收邮箱');
          ec.disabled = true;
          var s = 60; ec.textContent = s + 's';
          var timer = setInterval(function () {
            s--;
            if (s <= 0) { clearInterval(timer); ec.disabled = false; ec.textContent = '发送验证码'; }
            else ec.textContent = s + 's';
          }, 1000);
        }).catch(function () { toast('发送失败', 'err'); });
      return;
    }

    /* ---- 通知一键全部已读 ---- */
    var mr = t.closest('[data-ns-mark-read]');
    if (mr) {
      fetch('/api/notifications/read', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' })
        .then(function () { window.location.reload(); })
        .catch(function () { window.location.reload(); });
      return;
    }

    /* ---- 订阅 ---- */
    var sub = t.closest('[data-ns-subscribe]');
    if (sub) {
      fetch('/subscribe', { method: 'POST' }).then(function (r) { return r.json(); }).then(function (d) {
        toast(d.msg || '已提交订阅请求');
      }).catch(function () { toast('请先登录后再订阅', 'err'); });
      return;
    }

    // 平滑跳转（文章卡片点空白处进文章）
    var go = t.closest('[data-ns-href]');
    if (go && !t.closest('a') && !t.closest('button') && !t.closest('input')) {
      window.location.href = go.dataset.nsHref;
    }
  });

  /* 发表评论（AJAX 提交到原接口，成功后刷新到当前 _new 地址） */
  function submitComment(articleId, parentId, content) {
    var fd = new FormData();
    fd.append('content', content);
    if (parentId) fd.append('parent_id', parentId);
    fetch('/article/' + articleId + '/comment', {
      method: 'POST',
      headers: { 'X-Requested-With': 'XMLHttpRequest', 'Accept': 'application/json' },
      body: fd
    }).then(function (r) { return r.json().then(function (d) { return { ok: r.ok, d: d }; }); })
      .then(function (res) {
        if (res.d.code === 401 || res.ok === false) { toast(res.d.error || '评论失败', 'err'); return; }
        if (res.d.ok || res.d.id) {
          toast('评论发表成功！');
          var u = new URL(window.location.href);
          u.hash = 'comments';
          window.location.href = u.toString();
          window.location.reload();
        } else {
          toast(res.d.error || '评论发表失败', 'err');
        }
      }).catch(function () { toast('网络错误，请重试', 'err'); });
  }

  /* 评论表单非 JS 降级提交 */
  document.querySelectorAll('form[data-ns-ajax-comment]').forEach(function (f) {
    f.addEventListener('submit', function (e) {
      e.preventDefault();
      var aid = f.dataset.nsAjaxComment;
      var ta = f.querySelector('textarea[name="content"]');
      if (ta && ta.value.trim()) submitComment(aid, 0, ta.value.trim());
    });
  });

  /* 头像上传 */
  var avaFile = document.getElementById('nsAvatarFile');
  if (avaFile) {
    avaFile.addEventListener('change', function () {
      var f = avaFile.files[0];
      if (!f) return;
      var fd = new FormData();
      fd.append('file', f);
      toast('正在上传头像…');
      fetch('/me/avatar', { method: 'POST', body: fd })
        .then(function (r) { return r.json(); })
        .then(function (d) {
          if (d.code === 0) { toast('头像已更新'); setTimeout(function () { window.location.reload(); }, 600); }
          else toast(d.msg || '上传失败', 'err');
        });
    });
  }

  /* 个人中心表单 AJAX 提交（完成后留在 _new 页，后端原 /me POST 会原路返回 HTML） */
  var meForm = document.getElementById('nsProfileForm');
  if (meForm) {
    meForm.addEventListener('submit', function (e) {
      e.preventDefault();
      var fd = new FormData(meForm);
      fetch('/me_new', { method: 'POST', body: fd, redirect: 'follow' })
        .then(function (r) { return r.text(); })
        .then(function (html) {
          var doc = new DOMParser().parseFromString(html, 'text/html');
          var err = doc.querySelector('.ns-alert-err');
          var ok = doc.querySelector('.ns-alert-ok');
          if (err) toast(err.textContent.trim(), 'err');
          else if (ok) { toast(ok.textContent.trim()); setTimeout(function () { window.location.reload(); }, 800); }
          else window.location.reload();
        });
    });
  }

  /* 留言板非 JS 原生提交（POST 到 /guestbook_new 会自动跳回 /guestbook_new?posted=1） */
  var gbParams = new URLSearchParams(window.location.search);
  if (gbParams.get('posted') === '1') toast('留言发表成功！');
  if (gbParams.get('error') === 'rate') toast('留言过于频繁，请稍后再试', 'err');
  else if (gbParams.get('error')) toast('留言发表失败，请检查内容是否违规或为空', 'err');

  /* 文章目录高亮 */
  var tocLinks = Array.prototype.slice.call(document.querySelectorAll('.ns-toc a'));
  if (tocLinks.length) {
    window.addEventListener('scroll', function () {
      var cur = '';
      document.querySelectorAll('.ns-prose h2[id], .ns-prose h3[id]').forEach(function (h) {
        if (h.getBoundingClientRect().top < 120) cur = h.id;
      });
      tocLinks.forEach(function (a) { a.classList.toggle('active', a.getAttribute('href') === '#' + cur); });
    }, { passive: true });
  }

  /* 贡献热力图（拉取真实 /me/contributions 或 /user/:id/contributions） */
  document.querySelectorAll('[data-ns-heatmap]').forEach(function (box) {
    var url = box.dataset.nsHeatmap || '/me/contributions';
    fetch(url).then(function (r) { return r.json(); }).then(function (res) {
      if (!res || res.code !== 0 || !res.data) return;
      var counts = res.data.counts || {};
      var totalDays = res.data.days || 365;
      var start = new Date(res.data.start + 'T00:00:00');
      var colsHtml = '';
      var total = 0;
      for (var w = 0; w < Math.ceil(totalDays / 7); w++) {
        colsHtml += '<div class="ns-heat-col">';
        for (var d = 0; d < 7; d++) {
          var idx = w * 7 + d;
          if (idx >= totalDays) break;
          var dt = new Date(start.getTime() + idx * 86400000);
          var key = dt.toISOString().slice(0, 10);
          var n = counts[key] || 0;
          total += n;
          var alpha = n === 0 ? 'var(--ns-surface-2)' : (n <= 1 ? 'rgba(37,99,235,.3)' : (n <= 3 ? 'rgba(37,99,235,.62)' : '#2563eb'));
          colsHtml += '<span class="ns-heat-cell" style="background:' + alpha + '" title="' + key + '：' + n + ' 次活跃"></span>';
        }
        colsHtml += '</div>';
      }
      box.innerHTML = '<div class="ns-heat-grid">' + colsHtml + '</div>' +
        '<div style="display:flex;justify-content:space-between;font-size:11px;color:var(--ns-faint);margin-top:6px"><span>过去一年累计活跃 <b>' + total + '</b> 次</span><span>少 · 多</span></div>';
    }).catch(function () {});
  });

  /* 相册页内查看 */
  var albumLinks = Array.prototype.slice.call(document.querySelectorAll('a[data-ns-album]'));
  if (albumLinks.length) {
    var lbIndex = 0;
    var lb = null;
    function lbItems() {
      return albumLinks.map(function (a) {
        return { src: a.getAttribute('data-ns-album') || a.getAttribute('href'), title: a.getAttribute('title') || '' };
      });
    }
    function closeLb() {
      if (lb) { lb.remove(); lb = null; }
      document.removeEventListener('keydown', onLbKey);
    }
    function onLbKey(e) {
      if (!lb) return;
      if (e.key === 'Escape') closeLb();
      if (e.key === 'ArrowLeft') showLb(lbIndex - 1);
      if (e.key === 'ArrowRight') showLb(lbIndex + 1);
    }
    function showLb(i) {
      var items = lbItems();
      if (!items.length) return;
      lbIndex = (i + items.length) % items.length;
      if (!lb) {
        lb = document.createElement('div');
        lb.className = 'ns-lightbox';
        lb.setAttribute('role', 'dialog');
        lb.innerHTML = '<button type="button" class="ns-lb-x" aria-label="关闭">×</button>' +
          '<button type="button" class="ns-lb-prev" aria-label="上一张">‹</button>' +
          '<img alt="">' +
          '<button type="button" class="ns-lb-next" aria-label="下一张">›</button>' +
          '<div class="ns-lb-cap"></div>';
        document.body.appendChild(lb);
        lb.addEventListener('click', function (e) {
          if (e.target === lb || e.target.closest('.ns-lb-x')) closeLb();
          else if (e.target.closest('.ns-lb-prev')) showLb(lbIndex - 1);
          else if (e.target.closest('.ns-lb-next')) showLb(lbIndex + 1);
        });
        document.addEventListener('keydown', onLbKey);
      }
      var item = items[lbIndex];
      var img = lb.querySelector('img');
      img.src = item.src;
      img.alt = item.title;
      lb.querySelector('.ns-lb-cap').textContent = (lbIndex + 1) + ' / ' + items.length + (item.title ? ' · ' + item.title : '');
    }
    albumLinks.forEach(function (a, i) {
      a.addEventListener('click', function (e) {
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
        e.preventDefault();
        showLb(i);
      });
    });
  }


  function hexToRgb(hex) {
    var m = /^#?([a-f\d]{2})([a-f\d]{2})([a-f\d]{2})$/i.exec(hex || '');
    return m ? [parseInt(m[1], 16), parseInt(m[2], 16), parseInt(m[3], 16)] : null;
  }
  function rgbToHsl(r, g, b) {
    r /= 255; g /= 255; b /= 255;
    var max = Math.max(r, g, b), min = Math.min(r, g, b), h, s, l = (max + min) / 2;
    if (max === min) { h = s = 0; }
    else {
      var d = max - min;
      s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
      if (max === r) h = ((g - b) / d + (g < b ? 6 : 0)) / 6;
      else if (max === g) h = ((b - r) / d + 2) / 6;
      else h = ((r - g) / d + 4) / 6;
    }
    return [h * 360, s, l];
  }
  function hslToRgb(h, s, l) {
    h /= 360;
    function hue2rgb(p, q, t) { if (t < 0) t += 1; if (t > 1) t -= 1; if (t < 1 / 6) return p + (q - p) * 6 * t; if (t < 1 / 2) return q; if (t < 2 / 3) return p + (q - p) * (2 / 3 - t) * 6; return p; }
    var r, g, b;
    if (s === 0) { r = g = b = l; }
    else {
      var q = l < 0.5 ? l * (1 + s) : l + s - l * s, p = 2 * l - q;
      r = hue2rgb(p, q, h + 1 / 3); g = hue2rgb(p, q, h); b = hue2rgb(p, q, h - 1 / 3);
    }
    return [Math.round(r * 255), Math.round(g * 255), Math.round(b * 255)];
  }
  function rgbToHex(r, g, b) { return '#' + [r, g, b].map(function (v) { return v.toString(16).padStart(2, '0'); }).join(''); }
  function relLum(rgb) {
    var a = rgb.map(function (v) { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); });
    return 0.2126 * a[0] + 0.7152 * a[1] + 0.0722 * a[2];
  }
  function contrastInk(hex) {
    var rgb = hexToRgb(hex) || [37, 99, 235];
    var L = relLum(rgb);
    var white = (1.05) / (L + 0.05);
    var black = (L + 0.05) / 0.05;
    return white >= black ? '#ffffff' : '#0f172a';
  }
  function shade(hex, amt) {
    var rgb = hexToRgb(hex) || [37, 99, 235];
    return rgbToHex(
      Math.max(0, Math.min(255, Math.round(rgb[0] + amt))),
      Math.max(0, Math.min(255, Math.round(rgb[1] + amt))),
      Math.max(0, Math.min(255, Math.round(rgb[2] + amt)))
    );
  }
  function accentFromBg(bgHex, dark) {
    var rgb = hexToRgb(bgHex);
    if (!rgb) return dark ? '#60a5fa' : '#2563eb';
    var hsl = rgbToHsl(rgb[0], rgb[1], rgb[2]);
    if (hsl[1] < 0.22) return dark ? '#60a5fa' : '#2563eb';
    var sat = Math.min(0.86, Math.max(0.55, hsl[1]));
    var lig = dark ? 0.64 : 0.46;
    var pr = hslToRgb(hsl[0], sat, lig);
    return rgbToHex(pr[0], pr[1], pr[2]);
  }
  function applyPickerColors() {
    var dark = document.documentElement.classList.contains('dark');
    var lightBg = localStorage.getItem('lightBgColor');
    var darkBg = localStorage.getItem('darkBgColor');
    var bg = dark ? (darkBg || '') : (lightBg || '');
    if (bg && hexToRgb(bg)) {
      document.body.style.backgroundColor = bg;
      document.documentElement.style.setProperty('--ns-bg', bg);
    } else {
      document.body.style.backgroundColor = '';
      document.documentElement.style.removeProperty('--ns-bg');
    }
    var accent = accentFromBg(bg || (dark ? '#111827' : '#f0f2f5'), dark);
    var root = document.documentElement;
    root.style.setProperty('--ns-accent', accent);
    root.style.setProperty('--ns-accent-hover', shade(accent, dark ? 18 : -22));
    root.style.setProperty('--ns-accent-ink', contrastInk(accent));
    var rgb = hexToRgb(accent) || [37, 99, 235];
    root.style.setProperty('--ns-accent-soft', 'rgba(' + rgb[0] + ',' + rgb[1] + ',' + rgb[2] + ',.14)');
    root.style.setProperty('--ns-accent-border', 'rgba(' + rgb[0] + ',' + rgb[1] + ',' + rgb[2] + ',.38)');
    var wp = localStorage.getItem('wallpaper');
    if (wp && wp.indexOf('/api/wallpaper') !== 0 && document.body.classList.contains('has-wallpaper')) applyWp(wp);
  }
  applyPickerColors();

  var cpMode = document.documentElement.classList.contains('dark') ? 'dark' : 'light';
  function colorPickerHtml() {
    var light = [
      ['#f0f2f5', '浅灰'], ['#ffffff', '纯白'], ['#fdf2f2', '暖白'], ['#f0fdf4', '青白'],
      ['#f5f3ff', '淡紫'], ['#fff7ed', '奶油'], ['#ecfdf5', '淡绿'], ['#fef2f2', '淡粉']
    ];
    var darks = [
      ['#111827', '深蓝'], ['#0a0a0a', '纯黑'], ['#1a1018', '暗红'], ['#0f1a1a', '墨绿'],
      ['#1c1a2e', '深紫'], ['#2d2520', '咖啡'], ['#1e293b', '石板色'], ['#282828', '暗灰']
    ];
    var list = cpMode === 'dark' ? darks : light;
    var saved = localStorage.getItem(cpMode + 'BgColor') || (cpMode === 'dark' ? '#111827' : '#f0f2f5');
    var presets = list.map(function (it) {
      return '<button type="button" data-ns-cp-color="' + it[0] + '" title="' + it[1] + '" style="background:' + it[0] + '" class="' + (it[0] === saved ? 'on' : '') + '"></button>';
    }).join('');
    return '<div class="ns-cp-tabs">' +
      '<button type="button" data-ns-cp-mode="light" class="' + (cpMode === 'light' ? 'on' : '') + '">明亮</button>' +
      '<button type="button" data-ns-cp-mode="dark" class="' + (cpMode === 'dark' ? 'on' : '') + '">暗黑</button>' +
      '</div>' +
      '<div class="ns-cp-presets">' + presets + '</div>' +
      '<div class="ns-cp-custom"><label>自定义颜色</label><div class="ns-cp-row">' +
      '<input type="color" id="nsCpColor" value="' + saved + '">' +
      '<input class="ns-inp" id="nsCpHex" value="' + saved + '" maxlength="7" style="height:32px;font-size:12px">' +
      '</div></div>' +
      '<div class="ns-cp-clear"><button type="button" data-ns-cp-clear>清除背景</button></div>';
  }
  function placePanel(anchor, el) {
    if (!anchor || anchor.getBoundingClientRect().width < 2) {
      anchor = document.querySelector('.ns-burger') || anchor;
    }
    var r = anchor.getBoundingClientRect();
    var w = el.offsetWidth;
    var left = Math.max(10, Math.min(window.innerWidth - w - 10, r.right - w));
    var top = r.bottom + 8;
    if (top + el.offsetHeight > window.innerHeight - 10) top = Math.max(10, r.top - el.offsetHeight - 8);
    el.style.left = left + 'px';
    el.style.top = top + 'px';
  }
  function openColorPicker(anchor) {
    closeAllPops();
    cpMode = document.documentElement.classList.contains('dark') ? 'dark' : 'light';
    var d = document.createElement('div');
    d.className = 'ns-cp ns-pop';
    d.id = 'nsColorPicker';
    d.innerHTML = colorPickerHtml();
    document.body.appendChild(d);
    placePanel(anchor, d);
    d.addEventListener('click', function (e) { e.stopPropagation(); });
  }
  function setPickerColor(mode, color) {
    if (!hexToRgb(color)) return;
    localStorage.setItem(mode + 'BgColor', color);
    applyPickerColors();
  }
  document.addEventListener('click', function (e) {
    var modeBtn = e.target.closest('[data-ns-cp-mode]');
    if (modeBtn) {
      cpMode = modeBtn.getAttribute('data-ns-cp-mode');
      var panel = document.getElementById('nsColorPicker');
      if (panel) panel.innerHTML = colorPickerHtml();
      return;
    }
    var preset = e.target.closest('[data-ns-cp-color]');
    if (preset) {
      setPickerColor(cpMode, preset.getAttribute('data-ns-cp-color'));
      var panel2 = document.getElementById('nsColorPicker');
      if (panel2) panel2.innerHTML = colorPickerHtml();
      return;
    }
    if (e.target.closest('[data-ns-cp-clear]')) {
      localStorage.removeItem('wallpaper');
      localStorage.setItem('wallpaperOff', '1');
      applyWp('');
      toast('已清除背景');
    }
  }, true);
  document.addEventListener('input', function (e) {
    if (e.target && e.target.id === 'nsCpColor') {
      setPickerColor(cpMode, e.target.value);
      var hex = document.getElementById('nsCpHex');
      if (hex) hex.value = e.target.value;
    }
  });
  document.addEventListener('change', function (e) {
    if (e.target && e.target.id === 'nsCpHex') {
      var val = e.target.value.trim();
      if (/^#[0-9a-fA-F]{6}$/.test(val)) setPickerColor(cpMode, val);
      else toast('颜色格式不正确', 'err');
    }
    if (e.target && e.target.id === 'nsWpUploadInput') {
      var file = e.target.files && e.target.files[0];
      e.target.value = '';
      if (!file) return;
      if (!/^image\//.test(file.type)) { toast('请选择图片', 'err'); return; }
      var reader = new FileReader();
      reader.onload = function () {
        try {
          localStorage.setItem('wallpaper', reader.result);
          localStorage.removeItem('wallpaperOff');
          applyWp(reader.result);
          toast('壁纸已更新');
        } catch (err) { toast('图片太大，存不下', 'err'); }
      };
      reader.readAsDataURL(file);
    }
  });

  function wallpaperPanelHtml() {
    var cats = document.querySelectorAll('#nsWpCats span');
    var catHtml = '';
    cats.forEach(function (c) {
      var dev = c.getAttribute('data-dev');
      if (dev && dev !== wpDevice) return;
      var key = c.getAttribute('data-cat');
      catHtml += '<button type="button" class="ns-wp-cat' + (wpSource === 'uapis' && wpCategory === key ? ' on' : '') + '" onclick="nsPickWpCategory(\'' + key + '\')">' + esc(c.textContent.trim()) + '</button>';
    });
    var srcs = [['uapis', 'uapis'], ['loliapi', 'LoliAPI'], ['alcy', 'Alcy']];
    var srcHtml = srcs.map(function (s) {
      return '<button type="button" class="ns-wp-src' + (wpSource === s[0] ? ' on' : '') + '" onclick="nsPickWpSource(\'' + s[0] + '\')"><span>' + s[1] + '</span>' + (s[0] === 'uapis' ? '<span class="ns-faint">默认</span>' : '') + '</button>';
    }).join('');
    return '<div class="ns-gh-label">壁纸背景设置</div>' +
      '<div class="ns-gh-label" style="margin-top:8px;font-weight:500;color:var(--ns-muted)">随机来源</div>' +
      '<div class="ns-wp-src-list">' + srcHtml + '</div>' +
      (wpSource === 'uapis' ? '<div class="ns-wp-cat-list">' + catHtml + '</div>' : '') +
      '<div style="display:flex;gap:5px;margin-bottom:6px"><input class="ns-inp" id="nsWpUrlIn" style="height:32px;font-size:12px" placeholder="粘贴图片 URL"><button type="button" class="ns-btn ns-btn-sm ns-btn-pri" onclick="nsSetWallpaper(document.getElementById(\'nsWpUrlIn\').value.trim())">应用</button></div>' +
      '<div class="ns-wp-actions"><button type="button" class="ns-btn ns-btn-sm" style="flex:1" onclick="nsRefreshWallpaper()">换一张</button><button type="button" class="ns-btn ns-btn-sm" style="flex:1" onclick="document.getElementById(\'nsWpUploadInput\').click()">上传本地</button></div>' +
      '<div class="ns-wp-actions"><button type="button" class="ns-btn ns-btn-sm" style="flex:1" onclick="nsSetWallpaper(\'\')">关闭壁纸</button></div>';
  }

  window.nsTogglePwd = function (btn) {
    var wrap = btn.parentElement;
    var inp = wrap && wrap.querySelector('input');
    if (!inp) return;
    inp.type = inp.type === 'password' ? 'text' : 'password';
  };




  document.addEventListener('click', function (e) {
    var tool = e.target.closest('[data-ns-menu-tool]');
    if (!tool) return;
    e.preventDefault();
    e.stopPropagation();
    var kind = tool.getAttribute('data-ns-menu-tool');
    if (kind === 'mode') {
      var dark = !document.documentElement.classList.contains('dark');
      localStorage.setItem('darkMode', dark ? 'true' : 'false');
      document.documentElement.classList.toggle('dark', dark);
      closeAllPops();
      return;
    }
    var anchor = document.querySelector('.ns-burger') || tool;
    if (kind === 'color') {
      var btn = document.getElementById('nsColorPickerToggle');
      openColorPicker(btn || anchor);
      return;
    }
    if (kind === 'wp') {
      openPop(anchor, wallpaperPanelHtml(), Math.min(280, window.innerWidth - 20));
      return;
    }
    if (kind === 'lang') {
      var path = window.location.pathname;
      openPop(anchor,
        '<div class="ns-gh-label" style="margin-bottom:6px">语言 Language</div>' +
        '<a class="ns-btn ns-btn-sm" style="width:100%;margin-bottom:5px;justify-content:flex-start" href="/api/language?lang=zh-CN&next=' + encodeURIComponent(path) + '">简体中文</a>' +
        '<a class="ns-btn ns-btn-sm" style="width:100%;margin-bottom:5px;justify-content:flex-start" href="/api/language?lang=zh-TW&next=' + encodeURIComponent(path) + '">繁體中文</a>' +
        '<a class="ns-btn ns-btn-sm" style="width:100%;justify-content:flex-start" href="/api/language?lang=en&next=' + encodeURIComponent(path) + '">English</a>',
        190);
    }
  }, true);

  function syncNav(){ document.body.classList.toggle('ns-scrolled', window.scrollY > 24); }
  window.addEventListener('scroll', syncNav, { passive: true });
  syncNav();

  /* scenic16：把经典页原有能力接到 _new */
  function nsUptimeText(sec) {
    sec = Math.max(0, parseInt(sec, 10) || 0);
    var days = Math.floor(sec / 86400);
    var hours = Math.floor((sec % 86400) / 3600);
    return days + ' 天 ' + hours + ' 小时';
  }
  document.querySelectorAll('#ns-uptime').forEach(function (el) {
    var start = parseInt(el.getAttribute('data-seconds'), 10) || 0;
    var born = Date.now();
    function tick() { el.textContent = nsUptimeText(start + Math.floor((Date.now() - born) / 1000)); }
    tick();
    setInterval(tick, 60000);
  });

  document.addEventListener('click', function (e) {
    var qrBtn = e.target.closest('[data-ns-qr]');
    if (qrBtn) {
      var url = location.href;
      var mask = document.createElement('div');
      mask.className = 'ns-qr-mask';
      mask.innerHTML = '<div class="ns-qr-box"><button type="button" class="ns-qr-x" aria-label="关闭">×</button><b>扫码分享</b><img alt="分享二维码" src="https://api.qrserver.com/v1/create-qr-code/?size=200x200&data=' + encodeURIComponent(url) + '"><p></p></div>';
      mask.querySelector('p').textContent = url;
      document.body.appendChild(mask);
      mask.addEventListener('click', function (ev) { if (ev.target === mask || ev.target.closest('.ns-qr-x')) mask.remove(); });
      fetch('/article/' + (document.querySelector('[data-ns-like]') || {dataset:{}}).dataset.nsLike + '/share', { method: 'POST' }).catch(function () {});
      return;
    }
    var emoT = e.target.closest('[data-ns-emoji-toggle]');
    if (emoT) {
      var picker = document.getElementById('ns-emoji-picker');
      if (picker) picker.hidden = !picker.hidden;
      return;
    }
    var emo = e.target.closest('[data-ns-emoji]');
    if (emo) {
      var ta = document.getElementById('ns-comment-input');
      if (ta) {
        var start = ta.selectionStart || ta.value.length;
        var end = ta.selectionEnd || ta.value.length;
        ta.value = ta.value.slice(0, start) + emo.textContent + ta.value.slice(end);
        ta.focus();
      }
      return;
    }
    var rep = e.target.closest('[data-ns-report]');
    if (rep) {
      var reason = window.prompt('请填写举报原因');
      if (!reason) return;
      var fd = new FormData();
      fd.append('reason', reason);
      fetch('/comment/' + rep.getAttribute('data-ns-report') + '/report', { method: 'POST', body: fd })
        .then(function (r) { return r.json(); })
        .then(function (d) { toast(d.msg || (d.code === 0 ? '已提交举报' : '举报失败'), d.code === 0 ? '' : 'err'); })
        .catch(function () { toast('举报失败', 'err'); });
      return;
    }
    var ai = e.target.closest('[data-ns-ai-review]');
    if (ai) {
      var box = document.getElementById('ns-ai-review');
      var body = document.getElementById('ns-ai-review-body');
      if (!box || !body) return;
      body.hidden = !body.hidden;
      var state = ai.querySelector('.ns-ai-state');
      if (state) state.textContent = body.hidden ? '展开' : '收起';
      if (!body.hidden && !body.dataset.loaded) {
        body.dataset.loaded = '1';
        if (box.getAttribute('data-has') !== '1') {
          body.textContent = '正在生成审阅…';
          fetch('/api/ai-review/' + box.getAttribute('data-article-id'))
            .then(function (r) { return r.json(); })
            .then(function (d) {
              if (d.code === 0 && d.data && d.data.rendered) body.innerHTML = d.data.rendered;
              else body.textContent = (d && d.msg) || '审阅暂时不可用';
            })
            .catch(function () { body.textContent = '审阅暂时不可用'; });
        }
      }
    }
  });

  (function () {
    var grid = document.getElementById('ns-cal-grid');
    if (!grid) return;
    var title = document.getElementById('ns-cal-title');
    var now = new Date();
    var y = now.getFullYear(), m = now.getMonth();
    function load() {
      var ym = y + '-' + (m + 1);
      if (title) title.textContent = y + ' 年 ' + (m + 1) + ' 月';
      fetch('/me/checkin/calendar?ym=' + encodeURIComponent(ym)).then(function (r) { return r.json(); }).then(function (data) {
        var dates = {};
        (data.dates || (data.data && data.data.dates) || []).forEach(function (d) { dates[d] = true; });
        var first = new Date(y, m, 1).getDay();
        var days = new Date(y, m + 1, 0).getDate();
        var html = '';
        for (var i = 0; i < first; i++) html += '<span></span>';
        for (var d = 1; d <= days; d++) {
          var key = y + '-' + String(m + 1).padStart(2, '0') + '-' + String(d).padStart(2, '0');
          html += '<span class="' + (dates[key] ? 'on' : '') + '">' + d + '</span>';
        }
        grid.innerHTML = html;
      }).catch(function () { grid.innerHTML = ''; });
    }
    document.querySelectorAll('[data-ns-cal]').forEach(function (b) {
      b.addEventListener('click', function () {
        if (b.getAttribute('data-ns-cal') === 'prev') { m--; if (m < 0) { m = 11; y--; } }
        else { m++; if (m > 11) { m = 0; y++; } }
        load();
      });
    });
    load();
  })();

  (function () {
    var input = document.getElementById('nsAvatarFile');
    var modal = document.getElementById('ns-crop');
    if (!input || !modal) return;
    var img = document.getElementById('ns-crop-img');
    var zoom = document.getElementById('ns-crop-zoom');
    var preview = document.getElementById('ns-crop-preview');
    var fileRef = null;
    input.addEventListener('change', function (e) {
      var f = input.files && input.files[0];
      if (!f) return;
      e.stopImmediatePropagation();
      fileRef = f;
      var url = URL.createObjectURL(f);
      img.onload = function () { draw(); };
      img.src = url;
      modal.hidden = false;
    }, true);
    function draw() {
      if (!img.naturalWidth) return;
      var z = parseFloat(zoom.value) || 1;
      var side = Math.min(img.naturalWidth, img.naturalHeight) / z;
      var sx = (img.naturalWidth - side) / 2;
      var sy = (img.naturalHeight - side) / 2;
      var ctx = preview.getContext('2d');
      ctx.clearRect(0, 0, 120, 120);
      ctx.drawImage(img, sx, sy, side, side, 0, 0, 120, 120);
      img.style.transform = 'scale(' + z + ')';
    }
    zoom.addEventListener('input', draw);
    document.getElementById('ns-crop-cancel').addEventListener('click', function () { modal.hidden = true; input.value = ''; });
    document.getElementById('ns-crop-ok').addEventListener('click', function () {
      preview.toBlob(function (blob) {
        if (!blob) return;
        var fd = new FormData();
        fd.append('file', blob, 'avatar.png');
        toast('正在上传头像…');
        fetch('/me/avatar', { method: 'POST', body: fd }).then(function (r) { return r.json(); }).then(function (d) {
          if (d.code === 0) { toast('头像已更新'); setTimeout(function () { location.reload(); }, 600); }
          else toast(d.msg || '上传失败', 'err');
        });
      }, 'image/png');
    });
  })();

  document.querySelectorAll('[data-ns-strength]').forEach(function (inp) {
    var out = document.getElementById(inp.getAttribute('data-ns-strength'));
    function upd() {
      var v = inp.value || '';
      if (!out) return;
      if (!v) { out.textContent = '密码强度'; return; }
      if (v.length < 6) out.textContent = '太短，至少 6 位';
      else if (v.length >= 12) out.textContent = '强度：强';
      else if (v.length >= 9 || /\d/.test(v)) out.textContent = '强度：中';
      else out.textContent = '强度：可用';
    }
    inp.addEventListener('input', upd);
  });
  document.querySelectorAll('[data-ns-confirm]').forEach(function (inp) {
    var other = document.getElementById(inp.getAttribute('data-ns-confirm'));
    var out = document.getElementById('ns-reset-match');
    function upd() {
      if (!out) return;
      if (!inp.value) { out.textContent = ''; return; }
      out.textContent = other && other.value === inp.value ? '两次密码一致' : '两次密码不一致';
    }
    inp.addEventListener('input', upd);
    if (other) other.addEventListener('input', upd);
  });

  (function () {
    var btn = document.getElementById('ns-arch-more');
    var extra = document.getElementById('ns-arch-extra');
    if (!btn || !extra) return;
    var page = 1;
    var tag = btn.getAttribute('data-tag') || '';
    function url(p) { return '/api/archive/articles?page=' + p + (tag ? '&tag=' + encodeURIComponent(tag) : ''); }
    fetch(url(1)).then(function (r) { return r.json(); }).then(function (d) {
      if (d && d.data && d.data.has_next) btn.hidden = false;
    }).catch(function () {});
    btn.addEventListener('click', function () {
      page += 1;
      fetch(url(page)).then(function (r) { return r.json(); }).then(function (d) {
        var items = (d.data && d.data.items) || [];
        items.forEach(function (it) {
          var href = '/article_new/' + (it.slug || it.id);
          if (document.querySelector('a[href="' + href + '"]')) return;
          var row = document.createElement('div');
          row.className = 'ns-arch-item';
          row.innerHTML = '<span class="ns-num ns-faint" style="font-size:12px;width:64px;flex-shrink:0"></span><a style="font-weight:500;font-size:14.5px;flex:1"></a>';
          row.querySelector('span').textContent = it.date || '';
          var a = row.querySelector('a');
          a.href = href;
          a.textContent = it.title || '';
          extra.appendChild(row);
        });
        if (!d.data || !d.data.has_next) btn.hidden = true;
      });
    });
  })();


})();
