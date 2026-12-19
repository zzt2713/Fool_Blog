package middleware

import (
	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/i18n"
)

// ContextKeyLang 是语言代码在 gin context 里的键。
const ContextKeyLang = "lang"

// Lang 解析请求语言（cookie → Accept-Language → 默认），并挂到 context。
//
// 只解析不改写 cookie：切换由 /api/language 或表单提交写入。
// 放在 LoadCurrentUser 之前，后面的模板渲染才能在 viewData 里取到。
func Lang() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set(ContextKeyLang, i18n.LangFromRequest(c.Request))
		c.Next()
	}
}

// CurrentLang 优先取中间件写入的值，没经过中间件时也可靠地算出默认语言。
func CurrentLang(c *gin.Context) string {
	if v, ok := c.Get(ContextKeyLang); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return i18n.LangFromRequest(c.Request)
}
