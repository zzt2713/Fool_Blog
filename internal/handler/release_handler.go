package handler

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
)

// AdminReleases 更新公告管理页（列表 + 新建表单）。
func (h *Handler) AdminReleases() gin.HandlerFunc {
	return func(c *gin.Context) {
		var releases []model.ReleaseNote
		if err := h.DB.Order("created_at DESC, id DESC").Find(&releases).Error; err != nil {
			log.Printf("[AdminReleases] 查询更新公告失败: %v", err)
			c.String(http.StatusInternalServerError, "查询更新公告失败")
			return
		}
		// 编辑模式：?edit=ID
		var editing *model.ReleaseNote
		if idStr := c.Query("edit"); idStr != "" {
			id, err := strconv.ParseUint(idStr, 10, 64)
			if err != nil || id == 0 {
				c.String(http.StatusBadRequest, "无效的更新公告 ID")
				return
			}
			var r model.ReleaseNote
			if err := h.DB.First(&r, id).Error; err == nil {
				editing = &r
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				log.Printf("[AdminReleases] 查询更新公告失败 id=%s: %v", idStr, err)
				c.String(http.StatusInternalServerError, "查询更新公告失败")
				return
			}
		}
		c.HTML(http.StatusOK, "admin_releases", h.adminView(c, gin.H{
			"Title":    "更新公告",
			"Releases": releases,
			"Editing":  editing,
		}))
	}
}

// AdminReleaseCreate 发布一条更新公告。
func (h *Handler) AdminReleaseCreate() gin.HandlerFunc {
	return func(c *gin.Context) {
		title := strings.TrimSpace(c.PostForm("title"))
		author := releaseAuthor(c, c.PostForm("author"))
		contentMD := c.PostForm("content_md")
		if title == "" {
			c.String(http.StatusBadRequest, "标题不能为空")
			return
		}
		htmlStr, err := service.RenderMarkdown(contentMD)
		if err != nil {
			log.Printf("[AdminReleaseCreate] 渲染更新公告内容失败: %v", err)
			c.String(http.StatusInternalServerError, "渲染更新公告内容失败")
			return
		}
		now := time.Now()
		r := &model.ReleaseNote{
			Title:       title,
			Author:      author,
			ContentMD:   contentMD,
			ContentHTML: htmlStr,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := h.DB.Create(r).Error; err != nil {
			log.Printf("[AdminReleaseCreate] 创建更新公告失败: %v", err)
			c.String(http.StatusInternalServerError, "发布更新公告失败")
			return
		}
		h.logOp(c, "release", "create", "release", strconv.Itoa(int(r.ID)), "发布更新公告: "+title)
		c.Redirect(http.StatusFound, "/admin/releases")
	}
}

// AdminReleaseUpdate 编辑一条更新公告。
func (h *Handler) AdminReleaseUpdate() gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := releaseIDParam(c)
		if !ok {
			return
		}
		title := strings.TrimSpace(c.PostForm("title"))
		author := releaseAuthor(c, c.PostForm("author"))
		contentMD := c.PostForm("content_md")
		if title == "" {
			c.String(http.StatusBadRequest, "标题不能为空")
			return
		}
		htmlStr, err := service.RenderMarkdown(contentMD)
		if err != nil {
			log.Printf("[AdminReleaseUpdate] 渲染更新公告内容失败 id=%d: %v", id, err)
			c.String(http.StatusInternalServerError, "渲染更新公告内容失败")
			return
		}
		res := h.DB.Model(&model.ReleaseNote{}).Where("id = ?", id).Updates(map[string]any{
			"title":        title,
			"author":       author,
			"content_md":   contentMD,
			"content_html": htmlStr,
			"updated_at":   time.Now(),
		})
		if res.Error != nil {
			log.Printf("[AdminReleaseUpdate] 更新更新公告失败 id=%d: %v", id, res.Error)
			c.String(http.StatusInternalServerError, "保存更新公告失败")
			return
		}
		if res.RowsAffected == 0 {
			var count int64
			if err := h.DB.Model(&model.ReleaseNote{}).Where("id = ?", id).Count(&count).Error; err != nil {
				log.Printf("[AdminReleaseUpdate] 查询更新公告失败 id=%d: %v", id, err)
				c.String(http.StatusInternalServerError, "保存更新公告失败")
				return
			}
			if count == 0 {
				c.String(http.StatusNotFound, "更新公告不存在")
				return
			}
		}
		h.logOp(c, "release", "update", "release", strconv.FormatUint(id, 10), "编辑更新公告: "+title)
		c.Redirect(http.StatusFound, "/admin/releases")
	}
}

func releaseAuthor(c *gin.Context, submitted string) string {
	if author := strings.TrimSpace(submitted); author != "" {
		return author
	}
	u := middleware.CurrentUser(c)
	if u == nil {
		return ""
	}
	if nickname := strings.TrimSpace(u.Nickname); nickname != "" {
		return nickname
	}
	return strings.TrimSpace(u.Username)
}

// AdminReleaseDelete 删除一条更新公告。
func (h *Handler) AdminReleaseDelete() gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := releaseIDParam(c)
		if !ok {
			return
		}
		res := h.DB.Delete(&model.ReleaseNote{}, id)
		if res.Error != nil {
			log.Printf("[AdminReleaseDelete] 删除更新公告失败 id=%d: %v", id, res.Error)
			c.String(http.StatusInternalServerError, "删除更新公告失败")
			return
		}
		if res.RowsAffected == 0 {
			c.String(http.StatusNotFound, "更新公告不存在")
			return
		}
		h.logOp(c, "release", "delete", "release", strconv.FormatUint(id, 10), "删除更新公告")
		c.Redirect(http.StatusFound, "/admin/releases")
	}
}

func releaseIDParam(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.String(http.StatusBadRequest, "无效的更新公告 ID")
		return 0, false
	}
	return id, true
}
