package middleware

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// CSRFGuard 通过 Origin / Referer 校验拦截跨站写请求。
//
// 与 session cookie 的 SameSite=Lax 互补：SameSite 挡不住所有浏览器与
// 场景（老浏览器、同站子域），这里再校验一次请求来源是否属于本站。
//
// 放行规则（按顺序）：
//  1. 安全方法（GET/HEAD/OPTIONS）直接放行 —— 本站 GET 均为只读
//  2. 无 Origin 且无 Referer —— 放行（curl、脚本、部分客户端不发这些头；
//     浏览器发起的跨站请求必然会带 Origin，所以这条不会削弱防护）
//  3. Origin/Referer 的 host 与请求 Host 一致，或在白名单内 —— 放行
//  4. 其余一律 403
func CSRFGuard(allowedHosts []string) gin.HandlerFunc {
	allow := make(map[string]bool, len(allowedHosts))
	for _, h := range allowedHosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			allow[h] = true
		}
	}

	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}

		source := c.GetHeader("Origin")
		if source == "" {
			source = c.GetHeader("Referer")
		}
		if source == "" {
			// 无来源信息：非浏览器客户端，放行（浏览器跨站请求必带 Origin）
			c.Next()
			return
		}

		u, err := url.Parse(source)
		if err != nil || u.Host == "" {
			log.Printf("[CSRF] 来源无法解析 method=%s path=%s origin=%q", c.Request.Method, c.Request.URL.Path, source)
			c.AbortWithStatus(http.StatusForbidden)
			return
		}

		originHost := normalizeHost(u.Host)
		requestHost := normalizeHost(c.Request.Host)

		if originHost == requestHost || allow[originHost] {
			c.Next()
			return
		}

		log.Printf("[CSRF] 已拦截跨站写请求 method=%s path=%s origin=%s host=%s",
			c.Request.Method, c.Request.URL.Path, originHost, requestHost)
		c.AbortWithStatus(http.StatusForbidden)
	}
}

// normalizeHost 去掉端口并转小写，便于比较。
// IPv6 的 Host 形如 [::1]:8080，需要特殊处理。
func normalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return strings.Trim(h, "[]")
}
