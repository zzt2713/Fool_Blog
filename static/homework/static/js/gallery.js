/* ==========================================================================
   个人作品集 —— 图集灯箱
   功能：点击放大 / 左右切换 / ESC 关闭 / 点击遮罩关闭
   ========================================================================== */
(function () {
  'use strict';

  var lightbox = document.getElementById('lightbox');
  if (!lightbox) return;

  var items = Array.prototype.slice.call(document.querySelectorAll('.gallery__item'));
  var content = lightbox.querySelector('.lightbox__content');
  var icon = lightbox.querySelector('.lightbox__content i');
  var caption = lightbox.querySelector('.lightbox__caption');
  var closeBtn = lightbox.querySelector('.lightbox__close');
  var prevBtn = lightbox.querySelector('.lightbox__nav--prev');
  var nextBtn = lightbox.querySelector('.lightbox__nav--next');

  var current = 0;

  /* ------------------------------------------------------------------------
    打开灯箱并显示第 index 张
     ------------------------------------------------------------------------ */
  function open(index) {
    current = index;
    render();
    lightbox.classList.add('is-open');
    /* 锁定页面滚动，避免背景跟着动 */
    document.body.style.overflow = 'hidden';
    closeBtn.focus();
  }

  /* 关闭 */
  function close() {
    lightbox.classList.remove('is-open');
    document.body.style.overflow = '';
  }

  /* ------------------------------------------------------------------------
    渲染当前项：把图集的配色和图标同步到灯箱里
     ------------------------------------------------------------------------ */
  function render() {
    var item = items[current];
    if (!item) return;

    /* 配色取自被点击的那一项，保证灯箱里和缩略图颜色一致 */
    var style = item.getAttribute('style') || '';
    content.setAttribute('style', style);

    var itemIcon = item.querySelector('i');
    if (itemIcon && icon) {
      icon.className = itemIcon.className;
    }

    var title = item.getAttribute('data-title') || '';
    if (caption) {
      caption.innerHTML = '<strong>' + title + '</strong>　' +
        (current + 1) + ' / ' + items.length;
    }
  }

  /* 上一张 / 下一张：循环 */
  function go(step) {
    current = (current + step + items.length) % items.length;
    render();
  }

  /* ------------------------------------------------------------------------
    事件绑定
     ------------------------------------------------------------------------ */
  items.forEach(function (item, i) {
    item.addEventListener('click', function () {
      open(i);
    });
  });

  closeBtn.addEventListener('click', close);

  prevBtn.addEventListener('click', function (e) {
    e.stopPropagation();
    go(-1);
  });

  nextBtn.addEventListener('click', function (e) {
    e.stopPropagation();
    go(1);
  });

  /* 点击遮罩关闭，但点内容区不关 */
  lightbox.addEventListener('click', function (e) {
    if (e.target === lightbox) close();
  });

  /* 键盘：ESC 关闭，左右切换 */
  document.addEventListener('keydown', function (e) {
    if (!lightbox.classList.contains('is-open')) return;

    if (e.key === 'Escape') {
      close();
    } else if (e.key === 'ArrowLeft') {
      go(-1);
    } else if (e.key === 'ArrowRight') {
      go(1);
    }
  });
})();
