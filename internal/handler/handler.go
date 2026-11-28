package handler

import (
	"sync"
	"time"

	"gorm.io/gorm"

	"fool_blog_go/internal/config"
	"fool_blog_go/internal/model"
)

type Handler struct {
	DB  *gorm.DB
	Cfg *config.Config

	siteCache     *timeCache
	viewsCache    *timeCache
	yVisitorCache *timeCache
	contentCache  *renderedCache
	viewLimiter   *viewLimiter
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
		DB:            db,
		Cfg:           cfg,
		siteCache:     newTimeCache(5 * time.Minute),
		viewsCache:    newTimeCache(1 * time.Minute),
		yVisitorCache: newTimeCache(1 * time.Minute),
		contentCache:  newRenderedCache(),
		viewLimiter:   newViewLimiter(),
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
