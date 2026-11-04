package handler

import (
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"fool_blog_go/internal/config"
	"fool_blog_go/internal/model"
)

// isNewRoute 判断当前请求命中的是 *_new 路由（由 gin 注册的路由模式决定，
// 不受路径参数内容影响，例如 /article/foo_new 仍属旧版路由）。
func isNewRoute(c *gin.Context) bool {
	return strings.Contains(c.FullPath(), "_new")
}

// pageTpl 按路由选择模板：*_new 路由渲染 base+"_new"，否则渲染旧版 base。
func pageTpl(c *gin.Context, base string) string {
	if isNewRoute(c) {
		return base + "_new"
	}
	return base
}

// pagePath 与 pageTpl 对应的站内跳转路径。
func pagePath(c *gin.Context, base string) string {
	if isNewRoute(c) {
		return base + "_new"
	}
	return base
}

// homePath 首页落点：新版页面回 /（站点入口），旧版回 /home。
func homePath(c *gin.Context) string {
	if isNewRoute(c) {
		return "/"
	}
	return "/home"
}


type Handler struct {
	DB  *gorm.DB
	Cfg *config.Config

	siteCache    *timeCache
	viewsCache   *timeCache
	contentCache *renderedCache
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

func New(db *gorm.DB, cfg *config.Config) *Handler {
	return &Handler{
		DB:  db,
		Cfg: cfg,
		siteCache:    newTimeCache(5 * time.Minute),
		viewsCache:   newTimeCache(1 * time.Minute),
		contentCache: newRenderedCache(),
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
