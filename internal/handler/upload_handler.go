package handler

import (
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/util"
)

// UploadArticleImage 富文本/编辑器图片上传
func (h *Handler) UploadArticleImage() gin.HandlerFunc {
	return func(c *gin.Context) {
		file, err := c.FormFile("file")
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 400, "msg": "缺少 file"})
			return
		}
		max := int64(h.Cfg.Upload.MaxSizeMB) * 1024 * 1024
		url, err := util.SaveUploadedImage(file, h.Cfg.Upload.ArticleDir, max, false)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 400, "msg": err.Error()})
			return
		}
		// 新图上传后立即让相册缓存失效，否则要等 5 分钟才在相册里看到
		invalidateAlbumCache()
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"url": url}})
	}
}

// invalidateAlbumCache 清空相册扫描缓存，下次访问重新扫描目录。
func invalidateAlbumCache() {
	albumCacheMu.Lock()
	albumCacheAt = time.Time{}
	albumCacheYears = nil
	albumCacheMu.Unlock()
}

// UploadCover 上传封面
func (h *Handler) UploadCover() gin.HandlerFunc {
	return func(c *gin.Context) {
		file, err := c.FormFile("file")
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 400, "msg": "缺少 file"})
			return
		}
		max := int64(h.Cfg.Upload.MaxSizeMB) * 1024 * 1024
		// 封面要缩略图：首页 Hero 和列表只用得到小图
		url, err := util.SaveUploadedImage(file, h.Cfg.Upload.CoverDir, max, true)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 400, "msg": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"url": url}})
	}
}

func mkdirAll(p string) error {
	return os.MkdirAll(p, 0o755)
}
