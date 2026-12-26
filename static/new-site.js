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
    // 同步壁纸遮罩
    var ov = document.getElementById('wpOverlay');
    if (ov) {
      ov.style.background = dark ? 'rgba(13,18,28,.86)' : 'rgba(246,248,251,.88)';
    }
  }

  document.querySelectorAll('[data-ns-mode]').forEach(function (b) {
    b.addEventListener('click', function () {
      applyDark(b.getAttribute('data-ns-mode') === 'dark');
    });
  });
  applyDark(document.documentElement.classList.contains('dark'));

  /* ---- 壁纸背景：读取已有 localStorage wallpaper，支持切换预设或一键关闭 ---- */
  var wpStyleEl = document.getElementById('nsWpStyle');
  function applyWp(url) {
    if (!url) {
      document.body.classList.remove('has-wallpaper');
      document.body.style.backgroundImage = '';
      localStorage.removeItem('wallpaper');
      if (wpStyleEl) wpStyleEl.textContent = '';
      return;
    }
    document.body.classList.add('has-wallpaper');
    localStorage.setItem('wallpaper', url);
    if (!wpStyleEl) {
      wpStyleEl = document.createElement('style');
      wpStyleEl.id = 'nsWpStyle';
      document.head.appendChild(wpStyleEl);
    }
    wpStyleEl.textContent =
      'body.ns-site.has-wallpaper{background-image:url("' + url.replace(/"/g, '%22') + '") !important;background-size:cover !important;background-position:center !important;background-attachment:fixed !important}' +
      'body.ns-site.has-wallpaper::after{content:"";position:fixed;inset:0;z-index:-1;background:rgba(246,248,251,.88)}' +
      'html.dark body.ns-site.has-wallpaper::after{background:rgba(13,18,28,.86)}';
  }
  var savedWp = localStorage.getItem('wallpaper');
  if (savedWp) applyWp(savedWp);

  window.nsSetWallpaper = function (url) { applyWp(url); toast(url ? '壁纸已更新' : '已关闭壁纸背景'); closeAllPops(); };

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
      if (kind === 'wp') {
        var urls = [
          'https://uapis.cn/api/v1/random/image?category=acg&type=pc',
          '/uploads/cover/2026/01/example.jpg'
        ];
        openPop(pb,
          '<div class="ns-gh-label">壁纸背景设置</div>' +
          '<div class="ns-wp-grid">' +
          '<button class="ns-wp-item" style="background-image:url(\'https://uapis.cn/api/v1/random/image?category=acg&type=pc\')" onclick="nsSetWallpaper(\'https://uapis.cn/api/v1/random/image?category=acg&type=pc\')"></button>' +
          '<button class="ns-wp-item" style="background-image:url(\'/static/favicon.png\')" onclick="nsSetWallpaper(\'https://uapis.cn/api/v1/random/image?category=landscape&type=pc\')"></button>' +
          '</div>' +
          '<div style="display:flex;gap:5px;margin-bottom:6px"><input class="ns-inp" id="nsWpUrlIn" style="height:32px;font-size:12px" placeholder="粘贴图片 URL"><button class="ns-btn ns-btn-sm ns-btn-pri" onclick="nsSetWallpaper(document.getElementById(\'nsWpUrlIn\').value.trim())">应用</button></div>' +
          '<div style="display:flex;gap:6px"><button class="ns-btn ns-btn-sm" style="flex:1" onclick="nsSetWallpaper(\'https://uapis.cn/api/v1/random/image?category=acg&type=pc\')">换一张随机</button><button class="ns-btn ns-btn-sm" style="flex:1" onclick="nsSetWallpaper(\'\')">关闭壁纸</button></div>',
          260);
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
        var links = [['/_new', '首页'], ['/archive_new', '归档'], ['/album_new', '相册'], ['/tags_new', '标签'], ['/about_new', '关于'], ['/guestbook_new', '留言板'], ['/posts_new', '全部文章'], ['/ai_new', 'AI 专区'], ['/me_new', '个人中心']];
        openPop(pb, links.map(function (l) { return '<a class="ns-btn ns-btn-sm" style="width:100%;margin-bottom:5px;justify-content:flex-start" href="' + l[0] + '">' + l[1] + '</a>'; }).join(''), 200);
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
      fetch('/me/email/send-code', { method: 'POST' })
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
  var gbPosted = new URLSearchParams(window.location.search).get('posted');
  if (gbPosted === '1') toast('留言发表成功！');
  if (new URLSearchParams(window.location.search).get('error')) toast('留言发表失败，请检查内容是否违规或为空', 'err');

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
        colsHtml += '<div style="display:flex;flex-direction:column;gap:3px">';
        for (var d = 0; d < 7; d++) {
          var idx = w * 7 + d;
          if (idx >= totalDays) break;
          var dt = new Date(start.getTime() + idx * 86400000);
          var key = dt.toISOString().slice(0, 10);
          var n = counts[key] || 0;
          total += n;
          var alpha = n === 0 ? 'var(--ns-surface-2)' : (n <= 1 ? 'rgba(37,99,235,.3)' : (n <= 3 ? 'rgba(37,99,235,.62)' : '#2563eb'));
          colsHtml += '<span style="width:10px;height:10px;border-radius:2px;background:' + alpha + ';display:block" title="' + key + '：' + n + ' 次活跃"></span>';
        }
        colsHtml += '</div>';
      }
      box.innerHTML = '<div style="display:flex;gap:3px;overflow-x:auto;padding-bottom:6px">' + colsHtml + '</div>' +
        '<div style="display:flex;justify-content:space-between;font-size:11px;color:var(--ns-faint);margin-top:6px"><span>过去一年累计活跃 <b>' + total + '</b> 次</span><span>少 · 多</span></div>';
    }).catch(function () {});
  });
})();
