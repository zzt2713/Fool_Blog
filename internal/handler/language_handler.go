package handler

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/i18n"
)

// SetLanguage 写入语言 cookie。
//
// 两种用法：
//   - GET /api/language?lang=zh-TW&next=/archive  —— 302 跳回 next（或来源页）
//   - POST /api/language  (lang=zh-TW, next=...)  —— 同上，走 CSRF 校验
//
// next 只接受站内相对路径，避免开放重定向。
func (h *Handler) SetLanguage() gin.HandlerFunc {
	return func(c *gin.Context) {
		lang := i18n.Normalize(c.Query("lang"))
		if c.Request.Method == http.MethodPost {
			if v := c.PostForm("lang"); v != "" {
				lang = i18n.Normalize(v)
			}
		}

		c.SetSameSite(http.SameSiteLaxMode)
		// 一年有效；HttpOnly 关掉的理由：前端切语言后想立即读当前值可不刷新就重排文案，
		// 且这个 cookie 不含任何凭证，泄露无风险。
		c.SetCookie(i18n.CookieName, lang, 365*24*3600, "/", "", c.Request.TLS != nil, false)

		next := c.Query("next")
		if c.Request.Method == http.MethodPost {
			if v := c.PostForm("next"); v != "" {
				next = v
			}
		}
		if next == "" {
			next = refererPath(c)
		}
		if next == "" {
			next = "/"
		}

		// 只接受站内路径：必须以单个 / 开头，且不能是 //evil.com 这种协议相对地址
		if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
			next = "/"
		}
		if next == "/api/language" {
			next = "/"
		}
		c.Redirect(http.StatusFound, next)
	}
}

// refererPath 从 Referer 里取出同站路径部分，取不到返回空。
func refererPath(c *gin.Context) string {
	ref := c.GetHeader("Referer")
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil || u.Host == "" {
		return ""
	}
	if u.Host != c.Request.Host {
		return ""
	}
	p := u.RequestURI()
	if p == "" {
		p = "/"
	}
	return p
}
