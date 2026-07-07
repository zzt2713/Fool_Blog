// 分页跳转：读取输入页码，clamp 到 [1,last]，保留当前 URL 其它 query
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

function togglePwd(btn) {
  var wrap = btn.closest('.input-eye-wrap');
  var input = wrap.querySelector('input');
  var isPwd = input.type === 'password';
  input.type = isPwd ? 'text' : 'password';
  btn.innerHTML = isPwd
    ? '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19m-6.72-1.07a3 3 0 1 1-4.24-4.24"/><line x1="1" y1="1" x2="23" y2="23"/></svg>'
    : '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/></svg>';
}

function bindAuthTransition() {
  var form = document.querySelector('.auth-form');
  if (!form || form.dataset.bound === '1') return;
  form.dataset.bound = '1';
  form.addEventListener('submit', function(e) {
    if (form.dataset.submitting === '1') return;
    e.preventDefault();
    var fields = form.querySelectorAll('[required]');
    for (var i = 0; i < fields.length; i++) {
      var f = fields[i];
      if (!f.value.trim()) {
        var label = f.closest('label');
        var name = (label ? label.textContent.trim().split(/\s+/)[0] : '') || f.name;
        showToast('请填写' + name, 'warning');
        f.focus();
        return;
      }
      if (f.type === 'email' && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(f.value)) {
        showToast('邮箱格式不正确', 'warning');
        f.focus();
        return;
      }
      if (f.pattern && !new RegExp(f.pattern).test(f.value)) {
        showToast(f.title || '格式不正确', 'warning');
        f.focus();
        return;
      }
    }
    form.dataset.submitting = '1';

    var card = form.closest('.auth-card');
    var btn = form.querySelector('.auth-submit');

    var overlay = document.createElement('div');
    overlay.className = 'auth-overlay';
    overlay.innerHTML = '<div class="auth-overlay-spinner"></div><div class="auth-overlay-text">' + (form.dataset.loadingText || '处理中…') + '</div>';
    document.body.appendChild(overlay);

    if (card) card.classList.add('is-submitting');
    if (btn) {
      btn.classList.add('is-loading');
      btn.disabled = true;
    }

    var fd = new FormData(form);
    var params = [];
    fd.forEach(function(v, k) { params.push(encodeURIComponent(k) + '=' + encodeURIComponent(v)); });
    fetch(form.action, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: params.join('&'),
      redirect: 'follow'
    }).then(function(r) { return r.text().then(function(html) { return { url: r.url, html: html }; }); })
    .then(function(res) {
      var cur = location.pathname;
      if (res.url.indexOf(cur) !== -1 || res.url.indexOf('/login') !== -1 || res.url.indexOf('/register') !== -1) {
        var doc = new DOMParser().parseFromString(res.html, 'text/html');
        var errEl = doc.querySelector('.alert');
        var errMsg = errEl ? errEl.textContent.trim() : '操作失败，请重试';
        showToast(errMsg, 'error');
        form.dataset.submitting = '';
        if (card) card.classList.remove('is-submitting');
        if (btn) { btn.classList.remove('is-loading'); btn.disabled = false; }
        var overlay = document.querySelector('.auth-overlay');
        if (overlay) overlay.remove();
        return;
      }
      window.location.href = res.url;
    }).catch(function() {
      form.submit();
    });
  });
}

document.addEventListener('DOMContentLoaded', function() {
  bindAuthTransition();

    // 暗黑模式切换
  var darkToggle = document.getElementById('darkToggle');
  if (darkToggle) {
    updateDarkIcon();
    darkToggle.addEventListener('click', function(e) {
      e.stopPropagation();
      var isDark = document.documentElement.classList.toggle('dark');
      localStorage.setItem('darkMode', isDark);
      updateDarkIcon();
      var wp = localStorage.getItem('wallpaper');
      if (wp) applyWallpaper(wp);
    });
  }
  function updateDarkIcon() {
    var icon = darkToggle ? darkToggle.querySelector('i') : null;
    if (!icon) return;
    icon.className = document.documentElement.classList.contains('dark') ? 'fa fa-sun-o' : 'fa fa-moon-o';
  }

  // 独立背景颜色选择器
  var cpToggle = document.getElementById('colorPickerToggle');
  var cp = document.getElementById('color-picker');
  if (cpToggle && cp) {
    // 初始化：恢复保存的颜色
    applyBgColor('light', localStorage.getItem('lightBgColor') || '#f0f2f5');
    applyBgColor('dark', localStorage.getItem('darkBgColor') || '#111827');
    // 根据当前模式高亮
    syncCPActiveTab();
    syncCPActivePreset();
    syncColorInput();

    cpToggle.addEventListener('click', function(e) {
      e.stopPropagation();
      cp.classList.toggle('show');
      syncCPActiveTab();
      syncCPActivePreset();
      syncColorInput();
    });

    document.addEventListener('click', function(e) {
      if (!cpToggle.contains(e.target) && !cp.contains(e.target)) {
        cp.classList.remove('show');
      }
    });

    // 模式切换
    cp.querySelectorAll('.cp-tab').forEach(function(tab) {
      tab.addEventListener('click', function() {
        cp.querySelectorAll('.cp-tab').forEach(function(t) { t.classList.remove('active'); });
        this.classList.add('active');
        var mode = this.getAttribute('data-mode');
        document.getElementById('cp-presets-light').style.display = mode === 'light' ? '' : 'none';
        document.getElementById('cp-presets-dark').style.display = mode === 'dark' ? '' : 'none';
        syncCPActivePreset();
        syncColorInput();
      });
    });

    // 预设颜色点击
    cp.querySelectorAll('.cp-presets button').forEach(function(btn) {
      btn.addEventListener('click', function() {
        var color = this.getAttribute('data-color');
        var mode = getCPMode();
        setBgColor(mode, color);
        cp.querySelectorAll('.cp-presets button').forEach(function(b) { b.classList.remove('active'); });
        this.classList.add('active');
        syncColorInput();
      });
    });

    // 自定义颜色 input
    var colorInput = document.getElementById('cp-color-input');
    var hexInput = document.getElementById('cp-hex-input');
    if (colorInput) {
      colorInput.addEventListener('input', function() {
        var mode = getCPMode();
        setBgColor(mode, this.value);
        if (hexInput) hexInput.value = this.value;
        syncCPActivePreset();
      });
    }
    if (hexInput) {
      hexInput.addEventListener('change', function() {
        var val = this.value.trim();
        if (/^#[0-9a-fA-F]{6}$/.test(val)) {
          var mode = getCPMode();
          setBgColor(mode, val);
          if (colorInput) colorInput.value = val;
          syncCPActivePreset();
        } else {
          showToast('请输入有效 hex 颜色，如 #1f2937', 'warning');
          this.value = colorInput ? colorInput.value : '';
        }
      });
    }
  }

  function getCPMode() {
    var active = document.querySelector('.cp-tab.active');
    return active ? active.getAttribute('data-mode') : 'light';
  }

  function setBgColor(mode, color) {
    localStorage.setItem(mode + 'BgColor', color);
    applyBgColor(mode, color);
    var wp = localStorage.getItem('wallpaper');
    if (wp) applyWallpaper(wp);
  }

  function hexToRgb(hex) {
    var m = /^#?([a-f\d]{2})([a-f\d]{2})([a-f\d]{2})$/i.exec(hex);
    return m ? [parseInt(m[1],16), parseInt(m[2],16), parseInt(m[3],16)] : [0,0,0];
  }
  function rgbToHsl(r,g,b) {
    r/=255; g/=255; b/=255;
    var max=Math.max(r,g,b), min=Math.min(r,g,b), h,s,l=(max+min)/2;
    if(max===min){ h=s=0; } else {
      var d=max-min;
      s = l>0.5 ? d/(2-max-min) : d/(max+min);
      if(max===r) h=((g-b)/d+(g<b?6:0))/6;
      else if(max===g) h=((b-r)/d+2)/6;
      else h=((r-g)/d+4)/6;
    }
    return [h*360, s, l];
  }
  function hslToRgb(h,s,l) {
    h/=360;
    function hue2rgb(p,q,t){if(t<0)t+=1;if(t>1)t-=1;if(t<1/6)return p+(q-p)*6*t;if(t<1/2)return q;if(t<2/3)return p+(q-p)*(2/3-t)*6;return p;}
    var r,g,b;
    if(s===0){ r=g=b=l; } else {
      var q = l < 0.5 ? l*(1+s) : l+s-l*s, p = 2*l-q;
      r = hue2rgb(p,q,h+1/3); g = hue2rgb(p,q,h); b = hue2rgb(p,q,h-1/3);
    }
    return [Math.round(r*255), Math.round(g*255), Math.round(b*255)];
  }
  function rgbToHex(r,g,b){return '#'+[r,g,b].map(function(v){return v.toString(16).padStart(2,'0');}).join('');}

  // 根据背景色生成协调的暗黑模式主色（同色相，高饱和中亮）
  function computeDarkPrimaryColor(bgHex) {
    var rgb = hexToRgb(bgHex);
    var hsl = rgbToHsl(rgb[0], rgb[1], rgb[2]);
    // 背景通常是暗色，主色用高饱和、中等亮度，色相与背景一致
    var primaryS = Math.min(0.9, Math.max(0.55, hsl[1] + 0.35));
    var primaryL = 0.62;
    if (hsl[2] > 0.18) { primaryL = 0.68; primaryS = Math.min(0.85, primaryS - 0.05); }
    var prgb = hslToRgb(hsl[0], primaryS, primaryL);
    return rgbToHex(prgb[0], prgb[1], prgb[2]);
  }

  function applyBgColor(mode, color) {
    var style = document.getElementById('bg-color-style');
    if (!style) {
      style = document.createElement('style');
      style.id = 'bg-color-style';
      document.head.appendChild(style);
    }
    if (mode === 'dark') {
      var primaryColor = localStorage.getItem('darkPrimaryColor') || computeDarkPrimaryColor(color);
      localStorage.setItem('darkPrimaryColor', primaryColor);
      var rgb = hexToRgb(primaryColor);
      var rgbStr = rgb[0]+','+rgb[1]+','+rgb[2];
      var rgb2 = hexToRgb(adjustLightness(primaryColor, 0.85));
      var rgb2Str = rgb2[0]+','+rgb2[1]+','+rgb2[2];
      style.textContent =
        'html.dark body{background:' + color + ' !important}' +
        'html.dark body::after{background:linear-gradient(180deg,' + color + 'cc,' + color + 'd9) !important}' +
        'html.dark .site-header{background:rgba(0,0,0,0.4) !important}' +
        'html.dark .card,html.dark .hero{background:rgba(255,255,255,0.06) !important}' +
        'html.dark .card.narrow{background:rgba(255,255,255,0.08) !important}' +
        'html.dark .article-item{background:rgba(255,255,255,0.05) !important}' +
        'html.dark{--primary:' + primaryColor + ' !important;--primary-light:' + adjustLightness(primaryColor, 0.85) + ' !important;--primary-dark:' + adjustDarkness(primaryColor, 0.85) + ' !important;--primary-rgb:' + rgbStr + ' !important;--primary-light-rgb:' + rgb2Str + ' !important;}';
    } else {
      style.textContent =
        'html:not(.dark) body{background:' + color + ' !important}' +
        'html:not(.dark) body::after{background:linear-gradient(180deg,' + color + 'cc,' + color + 'd9) !important}';
    }
  }

  function adjustLightness(hex, factor) {
    var rgb = hexToRgb(hex);
    return rgbToHex(Math.round(rgb[0]+(255-rgb[0])*factor), Math.round(rgb[1]+(255-rgb[1])*factor), Math.round(rgb[2]+(255-rgb[2])*factor));
  }
  function adjustDarkness(hex, factor) {
    var rgb = hexToRgb(hex);
    return rgbToHex(Math.round(rgb[0]*factor), Math.round(rgb[1]*factor), Math.round(rgb[2]*factor));
  }

  function syncCPActiveTab() {
    // 根据当前实际模式高亮对应 tab
    var isDark = document.documentElement.classList.contains('dark');
    var mode = isDark ? 'dark' : 'light';
    cp.querySelectorAll('.cp-tab').forEach(function(t) {
      t.classList.toggle('active', t.getAttribute('data-mode') === mode);
    });
    document.getElementById('cp-presets-light').style.display = mode === 'light' ? '' : 'none';
    document.getElementById('cp-presets-dark').style.display = mode === 'dark' ? '' : 'none';
  }

  function syncCPActivePreset() {
    var mode = getCPMode();
    var saved = localStorage.getItem(mode + 'BgColor') || (mode === 'dark' ? '#111827' : '#f0f2f5');
    var container = cp.querySelector('#cp-presets-' + mode);
    if (container) {
      container.querySelectorAll('button').forEach(function(b) {
        b.classList.toggle('active', b.getAttribute('data-color') === saved);
      });
    }
  }

  function syncColorInput() {
    var mode = getCPMode();
    var saved = localStorage.getItem(mode + 'BgColor') || (mode === 'dark' ? '#111827' : '#f0f2f5');
    if (colorInput) colorInput.value = saved;
    if (hexInput) hexInput.value = saved;
  }  // 壁纸功能
  var wpApi = (typeof WALLPAPER_CONFIG !== 'undefined' && WALLPAPER_CONFIG.api) ? WALLPAPER_CONFIG.api : '';
  var wpEnabled = (typeof WALLPAPER_CONFIG !== 'undefined') ? WALLPAPER_CONFIG.enabled : false;

  // 判断是否为直接图片链接
  function isDirectImage(url) {
    return /\.(jpg|jpeg|png|gif|webp|bmp)(\?.*)?$/i.test(url);
  }

  // 加载壁纸（支持 API 和直接链接）
  function loadWallpaper(source) {
    if (isDirectImage(source)) {
      // 直接图片链接
      localStorage.setItem('wallpaper', source);
      applyWallpaper(source);
      return Promise.resolve(source);
    } else {
      // API 接口
      return fetch(source)
        .then(function(r) { var u = r.url; return r.blob().then(function(){ return u; }); })
        .then(function(url) { localStorage.setItem('wallpaper', url); applyWallpaper(url); return url; });
    }
  }

  // 首次访问自动加载壁纸
  if (wpEnabled && wpApi && !localStorage.getItem('wallpaper')) {
    loadWallpaper(wpApi).catch(function(){});
  }

  // 换壁纸
  var wpBtn = document.getElementById('wpRefresh');
  if (wpBtn) {
    if (!wpEnabled || !wpApi) {
      wpBtn.style.display = 'none';
    } else {
      // 自定义 URL 不显示换壁纸按钮（固定图片）
      if (isDirectImage(wpApi)) {
        wpBtn.style.display = 'none';
      } else {
        wpBtn.addEventListener('click', function() {
          wpBtn.querySelector('i').className = 'fa fa-spinner fa-spin';
          loadWallpaper(wpApi)
            .then(function() { wpBtn.querySelector('i').className = 'fa fa-picture-o'; })
            .catch(function() { wpBtn.querySelector('i').className = 'fa fa-picture-o'; });
        });
      }
    }
  }

  // 移动端菜单
  var menuBtn = document.getElementById('menuToggle');
  var navLinks = document.querySelector('.nav-links');
  if (menuBtn && navLinks) {
    menuBtn.addEventListener('click', function() {
      navLinks.classList.toggle('open');
    });
    var links = navLinks.querySelectorAll('a');
    for (var i = 0; i < links.length; i++) {
      links[i].addEventListener('click', function() {
        navLinks.classList.remove('open');
      });
    }
  }

  // 点赞
  var likeBtn = document.getElementById('like-btn');
  if (likeBtn) {
    likeBtn.addEventListener('click', function() {
      var url = likeBtn.dataset.url;
      fetch(url, { method: 'POST' })
        .then(function(r) { return r.json(); })
        .then(function(data) {
          if (data.code === 0) {
            var countEl = document.getElementById('like-count');
            if (countEl && data.data && data.data.like_count != null) {
              countEl.textContent = data.data.like_count;
            }
            likeBtn.innerHTML = '已赞 <span id="like-count">' + (data.data ? data.data.like_count : '') + '</span>';
            likeBtn.disabled = true;
            showToast('点赞成功', 'success');
          } else if (data.code === 401) {
            showToast('请先登录', 'warning');
          } else if (data.code === 1) {
            likeBtn.innerHTML = '已赞 <span id="like-count">' + (data.data ? data.data.like_count : '') + '</span>';
            likeBtn.disabled = true;
          }
        })
        .catch(function(e) { console.error(e); });
    });
  }

  // 图片点击放大预览（事件委托，所有页面生效）
  (function(){
    var lb=document.createElement('div');
    lb.className='img-lightbox';
    lb.innerHTML='<button class="img-lightbox-close">&times;</button><img class="img-lightbox-img">';
    document.body.appendChild(lb);
    var lbImg=lb.querySelector('.img-lightbox-img');
    function closeLb(){lb.classList.remove('show');lbImg.src='';}
    lb.addEventListener('click',function(e){if(e.target===lb)closeLb();});
    lb.querySelector('.img-lightbox-close').addEventListener('click',closeLb);
    document.addEventListener('keydown',function(e){if(e.key==='Escape')closeLb();});
    document.body.addEventListener('click',function(e){
      var img=e.target;
      if(img.tagName!=='IMG')return;
      if(!img.closest('.markdown-body'))return;
      e.preventDefault();
      e.stopPropagation();
      lbImg.src=img.src;
      lb.classList.add('show');
    },true);
  })();

  // 当前导航高亮
  var path = location.pathname;
  var navItems = document.querySelectorAll('.nav-links > a');
  for (var i = 0; i < navItems.length; i++) {
    var a = navItems[i];
    var href = a.getAttribute('href');
    if (href === '/' && path === '/') {
      a.classList.add('active');
    } else if (href && href !== '/' && path.indexOf(href) === 0) {
      a.classList.add('active');
    }
  }

});
