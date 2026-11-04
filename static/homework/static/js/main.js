/* ==========================================================================
   个人作品集 —— 全站共用脚本
   包含：导航滚动态 / 移动端菜单 / 滚动进场动画 / 数字滚动 / 回到顶部
   ========================================================================== */
(function () {
  'use strict';

  /* ------------------------------------------------------------------------
    1. 顶部导航：页面向下滚动后加 .is-scrolled，切换成毛玻璃底
     ------------------------------------------------------------------------ */
  var header = document.querySelector('.header');

  function syncHeader() {
    if (!header) return;
    header.classList.toggle('is-scrolled', window.scrollY > 20);
  }

  window.addEventListener('scroll', syncHeader, { passive: true });
  syncHeader();

  /* ------------------------------------------------------------------------
    2. 移动端菜单：点汉堡按钮展开 / 收起
     ------------------------------------------------------------------------ */
  var navToggle = document.querySelector('.nav-toggle');
  var nav = document.querySelector('.nav');

  if (navToggle && nav) {
    var navIcon = navToggle.querySelector('i');

    navToggle.addEventListener('click', function () {
      var opened = nav.classList.toggle('is-open');
      navToggle.setAttribute('aria-expanded', String(opened));
      if (navIcon) {
        navIcon.className = opened ? 'fa fa-times' : 'fa fa-bars';
      }
    });

    /* 移动端里带子菜单的父项：点一下只展开子菜单，不跳转 */
    nav.querySelectorAll('.nav__item--has-subnav > .nav__link').forEach(function (link) {
      link.addEventListener('click', function (e) {
        if (window.innerWidth > 900) return;
        e.preventDefault();
        link.parentElement.classList.toggle('is-open');
      });
    });

    /* 点击菜单外的地方自动收起 */
    document.addEventListener('click', function (e) {
      if (!nav.classList.contains('is-open')) return;
      if (nav.contains(e.target) || navToggle.contains(e.target)) return;
      nav.classList.remove('is-open');
      navToggle.setAttribute('aria-expanded', 'false');
      if (navIcon) navIcon.className = 'fa fa-bars';
    });
  }

  /* ------------------------------------------------------------------------
    3. 滚动进场动画
    带 .reveal 的元素进入视口后加 .is-visible。
    用 IntersectionObserver 而不是监听 scroll，性能更好也更简洁。
     ------------------------------------------------------------------------ */
  var revealItems = document.querySelectorAll('.reveal');

  if (revealItems.length) {
    if ('IntersectionObserver' in window) {
      var revealObserver = new IntersectionObserver(function (entries) {
        entries.forEach(function (entry) {
          if (!entry.isIntersecting) return;
          entry.target.classList.add('is-visible');
          /* 只播一次，之后不再观察，省性能 */
          revealObserver.unobserve(entry.target);
        });
      }, {
        threshold: 0.12,
        rootMargin: '0px 0px -60px 0px'
      });

      revealItems.forEach(function (el) {
        revealObserver.observe(el);
      });
    } else {
      /* 老浏览器不支持就直接显示，不能让内容永远看不见 */
      revealItems.forEach(function (el) {
        el.classList.add('is-visible');
      });
    }
  }

  /* ------------------------------------------------------------------------
    4. 数字滚动计数
    元素写 <span data-count="128">0</span>，进入视口后从 0 递增到目标值
     ------------------------------------------------------------------------ */
  var counters = document.querySelectorAll('[data-count]');

  if (counters.length && 'IntersectionObserver' in window) {
    var countObserver = new IntersectionObserver(function (entries) {
      entries.forEach(function (entry) {
        if (!entry.isIntersecting) return;

        var el = entry.target;
        var target = parseInt(el.getAttribute('data-count'), 10) || 0;
        var suffix = el.getAttribute('data-suffix') || '';
        var duration = 1400;
        var startTime = null;

        function step(timestamp) {
          if (startTime === null) startTime = timestamp;

          var progress = Math.min((timestamp - startTime) / duration, 1);
          /* easeOutCubic：开头快、结尾慢，观感更自然 */
          var eased = 1 - Math.pow(1 - progress, 3);
          el.textContent = Math.round(target * eased) + suffix;

          if (progress < 1) {
            requestAnimationFrame(step);
          } else {
            el.textContent = target + suffix;
          }
        }

        requestAnimationFrame(step);
        countObserver.unobserve(el);
      });
    }, { threshold: 0.5 });

    counters.forEach(function (el) {
      countObserver.observe(el);
    });
  }

  /* ------------------------------------------------------------------------
    5. 回到顶部按钮
     ------------------------------------------------------------------------ */
  var toTop = document.querySelector('.to-top');

  if (toTop) {
    window.addEventListener('scroll', function () {
      toTop.classList.toggle('is-shown', window.scrollY > 480);
    }, { passive: true });

    toTop.addEventListener('click', function () {
      window.scrollTo({ top: 0, behavior: 'smooth' });
    });
  }
})();
