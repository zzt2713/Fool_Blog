package middleware

import (
	"github.com/gin-gonic/gin"
)

// SecurityHeaders 给所有响应加上基础安全头。
//
// 为什么需要：
//   - X-Frame-Options / CSP frame-ancestors：不加的话任何网站都能用 iframe 嵌本站，
//     叠一层透明遮罩就能诱导用户点「删除文章」「退出登录」——点击劫持。
//   - X-Content-Type-Options: nosniff：不加时旧版 IE/部分浏览器会嗅探文件内容，
//     把用户上传的图片按 HTML/JS 解析执行，等于把上传口变成 XSS 入口。
//   - Referrer-Policy：不加会把完整 URL（含查询参数）带给跳转目标站。
//   - HSTS：强制后续请求走 HTTPS，防降级攻击。已在 Cloudflare 层启用也行，
//     源站再加一个不冲突（重复值浏览器取最严格的）。
//
// CSP 采用 Report-Only：先只上报不拦截，避免一刀切打断现有内联脚本。
// 站点大量使用内联 <script>（模板里的初始化脚本、JSON-LD），
// 直接上强制 CSP 需要先给这些脚本加 nonce，属于另一个改动量级。
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		// 禁止被 iframe 嵌入（点击劫持）
		h.Set("X-Frame-Options", "SAMEORIGIN")
		// 禁止 MIME 嗅探
		h.Set("X-Content-Type-Options", "nosniff")
		// 跨站跳转只带域名，不带路径和查询串
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		// 关闭不需要的浏览器能力
		h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=(), payment=(), usb=()")
		// 只允许同源加载资源；内联脚本/样式暂不限制（Report-Only 只上报）
		h.Set("Content-Security-Policy-Report-Only",
			"default-src 'self'; "+
				"img-src 'self' data: https:; "+
				"script-src 'self' 'unsafe-inline' 'unsafe-eval' https:; "+
				"style-src 'self' 'unsafe-inline' https:; "+
				"font-src 'self' data: https:; "+
				"connect-src 'self' https:; "+
				"frame-ancestors 'self'")

		// HSTS 只在 HTTPS 请求上设：通过 http 访问时设置无效，且可能污染测试环境。
		// 生产环境由 nginx 透传 X-Forwarded-Proto。
		if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	}
}
