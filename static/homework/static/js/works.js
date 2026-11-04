/* ==========================================================================
   个人作品集 —— 作品列表页
   功能：分类筛选 + 关键词搜索 + 结果计数 + 空状态提示
   ========================================================================== */
(function () {
  'use strict';

  var grid = document.querySelector('[data-grid]');
  if (!grid) return;

  var cards = Array.prototype.slice.call(grid.querySelectorAll('.work'));
  var tabs = Array.prototype.slice.call(document.querySelectorAll('.filter-tab'));
  var searchInput = document.getElementById('work-search');
  var resultCount = document.querySelector('[data-result-count]');
  var emptyState = document.querySelector('.empty-state');

  /* 当前筛选条件 */
  var activeCategory = 'all';
  var keyword = '';

  /* ------------------------------------------------------------------------
    筛选逻辑
    每张卡片用 data-category 存分类，用 data-keywords 存额外的搜索关键词
     ------------------------------------------------------------------------ */
  function applyFilter() {
    var visible = 0;

    cards.forEach(function (card) {
      var category = card.getAttribute('data-category') || '';
      var title = (card.querySelector('.work__title') || {}).textContent || '';
      var desc = (card.querySelector('.work__desc') || {}).textContent || '';
      var tags = Array.prototype.map.call(
        card.querySelectorAll('.work__tag'),
        function (el) { return el.textContent; }
      ).join(' ');
      var extra = card.getAttribute('data-keywords') || '';

      /* 分类条件 */
      var matchCategory = activeCategory === 'all' || category === activeCategory;

      /* 关键词条件：在标题、描述、标签、额外关键词里找 */
      var haystack = (title + ' ' + desc + ' ' + tags + ' ' + extra).toLowerCase();
      var matchKeyword = keyword === '' || haystack.indexOf(keyword) !== -1;

      var show = matchCategory && matchKeyword;
      card.classList.toggle('is-hidden', !show);

      if (show) visible++;
    });

    /* 更新计数 */
    if (resultCount) {
      resultCount.textContent = visible;
    }

    /* 一条都没有时显示空状态 */
    if (emptyState) {
      emptyState.classList.toggle('is-shown', visible === 0);
    }
  }

  /* ------------------------------------------------------------------------
    切换分类（单独抽出来，方便二级导航调用）
     ------------------------------------------------------------------------ */
  function setCategory(category) {
    activeCategory = category || 'all';

    tabs.forEach(function (tab) {
      tab.classList.toggle('is-active', tab.getAttribute('data-category') === activeCategory);
    });

    applyFilter();
  }

  /* ------------------------------------------------------------------------
    分类按钮
     ------------------------------------------------------------------------ */
  tabs.forEach(function (tab) {
    tab.addEventListener('click', function () {
      setCategory(tab.getAttribute('data-category') || 'all');
    });
  });

  /* ------------------------------------------------------------------------
    二级导航里的作品分类：点「网页设计」直接切到对应分类
     ------------------------------------------------------------------------ */
  var subLinks = document.querySelectorAll('.subnav__link[data-jump]');
  Array.prototype.forEach.call(subLinks, function (link) {
    link.addEventListener('click', function () {
      /* 先清空搜索词，避免旧关键词把刚切好的分类挡住 */
      if (searchInput) {
        searchInput.value = '';
        keyword = '';
      }
      setCategory(link.getAttribute('data-jump'));
    });
  });

  /* ------------------------------------------------------------------------
    搜索框：输入即筛选，不用按回车
     ------------------------------------------------------------------------ */
  if (searchInput) {
    searchInput.addEventListener('input', function () {
      keyword = searchInput.value.trim().toLowerCase();
      applyFilter();
    });
  }

  /* 首次进入先跑一次，保证计数正确 */
  applyFilter();
})();
