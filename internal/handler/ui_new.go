package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// UINewMiddleware 标记本次请求走「02 现代蓝调」新版前台模板（_new 平行路由）。
// 只影响模板选择，不影响任何数据查询、缓存键与统计逻辑。
func UINewMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("ui_new", true)
		c.Next()
	}
}

// renderPage 是前台页面渲染的统一出口：
//   - 原路由（无 ui_new 标记）：渲染原模板名（home / article ...），行为完全不变；
//   - _new 路由（有 ui_new 标记）：渲染对应的 new_<name> 模板，并注入 IsUINew=true。
func renderPage(c *gin.Context, name string, code int, data gin.H) {
	if data == nil {
		data = gin.H{}
	}
	if c.GetBool("ui_new") {
		data["IsUINew"] = true
		// 文章列表页的 BasePath 指回 _new 对应路径，保证筛选/分页不跳出 _new 版本
		switch name {
		case "posts":
			if ai, ok := data["IsAI"].(bool); ok && ai {
				data["BasePath"] = "/ai_new"
			} else {
				data["BasePath"] = "/posts_new"
			}
		}
		name = "new_" + name
	}
	c.HTML(code, name, data)
}

// 各 Handler 原调用便捷包装（保持与原 c.HTML(http.StatusOK, ...) 参数一致）
func renderFront(c *gin.Context, name string, data gin.H) {
	renderPage(c, name, http.StatusOK, data)
}

// isUINewRequest 判断当前请求是否来自 _new 版本页面（含表单提交回跳）
func isUINewRequest(c *gin.Context) bool {
	if c.GetBool("ui_new") {
		return true
	}
	ref := c.GetHeader("Referer")
	return ref != "" && (containsPathToken(ref, "/article_new/") ||
		containsPathToken(ref, "/me_new") ||
		containsPathToken(ref, "/guestbook_new") ||
		containsPathToken(ref, "/_new"))
}

func containsPathToken(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
