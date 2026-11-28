package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/middleware"
)

// APIVisit 前端 JS 信标：只有真正跑了 JS 的浏览器才会调用这个接口。
//
// 校验流程：
//  1. 取页面渲染时下发的 nonce（表单一字段 / 前端变量）
//  2. 校验 nonce 存在、未过期、且与当前请求 IP 匹配
//  3. 通过后消费掉 nonce（一次性，防重放）并记录访客
//
// 这样即使有人直接 POST /api/visit 刷数，没有有效 nonce 也不会生效。
func (h *Handler) APIVisit() gin.HandlerFunc {
	return func(c *gin.Context) {
		nonce := strings.TrimSpace(c.PostForm("nonce"))
		if nonce == "" {
			c.JSON(http.StatusOK, gin.H{"code": 0})
			return
		}
		ip := strings.TrimSpace(c.GetHeader("CF-Connecting-IP"))
		if ip == "" {
			ip = c.ClientIP()
		}
		if middleware.ConsumeVisitNonce(nonce, ip) {
			middleware.RecordVisit(h.DB, ip)
		}
		// 无论成功失败都回 200，避免暴露校验细节给探测器
		c.JSON(http.StatusOK, gin.H{"code": 0})
	}
}
