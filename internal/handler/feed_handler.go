package handler

import (
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/model"
)

const xmlDecl = template.HTML(`<?xml version="1.0" encoding="UTF-8"?>`)

// siteHost 返回站点完整根地址（含协议），用于 RSS/sitemap 中的绝对链接
func (h *Handler) siteHost() string {
	host := strings.TrimSpace(h.Cfg.App.Domain)
	if host == "" {
		host = "localhost"
	}
	if strings.HasPrefix(host, "http://") || strings.HasPrefix(host, "https://") {
		return strings.TrimRight(host, "/")
	}
	return "http://" + strings.TrimRight(host, "/")
}

// Robots robots.txt：允许收录全站，但把后台、登录态接口和搜索结果挡在外面。
func (h *Handler) Robots() gin.HandlerFunc {
	return func(c *gin.Context) {
		host := h.siteHost()
		c.Header("Content-Type", "text/plain; charset=utf-8")
		c.String(http.StatusOK, `User-agent: *
Allow: /
Disallow: /admin
Disallow: /api/
Disallow: /login
Disallow: /register
Disallow: /logout
Disallow: /search
Disallow: /album_thumb/
Disallow: /uploads/origin/

Sitemap: %s/sitemap.xml
`, host)
	}
}

// RSS RSS 2.0 订阅源（最近 30 篇已发布文章）
func (h *Handler) RSS() gin.HandlerFunc {
	return func(c *gin.Context) {
		var articles []model.Article
		h.DB.Select("id", "title", "slug", "summary", "display_time").
			Where("status = ?", model.ArticleStatusPublished).
			Order("display_time DESC").Limit(30).Find(&articles)
		site := h.loadSite()
		c.Header("Content-Type", "application/rss+xml; charset=utf-8")
		c.HTML(http.StatusOK, "rss", gin.H{
			"XmlDecl":  xmlDecl,
			"Site":     site,
			"Host":     h.siteHost(),
			"Articles": articles,
			"BuildAt":  time.Now().Format(time.RFC1123Z),
		})
	}
}

// Sitemap 站点地图
func (h *Handler) Sitemap() gin.HandlerFunc {
	return func(c *gin.Context) {
		var articles []model.Article
		h.DB.Select("id", "slug", "updated_at").
			Where("status = ?", model.ArticleStatusPublished).
			Order("display_time DESC").Find(&articles)
		site := h.loadSite()
		c.Header("Content-Type", "application/xml; charset=utf-8")
		c.HTML(http.StatusOK, "sitemap", gin.H{
			"XmlDecl":  xmlDecl,
			"Site":     site,
			"Host":     h.siteHost(),
			"Articles": articles,
			"BuildAt":  time.Now().Format("2006-01-02"),
		})
	}
}
