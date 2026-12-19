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
  // 兼容两种包裹层类名：旧版 .input-eye-wrap、新版 .np-input-wrap。
  // 都找不到时退回到按钮的父元素，避免 closest 返回 null 导致点击无反应。
  var wrap = btn.closest('.input-eye-wrap') || btn.closest('.np-input-wrap') || btn.parentElement;
  if (!wrap) return;
  var input = wrap.querySelector('input');
  if (!input) return;
  var isPwd = input.type === 'password';
  input.type = isPwd ? 'text' : 'password';
  btn.innerHTML = isPwd
    ? '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19m-6.72-1.07a3 3 0 1 1-4.24-4.24"/><line x1="1" y1="1" x2="23" y2="23"/></svg>'
    : '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/></svg>';
  btn.setAttribute('aria-label', isPwd ? __t('js.hide_pwd') : __t('js.show_pwd'));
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
        showToast(__t('js.fill_required') + name, 'warning');
        f.focus();
        return;
      }
      if (f.type === 'email' && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(f.value)) {
        showToast(__t('js.email_invalid'), 'warning');
        f.focus();
        return;
      }
      if (f.pattern && !new RegExp(f.pattern).test(f.value)) {
        showToast(f.title || __t('js.format_invalid'), 'warning');
        f.focus();
        return;
      }
    }
    form.dataset.submitting = '1';

    var card = form.closest('.auth-card');
    var btn = form.querySelector('.auth-submit');

    var overlay = document.createElement('div');
    overlay.className = 'auth-overlay';
    overlay.innerHTML = '<div class="auth-overlay-spinner"></div><div class="auth-overlay-text">' + (form.dataset.loadingText || __t('js.processing')) + '</div>';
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
        var errMsg = errEl ? errEl.textContent.trim() : __t('js.op_failed');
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

  // 明/暗模式分段开关（导航栏）
  var modeLight = document.getElementById('modeLight');
  var modeDark = document.getElementById('modeDark');
  if (modeLight && modeDark) {
    // 暗黑状态由 head 内联脚本先行恢复，这里把选中项对齐到实际模式
    var syncModeSwitch = function() {
      modeDark.checked = document.documentElement.classList.contains('dark');
      modeLight.checked = !modeDark.checked;
    };
    syncModeSwitch();
    var onModeChange = function() {
      var isDark = modeDark.checked;
      document.documentElement.classList.toggle('dark', isDark);
      localStorage.setItem('darkMode', isDark);
      var wp = localStorage.getItem('wallpaper');
      if (wp) applyWallpaper(wp);
    };
    modeLight.addEventListener('change', onModeChange);
    modeDark.addEventListener('change', onModeChange);
  }

  // 文章详情页右下角的明暗切换按钮。
  // 该页隐藏了顶部导航，没有分段开关，这里补一个等效入口：
  // 走同一套逻辑（html.dark + localStorage.darkMode + 重刷壁纸），两边状态始终一致。
  var themeBtn = document.getElementById('btn-theme');
  if (themeBtn) {
    var syncThemeBtn = function() {
      var isDark = document.documentElement.classList.contains('dark');
      themeBtn.innerHTML = '<i class="fa ' + (isDark ? 'fa-sun-o' : 'fa-moon-o') + '"></i>';
      themeBtn.setAttribute('title', isDark ? __t('js.to_light') : __t('js.to_dark'));
      themeBtn.setAttribute('aria-label', isDark ? __t('js.to_light') : __t('js.to_dark'));
    };
    themeBtn.addEventListener('click', function() {
      var isDark = !document.documentElement.classList.contains('dark');
      document.documentElement.classList.toggle('dark', isDark);
      localStorage.setItem('darkMode', isDark);
      // 与分段开关保持一致：暗色壁纸需要按新底色重新叠加遮罩
      var wp = localStorage.getItem('wallpaper');
      if (wp) applyWallpaper(wp);
      // 同步顶部导航的分段开关（若本页存在）
      var mDark = document.getElementById('modeDark');
      var mLight = document.getElementById('modeLight');
      if (mDark && mLight) {
        mDark.checked = isDark;
        mLight.checked = !isDark;
      }
      syncThemeBtn();
    });
    syncThemeBtn();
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
          showToast(__t('js.hex_invalid'), 'warning');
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
    // 每个模式用独立的 style 元素，避免 light/dark 互相覆盖
    var style = document.getElementById('bg-color-style-' + mode);
    if (!style) {
      style = document.createElement('style');
      style.id = 'bg-color-style-' + mode;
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
        'html.dark body{background-color:' + color + ' !important}' +
        'html.dark body::after{background:linear-gradient(180deg,' + color + '59,' + color + '8c) !important}' +
        'html.dark{--primary:' + primaryColor + ' !important;--primary-light:' + adjustLightness(primaryColor, 0.72) + ' !important;--primary-dark:' + adjustDarkness(primaryColor, 0.78) + ' !important;--primary-rgb:' + rgbStr + ' !important;--primary-light-rgb:' + rgb2Str + ' !important;}';
    } else {
      style.textContent =
        'html:not(.dark) body{background-color:' + color + ' !important}' +
        'html:not(.dark) body::after{background:linear-gradient(180deg,' + color + '7a,' + color + 'ad) !important}';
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
  // 主源：同源接口解析随机图 302 落地的直链（上游无 CORS，浏览器读不到 Location），
  // 按设备区分电脑（pc）/手机（mb），按 wallpaperSource 区分上游站点
  var wpDevice = /Android|iPhone|iPad|iPod|Mobile/i.test(navigator.userAgent) ? 'mb' : 'pc';
  var wpSource = localStorage.getItem('wallpaperSource') || 'uapis';
  // uapis 的子分类；空值表示「按设备自动」（acg + 当前设备）
  var wpCategory = localStorage.getItem('wallpaperCategory') || '';
  function wpURL() {
    var u = '/api/wallpaper?device=' + wpDevice + '&source=' + encodeURIComponent(wpSource);
    if (wpCategory) u += '&category=' + encodeURIComponent(wpCategory);
    return u;
  }
  var wpPrimary = wpURL();

  // 判断是否为直接图片链接
  function isDirectImage(url) {
    return /\.(jpg|jpeg|png|gif|webp|bmp)(\?.*)?$/i.test(url);
  }

  function saveAndApply(url) {
    localStorage.setItem('wallpaper', url);
    // 用户重新设置了壁纸，撤销「已关闭」状态
    localStorage.removeItem('wallpaperOff');
    applyWallpaper(url);
    return url;
  }

  // 主源：接口返回 {data:{url}}，url 是上游 302 落地的壁纸直链（如 uapis.cn/assets/...jpg）。
  // 只存这个直链，浏览器直连 CDN 加载图片（资产自带 7 天浏览器缓存），字节不过本站服务器
  function refreshWallpaper() {
    return fetch(wpURL()).then(function(r) {
      if (!r.ok) throw new Error('HTTP ' + r.status);
      return r.json();
    }).then(function(d) {
      var u = d && d.data && d.data.url;
      if (!u) throw new Error('wallpaper api no url');
      return saveAndApply(u);
    });
  }

  // 首次访问自动加载壁纸。
  // wallpaperOff 标记：用户主动清空过壁纸，之后不再自动拉取，
  // 否则清空只是删掉 wallpaper，下次进页面又会被当成「首次访问」重新随机。
  // 旧版本存过 /api/wallpaper 形式的 URL（该接口现在返回 JSON 而非图片），自动重新解析成直链
  var wpStored = localStorage.getItem('wallpaper');
  if (wpEnabled && wpApi && (!wpStored || wpStored.indexOf('/api/wallpaper') === 0) && !localStorage.getItem('wallpaperOff')) {
    refreshWallpaper().catch(function(){});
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
          refreshWallpaper()
            .then(function() {
              wpBtn.querySelector('i').className = 'fa fa-picture-o';
              showToast(__t('js.wallpaper_switched'), 'success');
            })
            .catch(function() {
              wpBtn.querySelector('i').className = 'fa fa-picture-o';
              showToast(__t('js.wallpaper_fail'), 'error');
            });
        });
      }
    }
  }

  // 壁纸源切换：选中即换一张，并记住选择（localStorage，仅对自己生效）
  var wpSrcList = document.getElementById('wpSrcList');
  if (wpSrcList) {
    var srcBtns = wpSrcList.querySelectorAll('.wp-src');
    var catList = document.getElementById('wpCatList');
    var catBtns = catList ? catList.querySelectorAll('.wp-cat') : [];

    function markSrc() {
      for (var i = 0; i < srcBtns.length; i++) {
        srcBtns[i].classList.toggle('on', srcBtns[i].getAttribute('data-src') === wpSource);
      }
      // 只有 uapis 有子分类，选中时才展开
      if (catList) catList.hidden = (wpSource !== 'uapis');
      for (var j = 0; j < catBtns.length; j++) {
        catBtns[j].classList.toggle('on', catBtns[j].getAttribute('data-cat') === wpCategory);
      }
    }

    // 按当前设备隐藏不可用的分类（acg 的 pc / mb 是两个独立资源池）
    for (var ci = 0; ci < catBtns.length; ci++) {
      var dev = catBtns[ci].getAttribute('data-dev');
      if (dev && dev !== wpDevice) catBtns[ci].hidden = true;
    }

    function applySource(label) {
      if (!wpEnabled) { showToast(__t('js.wallpaper_off'), 'warning'); return; }
      refreshWallpaper()
        .then(function() { showToast(__t('js.switched_to', label), 'success'); })
        .catch(function() { showToast(__t('js.wallpaper_fail'), 'error'); });
    }

    markSrc();
    for (var si = 0; si < srcBtns.length; si++) {
      srcBtns[si].addEventListener('click', function() {
        var next = this.getAttribute('data-src');
        if (next === wpSource) return;
        var label = this.querySelector('.wp-src-name').textContent;
        wpSource = next;
        localStorage.setItem('wallpaperSource', wpSource);
        markSrc();
        applySource(label);
      });
    }

    // 子分类：点击后立即换图，并记住选择
    for (var ki = 0; ki < catBtns.length; ki++) {
      catBtns[ki].addEventListener('click', function() {
        var next = this.getAttribute('data-cat');
        if (next === wpCategory) return;
        wpCategory = next;
        localStorage.setItem('wallpaperCategory', wpCategory);
        markSrc();
        applySource(this.textContent.trim());
      });
    }
  }

  // 上传本地背景（仅保存在自己浏览器，不影响他人看到的背景）
  var wpUploadBtn = document.getElementById('wpUpload');
  var wpUploadInput = document.getElementById('wpUploadInput');
  if (wpUploadBtn && wpUploadInput) {
    wpUploadBtn.addEventListener('click', function() { wpUploadInput.click(); });
    wpUploadInput.addEventListener('change', function() {
      var file = wpUploadInput.files && wpUploadInput.files[0];
      wpUploadInput.value = '';
      if (!file) return;
      if (!/^image\//.test(file.type)) { showToast(__t('js.pick_image'), 'error'); return; }
      wpUploadBtn.querySelector('i').className = 'fa fa-spinner fa-spin';
      compressImage(file)
        .then(function(dataURL) {
          wpUploadBtn.querySelector('i').className = 'fa fa-upload';
          if (dataURL.length > 4.5 * 1024 * 1024) {
            showToast(__t('js.image_too_big'), 'error');
            return;
          }
          try {
            localStorage.setItem('wallpaper', dataURL);
            // 用户主动上传壁纸，撤销「已关闭」状态
            localStorage.removeItem('wallpaperOff');
          } catch (e) {
            showToast(__t('js.storage_full'), 'error');
            return;
          }
          applyWallpaper(dataURL);
          showToast(__t('js.bg_set'), 'success');
        })
        .catch(function() {
          wpUploadBtn.querySelector('i').className = 'fa fa-upload';
          showToast(__t('js.image_fail'), 'error');
        });
    });
  }

  // 从链接设置壁纸（仅保存在自己浏览器）
  var wpUrlInput = document.getElementById('wpUrlInput');
  var wpUrlApply = document.getElementById('wpUrlApply');
  if (wpUrlInput && wpUrlApply) {
    var applyUrlWallpaper = function() {
      var url = (wpUrlInput.value || '').trim();
      if (!url) { showToast(__t('js.paste_url'), 'warning'); wpUrlInput.focus(); return; }
      // 只接受 http(s) 或站内绝对路径，避免 javascript: 之类的伪协议
      if (!/^(https?:\/\/|\/)/i.test(url)) {
        showToast(__t('js.bad_protocol'), 'error');
        return;
      }
      if (!isDirectImage(url)) {
        showToast(__t('js.need_direct_image'), 'warning');
        return;
      }
      wpUrlApply.disabled = true;
      wpUrlApply.textContent = __t('js.loading');
      saveAndApply(url);
      // 图片可能加载失败（404 / 防盗链），用 Image 预检一次再给反馈
      var probe = new Image();
      probe.onload = function() {
        wpUrlApply.disabled = false;
        wpUrlApply.textContent = __t('js.apply');
        showToast(__t('js.wallpaper_set'), 'success');
      };
      probe.onerror = function() {
        wpUrlApply.disabled = false;
        wpUrlApply.textContent = __t('js.apply');
        showToast(__t('js.image_load_fail'), 'error');
        localStorage.removeItem('wallpaper');
        clearWallpaper();
      };
      probe.src = url;
    };

    wpUrlApply.addEventListener('click', applyUrlWallpaper);
    wpUrlInput.addEventListener('keydown', function(e) {
      if (e.key === 'Enter') { e.preventDefault(); applyUrlWallpaper(); }
    });
    // 打开浮层时回填当前壁纸地址，方便直接修改
    var wpMenu = wpUrlInput.closest('.wp-menu');
    if (wpMenu) {
      wpMenu.addEventListener('mouseenter', function() {
        if (wpUrlInput.value) return;
        var cur = localStorage.getItem('wallpaper') || '';
        // data: 开头的 base64 本地图太长，不回填
        if (cur && cur.indexOf('data:') !== 0) wpUrlInput.value = cur;
      });
    }
  }

  // 清除自定义背景（恢复默认）
  var wpClearBtn = document.getElementById('wpClear');
  if (wpClearBtn) {
    wpClearBtn.addEventListener('click', function() {
      localStorage.removeItem('wallpaper');
      // 记录「用户已关闭壁纸」，阻止下次进页面时自动重新随机
      localStorage.setItem('wallpaperOff', '1');
      clearWallpaper();
      showToast(__t('js.bg_reset'), 'success');
    });
  }

  // 压缩图片：最长边 2200px、JPEG 0.82，优先用 createImageBitmap 处理 EXIF 方向
  function compressImage(file) {
    return loadImageForWallpaper(file).then(function(img) {
      var maxSide = 2200;
      var w = img.width, h = img.height;
      var scale = Math.min(1, maxSide / Math.max(w, h));
      var cw = Math.round(w * scale), ch = Math.round(h * scale);
      var canvas = document.createElement('canvas');
      canvas.width = cw;
      canvas.height = ch;
      var ctx = canvas.getContext('2d');
      ctx.fillStyle = '#ffffff';
      ctx.fillRect(0, 0, cw, ch);
      ctx.drawImage(img, 0, 0, cw, ch);
      if (img.close) img.close();
      return canvas.toDataURL('image/jpeg', 0.82);
    });
  }

  function loadImageForWallpaper(file) {
    if (window.createImageBitmap) {
      return createImageBitmap(file, { imageOrientation: 'from-image' })
        .catch(function() { return loadViaImg(file); });
    }
    return loadViaImg(file);
  }

  function loadViaImg(file) {
    return new Promise(function(resolve, reject) {
      var url = URL.createObjectURL(file);
      var img = new Image();
      img.onload = function() { URL.revokeObjectURL(url); resolve(img); };
      img.onerror = function() { URL.revokeObjectURL(url); reject(new Error('image decode failed')); };
      img.src = url;
    });
  }

  function clearWallpaper() {
    var b = document.body;
    if (!b) return;
    var st = document.getElementById('wp-bg');
    if (st) st.textContent = '';
    b.classList.remove('has-wallpaper');
    b.removeAttribute('data-wallpaper');
  }

  // 玻璃浮条：滚动后加深阴影，让浮条与内容分层更清楚
  // at-top：处于页面顶部时配合「开着壁纸」切透明叠图态（navtop.css），滚离即恢复玻璃
  // 导航常驻吸顶，不随页面滚动收起
  var gnavWrap = document.querySelector('.gnav-wrap');
  if (gnavWrap) {
    var syncGnav = function() {
      var y = window.pageYOffset || 0;
      gnavWrap.classList.toggle('scrolled', y > 6);
      gnavWrap.classList.toggle('at-top', y < 40);
    };
    window.addEventListener('scroll', syncGnav, { passive: true });
    syncGnav();
  }

  // 语言切换器：宽屏悬停即开，触屏没有 hover，所以点击也要能开合
  var langMenu = document.getElementById('langSwitcher');
  var langToggle = document.getElementById('langToggle');
  if (langMenu && langToggle) {
    langToggle.addEventListener('click', function(e) {
      e.stopPropagation();
      var open = langMenu.classList.toggle('open');
      langToggle.setAttribute('aria-expanded', open ? 'true' : 'false');
    });
    document.addEventListener('click', function(e) {
      if (!langMenu.contains(e.target)) {
        langMenu.classList.remove('open');
        langToggle.setAttribute('aria-expanded', 'false');
      }
    });
  }

  // 移动端「更多」菜单：展开顶部 .nav-links 工具浮层
  var menuBtn = document.getElementById('menuToggle');
  var navLinks = document.querySelector('.nav-links');
  if (menuBtn && navLinks) {
    var setOpen = function(open) {
      navLinks.classList.toggle('open', open);
      menuBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
    };
    menuBtn.addEventListener('click', function(e) {
      e.stopPropagation();
      setOpen(!navLinks.classList.contains('open'));
    });
    var links = navLinks.querySelectorAll('a');
    for (var i = 0; i < links.length; i++) {
      links[i].addEventListener('click', function() {
        setOpen(false);
      });
    }
    document.addEventListener('click', function(e) {
      if (!navLinks.contains(e.target) && !menuBtn.contains(e.target)) {
        setOpen(false);
      }
    });
    // 浮层贴顶部而非 Dock，滚出视口后自动收起
    window.addEventListener('resize', function() {
      if (window.innerWidth > 980) setOpen(false);
    });
  }

  // 导航搜索（常驻区，通知左侧）：点击图标聚焦展开，回车跳 /search{Suffix}?q=关键词
  var navSearchInput = document.getElementById('navSearchInput');
  var navSearchBtn = document.getElementById('navSearchBtn');
  if (navSearchInput && navSearchBtn) {
    navSearchBtn.addEventListener('click', function() { navSearchInput.focus(); });
    navSearchInput.addEventListener('keydown', function(e) {
      if (e.key === 'Enter') {
        var q = navSearchInput.value.trim();
        if (q) {
          var box = navSearchInput.closest('.nav-search');
          var base = box ? (box.getAttribute('data-search-url') || '/search') : '/search';
          location.href = base + '?q=' + encodeURIComponent(q);
        }
      }
    });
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
            likeBtn.classList.remove('like-animate');
            void likeBtn.offsetWidth;
            likeBtn.classList.add('like-animate');
            var count = data.data ? data.data.like_count : 0;
            likeBtn.innerHTML = __t('js.liked') + ' <span id="like-count">' + count + '</span>';
            var statEl = document.getElementById('like-count-stat');
            if (statEl) statEl.textContent = count;
            likeBtn.disabled = true;
            showToast(__t('js.like_ok'), 'success');
            setTimeout(function() { likeBtn.classList.remove('like-animate'); }, 500);
          } else if (data.code === 401) {
            showToast(__t('js.login_first'), 'warning');
          } else if (data.code === 1) {
            var count2 = data.data ? data.data.like_count : 0;
            likeBtn.innerHTML = __t('js.liked') + ' <span id="like-count">' + count2 + '</span>';
            likeBtn.disabled = true;
          }
        })
        .catch(function(e) { console.error(e); });
    });
  }

  // 图片点击放大预览（事件委托，所有页面生效）
  // 支持：左右切换（按钮 / ←→ 键）、点击图片或滚轮缩放、拖拽平移
  (function(){
    var lb=document.createElement('div');
    lb.className='img-lightbox';
    lb.innerHTML=
      '<button class="img-lightbox-close">&times;</button>'
      +'<button class="img-lightbox-prev" type="button" aria-label="'+__t('js.prev_image')+'">&#8249;</button>'
      +'<button class="img-lightbox-next" type="button" aria-label="'+__t('js.next_image')+'">&#8250;</button>'
      +'<img class="img-lightbox-img">'
      +'<div class="img-lightbox-bar"><span class="img-lightbox-cnt"></span><span class="img-lightbox-tip">点击图片缩放 · ← → 切换</span></div>';
    document.body.appendChild(lb);

    var lbImg=lb.querySelector('.img-lightbox-img');
    var cntEl=lb.querySelector('.img-lightbox-cnt');
    var gallery=[];      // 当前页面所有可放大的图片
    var cur=0;
    var scale=1;         // 当前缩放倍数
    var tx=0, ty=0;      // 平移偏移
    var dragging=false, dragX=0, dragY=0, startX=0, startY=0;

    function applyTransform(){
      lbImg.style.transform='translate('+tx+'px,'+ty+'px) scale('+scale+')';
      lb.classList.toggle('is-zoomed', scale>1);
    }
    function resetView(){ scale=1; tx=0; ty=0; applyTransform(); }

    function show(i){
      if(!gallery.length) return;
      cur=(i+gallery.length)%gallery.length;
      lbImg.src=gallery[cur].src;
      lbImg.alt=gallery[cur].alt||'';
      cntEl.textContent=(cur+1)+' / '+gallery.length;
      resetView();
      // 只有一张时隐藏左右按钮
      lb.classList.toggle('single', gallery.length<2);
    }
    function openFrom(img){
      gallery=Array.prototype.slice.call(document.querySelectorAll('.markdown-body img'));
      var idx=gallery.indexOf(img);
      if(idx<0){ gallery=[img]; idx=0; }
      show(idx);
      lb.classList.add('show');
    }
    function closeLb(){
      lb.classList.remove('show','is-zoomed','single');
      lbImg.src='';
      resetView();
    }

    // 点击图片：放大 / 还原（1x ↔ 2x）
    lbImg.addEventListener('click',function(e){
      e.stopPropagation();
      if(scale>1){ resetView(); }
      else { scale=2; tx=0; ty=0; applyTransform(); }
    });
    // 滚轮缩放
    lb.addEventListener('wheel',function(e){
      if(!lb.classList.contains('show')) return;
      e.preventDefault();
      var next=scale*(e.deltaY<0?1.12:0.89);
      scale=Math.min(4,Math.max(1,next));
      if(scale===1){ tx=0; ty=0; }
      applyTransform();
    },{passive:false});
    // 拖拽平移（仅在放大状态）
    lbImg.addEventListener('mousedown',function(e){
      if(scale<=1) return;
      e.preventDefault();
      dragging=true; startX=e.clientX-tx; startY=e.clientY-ty;
      lbImg.classList.add('is-dragging');
    });
    window.addEventListener('mousemove',function(e){
      if(!dragging) return;
      tx=e.clientX-startX; ty=e.clientY-startY;
      applyTransform();
    });
    window.addEventListener('mouseup',function(){
      dragging=false; lbImg.classList.remove('is-dragging');
    });

    function next(){ show(cur+1); }
    function prev(){ show(cur-1); }

    lb.querySelector('.img-lightbox-close').addEventListener('click',closeLb);
    lb.querySelector('.img-lightbox-prev').addEventListener('click',function(e){e.stopPropagation();prev();});
    lb.querySelector('.img-lightbox-next').addEventListener('click',function(e){e.stopPropagation();next();});
    // 点遮罩关闭（点图片本身不关）
    lb.addEventListener('click',function(e){ if(e.target===lb) closeLb(); });

    document.addEventListener('keydown',function(e){
      if(!lb.classList.contains('show')) return;
      if(e.key==='Escape') closeLb();
      else if(e.key==='ArrowLeft') prev();
      else if(e.key==='ArrowRight') next();
    });

    // 事件捕获阶段拦截正文图片点击
    document.body.addEventListener('click',function(e){
      var img=e.target;
      if(img.tagName!=='IMG')return;
      if(!img.closest('.markdown-body'))return;
      if(lb.contains(img))return;   // 灯箱内图片由上面的 lbImg 处理
      e.preventDefault();
      e.stopPropagation();
      openFrom(img);
    },true);
  })();

  // 当前导航高亮：顶栏浮条的 .gnav-links，以及窄屏浮层里的 .nav-links-pages
  var path = location.pathname;
  var navItems = document.querySelectorAll('.gnav-links > a, .nav-links-pages > a');
  for (var i = 0; i < navItems.length; i++) {
    var a = navItems[i];
    var href = a.getAttribute('href');
    if (href === '/' && path === '/') {
      a.classList.add('active');
    } else if (href && href !== '/' && path.indexOf(href) === 0) {
      a.classList.add('active');
    }
  }

  // 贡献热力图
  var contribSection = document.querySelector('.contrib-section');
  if (contribSection && contribSection.dataset.url) {
    fetch(contribSection.dataset.url)
      .then(function(r) { return r.json(); })
      .then(function(res) {
        if (res.code === 0) { _contribData = res.data; contribRender(res.data); }
      })
      .catch(function() {});
  }

});

var _srcDesc = {
  login: __t('js.sign_in'), register: __t('js.register'), comment: __t('js.publish'),
  guestbook: __t('js.leave_message'), article: __t('js.publish_article'),
  like_received: __t('js.comment_liked'), comment_received: __t('js.article_commented'),
  article_liked: __t('js.article_liked'), checkin: __t('js.sign_in'),
  read_article: __t('js.read_article'), article_shared: __t('js.share_article'),
  checkin_streak_3: __t('js.streak_3'), checkin_streak_7: __t('js.streak_7'),
  checkin_streak_14: __t('js.streak_14'), checkin_streak_30: __t('js.streak_30'),
  profile_avatar: __t('js.set_avatar'), profile_nickname: __t('js.set_nickname'),
  profile_bio: __t('js.fill_intro'), favorite_article: __t('js.fav_article'),
  favorite_author: __t('js.article_faved'), admin_grant: __t('js.official_gift'),
  visitor: __t('js.daily_visit')
};

function _fmtDate(d) {
  return d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
}

var _contribMonths = [1,2,3,4,5,6,7,8,9,10,11,12].map(function(n){return __t('js.month_fmt', n);});
var _contribData = null;   // 保存最近一次数据，窗口尺寸变化时重渲染

function _contribThousands(n) {
  return String(n).replace(/\B(?=(\d{3})+(?!\d))/g, ',');
}

function contribRender(data) {
  var grid = document.getElementById('contrib-grid');
  var monthsEl = document.getElementById('contrib-months');
  if (!grid || !data) return;
  var counts = data.counts || {};
  var breakdown = data.breakdown || {};

  // level thresholds: quartiles of nonzero counts
  var nonzero = Object.keys(counts).map(function(k) { return counts[k]; }).sort(function(a, b) { return a - b; });
  function quart(p) { return nonzero.length ? nonzero[Math.min(nonzero.length - 1, Math.floor(nonzero.length * p))] : 1; }
  var q1 = quart(0.25), q2 = quart(0.5), q3 = quart(0.75);
  function levelOf(v) {
    if (v <= 0) return 0;
    if (v <= q1) return 1;
    if (v <= q2) return 2;
    if (v <= q3) return 3;
    return 4;
  }

  var days = data.days || 365;
  var today = new Date();
  today = new Date(today.getFullYear(), today.getMonth(), today.getDate());

  /* ---- 尺寸 ----
     格子基准 10px（GitHub 同款），容器放不下时按可用宽度等比缩到 6px；
     仍放不下则由 .contrib-gh 的 overflow-x 横向滚动。 */
  var section = grid.closest('.contrib-section');
  var host = section && section.parentElement;
  var avail = host ? host.clientWidth - 48 : 0;   // 48 = 卡片左右内边距
  var gap = 3;   // 与 app.css 的 --gap 一致
  var weeks = Math.ceil(days / 7);
  var cs = 10;
  if (avail > 0) {
    cs = Math.max(6, Math.min(10, (avail - 32 - (weeks - 1) * gap) / weeks));   // 32 = 星期列宽 + 间距
  }
  if (section) section.style.setProperty('--cs', cs + 'px');

  var start = new Date(data.start + 'T00:00:00');

  // align to Sunday
  var cur = new Date(start.getTime());
  cur.setDate(cur.getDate() - cur.getDay());

  grid.innerHTML = '';
  monthsEl.innerHTML = '';

  /* ---- 月份标签（中文 + 防重叠）----
     每个标签挂在其起始周的列上（grid-column 显式定位）；
     与上一标签列距不足 3 列时整月跳过 —— 月中起始也不会叠字 */
  var lastMonth = -1, lastYear = -1, lastLabelCol = -99, week = 0;

  while (cur <= today) {
    if (cur.getDay() === 0) {
      var mspan = document.createElement('span');
      mspan.style.gridColumn = (week + 1);
      if ((cur.getMonth() !== lastMonth || cur.getFullYear() !== lastYear) &&
          (week - lastLabelCol >= 3 || lastLabelCol < 0)) {
        mspan.textContent = _contribMonths[cur.getMonth()];
        lastMonth = cur.getMonth(); lastYear = cur.getFullYear(); lastLabelCol = week;
      }
      monthsEl.appendChild(mspan);
      week++;
    }
    var cell = document.createElement('span');
    cell.className = 'contrib-cell';
    var ds = _fmtDate(cur);
    var v = counts[ds] || 0;
    if (v > 0) {
      cell.setAttribute('data-level', levelOf(v));
      var parts = [];
      var bk = breakdown[ds] || {};
      Object.keys(bk).forEach(function(s) {
        parts.push((_srcDesc[s] || s) + ' ×' + bk[s]);
      });
      cell.title = ds + ' · ' + v + ' ' + __t('js.times') + (parts.length ? '：' + parts.join('，') : '');
    } else if (cur < start) {
      cell.classList.add('is-empty');
    }
    grid.appendChild(cell);
    cur.setDate(cur.getDate() + 1);
  }

  // pad last week to 7 rows (grid-auto-flow column requires full rows)
  var remainder = grid.children.length % 7;
  if (remainder !== 0) {
    for (var i = remainder; i < 7; i++) {
      var pad = document.createElement('span');
      pad.className = 'contrib-cell is-empty';
      grid.appendChild(pad);
    }
  }

  var totalEl = document.getElementById('contrib-total');
  if (totalEl) {
    totalEl.innerHTML = __t('js.year_total') + '<b>' + _contribThousands(data.total || 0) + '</b>' + __t('js.year_activity');
  }
}

/* 窗口尺寸变化：防抖后按新宽度重渲染（缩窗/格子缩放跟随） */
(function(){
  var t = null;
  window.addEventListener('resize', function() {
    if (t) clearTimeout(t);
    t = setTimeout(function() {
      if (_contribData) contribRender(_contribData);
    }, 200);
  });
})();
