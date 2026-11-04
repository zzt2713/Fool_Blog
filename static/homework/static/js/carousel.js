/* ==========================================================================
   个人作品集 —— 首页轮播图
   功能：自动播放 / 左右箭头 / 圆点切换 / 悬停暂停 / 键盘方向键 / 触摸滑动
   ========================================================================== */
(function () {
  'use strict';

  var carousel = document.querySelector('.carousel');
  if (!carousel) return;

  var slides = Array.prototype.slice.call(carousel.querySelectorAll('.carousel__slide'));
  var dots = Array.prototype.slice.call(carousel.querySelectorAll('.carousel__dot'));
  var prevBtn = carousel.querySelector('.carousel__arrow--prev');
  var nextBtn = carousel.querySelector('.carousel__arrow--next');
  var progress = carousel.querySelector('.carousel__progress');

  if (slides.length === 0) return;

  var current = 0;
  var INTERVAL = 5000;          // 自动播放间隔，与 CSS 进度条动画时长一致
  var timer = null;
  var isPaused = false;

  /* ------------------------------------------------------------------------
    切换：把第 index 屏设为激活
     ------------------------------------------------------------------------ */
  function goTo(index) {
    if (index === current) return;

    /* 支持负数和小标从末尾绕回，实现无限循环 */
    current = (index + slides.length) % slides.length;

    slides.forEach(function (slide, i) {
      slide.classList.toggle('is-active', i === current);
    });

    dots.forEach(function (dot, i) {
      dot.classList.toggle('is-active', i === current);
      dot.setAttribute('aria-selected', String(i === current));
    });

    restartProgress();
  }

  function next() {
    goTo(current + 1);
  }

  function prev() {
    goTo(current - 1);
  }

  /* ------------------------------------------------------------------------
    自动播放
     ------------------------------------------------------------------------ */
  function play() {
    stop();
    if (isPaused) return;
    timer = setInterval(next, INTERVAL);
  }

  function stop() {
    if (timer !== null) {
      clearInterval(timer);
      timer = null;
    }
  }

  /* ------------------------------------------------------------------------
    底部进度条：每次切换都重启动画
    先把动画类摘掉、强制重排、再加回去，浏览器才会重新播放
     ------------------------------------------------------------------------ */
  function restartProgress() {
    if (!progress) return;

    progress.classList.remove('is-running');
    /* 读取 offsetWidth 触发重排，这是让 CSS 动画重置的常用手法 */
    void progress.offsetWidth;

    if (!isPaused) {
      progress.classList.add('is-running');
    }
  }

  /* ------------------------------------------------------------------------
    事件绑定
     ------------------------------------------------------------------------ */
  if (nextBtn) {
    nextBtn.addEventListener('click', function () {
      next();
      play();          // 手动切换后重新计时，避免刚点完就自动跳
    });
  }

  if (prevBtn) {
    prevBtn.addEventListener('click', function () {
      prev();
      play();
    });
  }

  dots.forEach(function (dot, i) {
    dot.addEventListener('click', function () {
      goTo(i);
      play();
    });
  });

  /* 鼠标移入暂停，移出继续 */
  carousel.addEventListener('mouseenter', function () {
    isPaused = true;
    stop();
    if (progress) progress.classList.remove('is-running');
  });

  carousel.addEventListener('mouseleave', function () {
    isPaused = false;
    play();
    restartProgress();
  });

  /* 键盘左右方向键：焦点在轮播区域内时生效 */
  carousel.setAttribute('tabindex', '0');
  carousel.addEventListener('keydown', function (e) {
    if (e.key === 'ArrowLeft') {
      e.preventDefault();
      prev();
      play();
    } else if (e.key === 'ArrowRight') {
      e.preventDefault();
      next();
      play();
    }
  });

  /* 触摸滑动：手机上左右划动切屏 */
  var touchStartX = 0;
  var touchStartY = 0;

  carousel.addEventListener('touchstart', function (e) {
    touchStartX = e.touches[0].clientX;
    touchStartY = e.touches[0].clientY;
  }, { passive: true });

  carousel.addEventListener('touchend', function (e) {
    var dx = e.changedTouches[0].clientX - touchStartX;
    var dy = e.changedTouches[0].clientY - touchStartY;

    /* 横向位移必须明显大于纵向，才判定为切换而不是页面滚动 */
    if (Math.abs(dx) < 50 || Math.abs(dx) <= Math.abs(dy)) return;

    if (dx < 0) {
      next();
    } else {
      prev();
    }
    play();
  }, { passive: true });

  /* 标签页切到后台时暂停，回来继续，避免离开时白跑定时器 */
  document.addEventListener('visibilitychange', function () {
    if (document.hidden) {
      stop();
    } else if (!isPaused) {
      play();
      restartProgress();
    }
  });

  /* ------------------------------------------------------------------------
    初始化
     ------------------------------------------------------------------------ */
  goTo(0);
  slides[0].classList.add('is-active');
  dots[0].classList.add('is-active');
  restartProgress();
  play();
})();
