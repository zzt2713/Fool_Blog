package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// BodyLimit 限制请求体大小，避免恶意大请求在解析表单/JSON 前占满内存或临时磁盘。
// 上传接口使用 uploadLimit，其余接口使用 defaultLimit。
func BodyLimit(defaultLimit, uploadLimit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := defaultLimit
		if isUploadRequest(c.Request.URL.Path) {
			limit = uploadLimit
		}
		if c.Request.ContentLength > limit {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"code": 413, "msg": "请求体过大"})
			return
		}
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		}
		c.Next()
	}
}

func isUploadRequest(path string) bool {
	return strings.HasPrefix(path, "/admin/upload/") ||
		path == "/admin/articles/import" ||
		path == "/me/avatar" ||
		path == "/me/avatar/random"
}
