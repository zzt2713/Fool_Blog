package handler

import (
	"sync"
	"time"

	"gorm.io/gorm"

	"fool_blog_go/internal/config"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
)

// 热门：按「近 hotArticleDays 天的浏览量增量」排名，取前 hotArticleCount 篇。
// 增量 = view_count - view_count_snapshot，快照由每日任务维护。
// 不加时间过滤：老文章本周突然火了也应该上榜，这才是「热门」的直觉。
const (
	hotArticleCount = 5
	hotArticleDays  = 7
)

// articleCardCols 列表查询的列清单，刻意排除 content_md / content_html 两个 longtext：
// 列表卡片只展示标题、摘要、封面和计数，把正文也查出来纯属浪费 IO 和内存。
// 带 articles. 前缀，是因为收藏列表 / 标签列表的查询带了 JOIN，列名要避免歧义。
// 需要正文的场景（详情页、搜索页的字数统计）单独在查询里补 content_md。
const articleCardCols = "articles.id, articles.title, articles.slug, articles.summary, articles.cover, articles.cover_pos, " +
	"articles.is_top, articles.is_recommended, articles.is_ai, articles.pin_bottom, articles.pin_hidden, " +
	"articles.view_count, articles.like_count, articles.comment_count, articles.author_id, " +
	"articles.created_at, articles.published_at, articles.display_time"

type Handler struct {
	DB  *gorm.DB
	Cfg *config.Config

	siteCache     *timeCache
	viewsCache    *timeCache
	yVisitorCache *timeCache
	contentCache  *renderedCache
	viewLimiter   *viewLimiter
	hotCache      *timeCache
	// relatedCache 缓存「文章ID → 相关文章列表」，10 分钟过期。
	// 相关推荐是文章页最贵的查询（JOIN + DISTINCT + 排序），且结果很少变。
	relatedCache *timeCache
	// indexCache 缓存首页列表数据（按页码），30 秒过期。
	// 首页要跑 8~10 条 SQL，是源站最慢的页面。缓存里只存与登录态无关的字段。
	indexCache *timeCache
}

type timeCache struct {
	mu      sync.RWMutex
	value   interface{}
	expires time.Time
}

func newTimeCache(ttl time.Duration) *timeCache {
	return &timeCache{expires: time.Now().Add(-time.Second)}
}

func (c *timeCache) Get() (interface{}, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if time.Now().Before(c.expires) {
		return c.value, true
	}
	return nil, false
}

func (c *timeCache) Set(v interface{}, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.value = v
	c.expires = time.Now().Add(ttl)
}

// Invalidate 立即让缓存过期，用于后台改动文章后首页马上生效。
func (c *timeCache) Invalidate() {
	c.mu.Lock()
	c.expires = time.Time{}
	c.mu.Unlock()
}

func New(db *gorm.DB, cfg *config.Config) *Handler {
	return &Handler{
		DB:            db,
		Cfg:           cfg,
		siteCache:     newTimeCache(5 * time.Minute),
		viewsCache:    newTimeCache(1 * time.Minute),
		yVisitorCache: newTimeCache(1 * time.Minute),
		contentCache:  newRenderedCache(),
		viewLimiter:   newViewLimiter(),
		hotCache:      newTimeCache(5 * time.Minute),
		relatedCache:  newTimeCache(10 * time.Minute),
		indexCache:    newTimeCache(30 * time.Second),
	}
}

// hotArticleIDs 返回近 hotArticleDays 天浏览量增量最高的前 hotArticleCount 篇文章 ID。
// 增量来自 (view_count - view_count_snapshot)，快照由 UpdateViewSnapshots 每日刷新。
// 结果缓存 5 分钟，避免每个页面请求都排序全表。
//
// 快照还没攒满 7 天时（新部署），增量基本等于累计浏览量，
// 效果退化成「全站浏览量前 N」——可以接受，跑满一周后自动变准。
func (h *Handler) hotArticleIDs() map[uint]bool {
	if v, ok := h.hotCache.Get(); ok {
		return v.(map[uint]bool)
	}
	var ids []uint
	// 显式排除软删除：回收站文章的 view_count 是删除前的残留值，
	// 而快照只给 status=1 的文章写过（所以它们是 0），差值虚高会污染排名。
	// 不过滤 AI：热门由浏览量自然产生，AI 文章流量高就该上榜。
	h.DB.Model(&model.Article{}).
		Where("status = ? AND deleted_at IS NULL", model.ArticleStatusPublished).
		// 增量 = 当前 - 快照；快照为 0（从未刷新）时等于累计值
		Where("(view_count - view_count_snapshot) > 0").
		Order("(view_count - view_count_snapshot) DESC, view_count DESC, id DESC").
		Limit(hotArticleCount).
		Pluck("id", &ids)

	set := make(map[uint]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	h.hotCache.Set(set, 5*time.Minute)

	// 新上榜的文章给作者发经验。热门每 5 分钟重算一次，
	// 用 ExpLog 去重：同一篇文章 ExpHotDedupeDays 天内只发一次，否则会反复领。
	if len(ids) > 0 {
		go h.grantHotExp(ids)
	}
	return set
}

// grantHotExp 给新上榜热门文章的作者发经验，按文章 ID 在去重周期内只发一次。
func (h *Handler) grantHotExp(ids []uint) {
	since := time.Now().AddDate(0, 0, -service.HotExpDedupeDays)
	var articles []model.Article
	h.DB.Select("id", "author_id").Where("id IN ?", ids).Find(&articles)

	for _, a := range articles {
		if a.AuthorID == 0 {
			continue
		}
		var cnt int64
		h.DB.Model(&model.ExpLog{}).
			Where("source = ? AND article_id = ? AND created_at >= ?", "article_hot", a.ID, since).
			Count(&cnt)
		if cnt > 0 {
			continue // 去重周期内已经发过
		}
		service.GrantExp(h.DB, a.AuthorID, service.ExpArticleHot, "article_hot", a.ID)
	}
}

func (h *Handler) loadSite() model.SiteSetting {
	if v, ok := h.siteCache.Get(); ok {
		return v.(model.SiteSetting)
	}
	var s model.SiteSetting
	h.DB.First(&s)
	h.siteCache.Set(s, 5*time.Minute)
	return s
}
