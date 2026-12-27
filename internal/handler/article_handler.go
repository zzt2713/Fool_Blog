package handler

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
)

var (
	mdImageRe   = regexp.MustCompile(`!\[[^\]]*\]\(([^)\s]+)`)
	htmlImageRe = regexp.MustCompile(`<img[^>]+src=["']([^"']+)["']`)
)

// firstImage 从 Markdown/HTML 内容提取第一张图片地址
func firstImage(content string) string {
	if m := mdImageRe.FindStringSubmatch(content); m != nil {
		return m[1]
	}
	if m := htmlImageRe.FindStringSubmatch(content); m != nil {
		return m[1]
	}
	return ""
}

// AdminArticles 后台文章列表
func (h *Handler) AdminArticles() gin.HandlerFunc {
	return func(c *gin.Context) {
		q := strings.TrimSpace(c.Query("q"))
		statusStr := c.Query("status")
		trash := c.Query("trash") == "1"
		sortBy := c.DefaultQuery("sort", "new")
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		// 排序白名单，避免把用户输入拼进 ORDER BY
		order := "is_top DESC, created_at DESC"
		switch sortBy {
		case "old":
			order = "is_top DESC, created_at ASC"
		case "views":
			order = "view_count DESC, created_at DESC"
		case "comments":
			order = "comment_count DESC, created_at DESC"
		case "likes":
			order = "like_count DESC, created_at DESC"
		case "updated":
			order = "updated_at DESC"
		}

		countDB := h.DB.Model(&model.Article{})
		listDB := h.DB.Preload("Author").Preload("Tags").Order(order)
		if trash {
			countDB = h.DB.Unscoped().Model(&model.Article{}).Where("deleted_at IS NOT NULL")
			listDB = h.DB.Unscoped().Preload("Author").Preload("Tags").Where("deleted_at IS NOT NULL").Order("deleted_at DESC")
		}
		if q != "" {
			like := "%" + q + "%"
			countDB = countDB.Where("title LIKE ? OR summary LIKE ?", like, like)
			listDB = listDB.Where("title LIKE ? OR summary LIKE ?", like, like)
		}
		if statusStr != "" {
			countDB = countDB.Where("status = ?", statusStr)
			listDB = listDB.Where("status = ?", statusStr)
		}
		// 来源筛选：按 is_ai 标记，而不是按作者，AI 账号发的普通文章算「用户发布」
		authorFilter := c.DefaultQuery("author", "")
		switch authorFilter {
		case "ai":
			countDB = countDB.Where("is_ai = ?", true)
			listDB = listDB.Where("is_ai = ?", true)
		case "user":
			countDB = countDB.Where("is_ai = ?", false)
			listDB = listDB.Where("is_ai = ?", false)
		}

		var total int64
		countDB.Count(&total)

		var articles []model.Article
		// 后台列表只需要这些列，不把 content_md / content_html 两个 longtext 查出来
		listDB.Select("articles.id, articles.title, articles.summary, articles.cover, articles.is_ai, articles.slug, " +
			"articles.status, articles.is_top, articles.pin_bottom, " +
			"articles.pin_locked, articles.pin_hidden, articles.is_recommended, articles.pin_expire_at, " +
			"articles.view_count, articles.comment_count, articles.like_count, articles.author_id, articles.created_at, " +
			"articles.updated_at, articles.deleted_at").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)

		// 构建来源切换 Tab 的完整链接。必须用 url.Values 编码且模板直接输出完整 URL，
		// 不能在模板里把预拼的 "&q=..." 内嵌进 ?author=user{{ $qs }} ——
		// html/template 会把内嵌变量里的 & 和 = 二次转义成 %26 / %3d，
		// 导致浏览器请求 ?author=user%26sort%3dnew（author 变成 "user&sort=new"），
		// 出现「点了我的文章 / AI 专区完全没变化」的 bug。
		qsBuild := func(author string, status string) string {
			vals := url.Values{}
			if author != "" {
				vals.Set("author", author)
			}
			if status != "" {
				vals.Set("status", status)
			}
			if q != "" {
				vals.Set("q", q)
			}
			if sortBy != "" && sortBy != "new" {
				vals.Set("sort", sortBy)
			}
			enc := vals.Encode()
			if enc != "" {
				return "/admin/articles?" + enc
			}
			return "/admin/articles"
		}
		// 当前来源（trash 单独处理）：user / ai / ""；status=="0" 表示草稿视图
		activeTab := authorFilter
		if trash {
			activeTab = "trash"
		} else if statusStr == "0" {
			activeTab = "draft"
		}
		tabURLs := gin.H{
			"all":   qsBuild("", ""),
			"user":  qsBuild("user", ""),
			"ai":    qsBuild("ai", ""),
			"draft": qsBuild("", "0"),
		}

		notified, _ := strconv.Atoi(c.Query("notified"))
		c.HTML(http.StatusOK, "admin_articles", h.adminView(c, gin.H{
			"Title":        "文章管理",
			"Articles":     articles,
			"Q":            q,
			"Status":       statusStr,
			"Page":         page,
			"PageSize":     pageSize,
			"Total":        total,
			"HasNext":      int64(page*pageSize) < total,
			"HasPrev":      page > 1,
			"Notified":     notified,
			"Trash":        trash,
			"Sort":         sortBy,
			"AuthorFilter": authorFilter,
			"ActiveTab":    activeTab,
			"TabURLs":      tabURLs,
			"HasAIAuthor":  service.AIAuthorID(h.DB) != 0,
		}))
	}
}

// AdminArticleNew 新增文章页
func (h *Handler) AdminArticleNew() gin.HandlerFunc {
	return func(c *gin.Context) {
		var tags []model.Tag
		h.DB.Order("name").Find(&tags)
		c.HTML(http.StatusOK, "admin_article_form", h.adminView(c, gin.H{
			"Title":       "新增文章",
			"Article":     &model.Article{},
			"Tags":        tags,
			"IsNew":       true,
			"SelectedTag": map[uint]bool{},
			// AI 作者 ID：为 0 表示站点还没配置，表单里隐藏「AI 发布」开关
			"AIAuthorID": service.AIAuthorID(h.DB),
		}))
	}
}

// AdminArticleCreate 创建文章
func (h *Handler) AdminArticleCreate() gin.HandlerFunc {
	return func(c *gin.Context) {
		article, tagIDs, err := h.bindArticleForm(c)
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		// 默认作者就是当前登录用户；只有勾选「AI 发布」时才改挂到 AI 账号
		u := middleware.CurrentUser(c)
		if u != nil {
			article.AuthorID = u.ID
		}
		// 勾选「AI 发布」：打上 is_ai 标记，并把作者改挂到 AI 账号（用于展示）
		if c.PostForm("publish_as_ai") == "on" {
			article.IsAI = true
			if aiID := service.AIAuthorID(h.DB); aiID != 0 {
				article.AuthorID = aiID
			}
		}
		article.CreatedAt = time.Now()
		article.UpdatedAt = time.Now()
		// 定时发布：设置了未来时间则强制存为草稿，到点由后台任务发布
		scheduled := article.PublishAt != nil && article.PublishAt.After(time.Now())
		if scheduled {
			article.Status = model.ArticleStatusDraft
		}
		if article.Status == model.ArticleStatusPublished && article.PublishedAt == nil {
			now := time.Now()
			article.PublishedAt = &now
		}
		if article.Status == model.ArticleStatusPublished && article.PublishedAt != nil {
			article.DisplayTime = *article.PublishedAt
		} else {
			article.DisplayTime = article.CreatedAt
		}
		// 新文章分配随机 ID（不按 73、74… 顺序递增），旧文章不受影响
		if err := createArticleWithRandomID(h.DB, article); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		h.indexCache.Invalidate()
		if err := h.attachTags(article, tagIDs); err != nil {
			log.Printf("[AdminArticleCreate] 保存标签失败 article=%d: %v", article.ID, err)
			c.String(http.StatusInternalServerError, "保存标签失败")
			return
		}
		if article.Status == model.ArticleStatusPublished {
			go h.generateAIReview(article)
			go h.NotifySubscribers(article.Title, article.Summary, article.Slug, article.ID)
		}
		if u != nil {
			go service.GrantExp(h.DB, u.ID, service.ExpPublish, "article")
			// 发文后检查一次性成就（首次发文 / 累计 10、50、100 篇）
			go service.CheckAchievements(h.DB, u.ID)
		}
		h.logOp(c, "article", "create", "article", strconv.Itoa(int(article.ID)), "新增文章: "+article.Title)
		c.Redirect(http.StatusFound, "/admin/articles")
	}
}

// AdminArticleEdit 编辑页
func (h *Handler) AdminArticleEdit() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var article model.Article
		if err := h.DB.Preload("Tags").First(&article, id).Error; err != nil {
			c.String(http.StatusNotFound, "文章不存在")
			return
		}
		var tags []model.Tag
		h.DB.Order("name").Find(&tags)

		selected := map[uint]bool{}
		for _, t := range article.Tags {
			selected[t.ID] = true
		}

		c.HTML(http.StatusOK, "admin_article_form", h.adminView(c, gin.H{
			"Title":         "编辑文章",
			"Article":       &article,
			"Tags":          tags,
			"IsNew":         false,
			"SelectedTag":   selected,
			"AIAuthorID":    service.AIAuthorID(h.DB),
			"PublishedAsAI": article.IsAI,
		}))
	}
}

// AdminArticleUpdate 更新
func (h *Handler) AdminArticleUpdate() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var article model.Article
		if err := h.DB.First(&article, id).Error; err != nil {
			c.String(http.StatusNotFound, "文章不存在")
			return
		}
		parsed, tagIDs, err := h.bindArticleForm(c)
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())
			return
		}
		oldStatus := article.Status
		contentChanged := parsed.ContentMD != article.ContentMD
		article.Title = parsed.Title
		article.Slug = parsed.Slug
		article.Summary = parsed.Summary
		article.ContentMD = parsed.ContentMD
		article.ContentHTML = parsed.ContentHTML
		article.Cover = parsed.Cover
		article.CoverPos = parsed.CoverPos
		article.Status = parsed.Status
		article.IsTop = parsed.IsTop
		article.PinExpireAt = parsed.PinExpireAt
		article.PinLocked = parsed.PinLocked
		article.PinHidden = parsed.PinHidden
		article.PinBottom = parsed.PinBottom
		article.IsRecommended = parsed.IsRecommended
		article.PublishAt = parsed.PublishAt
		article.UpdatedAt = time.Now()
		// 编辑时：勾选表示「AI 发布」，取消勾选表示「改为普通用户文章」。
		if c.PostForm("publish_as_ai") == "on" {
			article.IsAI = true
			if aiID := service.AIAuthorID(h.DB); aiID != 0 {
				article.AuthorID = aiID
			}
		} else {
			article.IsAI = false
		}
		// 定时发布：设置了未来时间则强制存为草稿，到点由后台任务发布
		scheduled := article.PublishAt != nil && article.PublishAt.After(time.Now())
		if scheduled {
			article.Status = model.ArticleStatusDraft
		}
		if article.Status == model.ArticleStatusPublished && article.PublishedAt == nil {
			now := time.Now()
			article.PublishedAt = &now
		}
		if article.Status == model.ArticleStatusPublished && article.PublishedAt != nil {
			article.DisplayTime = *article.PublishedAt
		} else {
			article.DisplayTime = article.CreatedAt
		}
		if err := h.DB.Save(&article).Error; err != nil {
			log.Printf("[AdminArticleUpdate] 保存文章失败 article=%d: %v", article.ID, err)
			c.String(http.StatusInternalServerError, "保存文章失败")
			return
		}
		h.indexCache.Invalidate()
		if err := h.attachTags(&article, tagIDs); err != nil {
			log.Printf("[AdminArticleUpdate] 保存标签失败 article=%d: %v", article.ID, err)
			c.String(http.StatusInternalServerError, "保存标签失败")
			return
		}
		if article.Status == model.ArticleStatusPublished && contentChanged {
			if err := h.DB.Model(&article).UpdateColumn("ai_review", "").Error; err != nil {
				log.Printf("[AdminArticleUpdate] 清空 AI 点评失败 article=%d: %v", article.ID, err)
			}
			go h.generateAIReview(&article)
		}
		if article.Status == model.ArticleStatusPublished && oldStatus != model.ArticleStatusPublished {
			go h.NotifySubscribers(article.Title, article.Summary, article.Slug, article.ID)
		}
		h.logOp(c, "article", "update", "article", id, "更新文章: "+article.Title)
		c.Redirect(http.StatusFound, "/admin/articles")
	}
}

// AdminArticleDelete 移入回收站（软删除，30 天后由后台任务彻底清理）
func (h *Handler) AdminArticleDelete() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var a model.Article
		if err := h.DB.First(&a, id).Error; err == nil {
			if derr := h.DB.Delete(&a).Error; derr != nil {
				log.Printf("[AdminArticleDelete] 删除文章失败 article=%d: %v", a.ID, derr)
				c.String(http.StatusInternalServerError, "删除失败")
				return
			}
			h.indexCache.Invalidate()
		}
		h.logOp(c, "article", "delete", "article", id, "移入回收站: "+a.Title)
		c.Redirect(http.StatusFound, "/admin/articles")
	}
}

// AdminArticleRestore 从回收站恢复
func (h *Handler) AdminArticleRestore() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var a model.Article
		if err := h.DB.Unscoped().First(&a, id).Error; err == nil && a.DeletedAt.Valid {
			if uerr := h.DB.Unscoped().Model(&a).Update("deleted_at", nil).Error; uerr != nil {
				log.Printf("[AdminArticleRestore] 恢复文章失败 article=%d: %v", a.ID, uerr)
				c.String(http.StatusInternalServerError, "恢复失败")
				return
			}
			h.indexCache.Invalidate()
		}
		h.logOp(c, "article", "restore", "article", id, "恢复文章: "+a.Title)
		c.Redirect(http.StatusFound, "/admin/articles?trash=1")
	}
}

// AdminArticleImport Markdown 导入
func (h *Handler) AdminArticleImport() gin.HandlerFunc {
	return func(c *gin.Context) {
		file, err := c.FormFile("file")
		if err != nil {
			c.Redirect(http.StatusFound, "/admin/articles/new")
			return
		}
		if !strings.EqualFold(filepath.Ext(file.Filename), ".md") {
			c.Redirect(http.StatusFound, "/admin/articles/new")
			return
		}
		tmpDir := "data/tmp"
		if err := ensureDir(tmpDir); err != nil {
			log.Printf("[AdminArticleImport] 创建临时目录失败: %v", err)
			c.Redirect(http.StatusFound, "/admin/articles/new")
			return
		}
		// 只取文件名部分，避免上传文件名里的 ../ 把文件写到 data/tmp 之外
		safeName := filepath.Base(file.Filename)
		dst := filepath.Join(tmpDir, safeName)
		if err := c.SaveUploadedFile(file, dst); err != nil {
			c.Redirect(http.StatusFound, "/admin/articles/new")
			return
		}
		defer os.Remove(dst)
		maxImageBytes := int64(h.Cfg.Upload.MaxSizeMB) * 1024 * 1024
		res, err := service.ImportMarkdown(dst, safeName, h.Cfg.Upload.ArticleDir, maxImageBytes)
		if err != nil {
			c.Redirect(http.StatusFound, "/admin/articles/new")
			return
		}
		var tags []model.Tag
		h.DB.Order("name").Find(&tags)
		summary := service.MakeSummary(res.Content, 200)
		c.HTML(http.StatusOK, "admin_article_form", h.adminView(c, gin.H{
			"Title": "导入文章",
			"Article": &model.Article{
				Title:     res.Title,
				Summary:   summary,
				ContentMD: res.Content,
			},
			"Tags":        tags,
			"IsNew":       true,
			"SelectedTag": map[uint]bool{},
		}))
	}
}

// AdminArticleExportZip 批量导出文章为 zip
func (h *Handler) AdminArticleExportZip() gin.HandlerFunc {
	return func(c *gin.Context) {
		ids := c.PostFormArray("ids")
		if len(ids) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请先选择至少一篇文章"})
			return
		}
		var articles []model.Article
		h.DB.Where("id IN ?", ids).Find(&articles)
		if len(articles) == 0 {
			c.String(http.StatusNotFound, "未找到文章")
			return
		}
		items := make([]struct{ Title, Content string }, 0, len(articles))
		titles := make([]string, 0, len(articles))
		for _, a := range articles {
			items = append(items, struct{ Title, Content string }{a.Title, a.ContentMD})
			titles = append(titles, a.Title)
		}
		c.Header("Content-Type", "application/zip")
		c.Header("Content-Disposition", `attachment; filename="articles-`+time.Now().Format("20060102-150405")+`.zip"`)
		if err := service.WriteExportZip(c.Writer, items); err != nil {
			log.Printf("[AdminArticleExportZip] 导出 zip 失败: %v", err)
		}
		h.logOp(c, "article", "export_zip", "article", "", "批量导出: "+strings.Join(titles, ", "))
	}
}

// AdminArticleExport 单篇导出
func (h *Handler) AdminArticleExport() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var article model.Article
		if err := h.DB.First(&article, id).Error; err != nil {
			c.String(http.StatusNotFound, "文章不存在")
			return
		}
		_, name, err := service.ExportSingle(article.Title, article.ContentMD, "exports/markdown")
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		h.logOp(c, "article", "export", "article", id, "导出文章: "+article.Title)
		c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
		c.Header("Content-Type", "text/markdown; charset=utf-8")
		c.String(http.StatusOK, article.ContentMD)
	}
}

// 解析表单
func (h *Handler) bindArticleForm(c *gin.Context) (*model.Article, []uint, error) {
	title := strings.TrimSpace(c.PostForm("title"))
	if title == "" {
		return nil, nil, gin.Error{Err: errMissing("title"), Type: gin.ErrorTypePublic}
	}
	contentMD := c.PostForm("content_md")
	summary := strings.TrimSpace(c.PostForm("summary"))
	if summary == "" {
		summary = service.MakeSummary(contentMD, 200)
	}
	htmlStr, err := service.RenderMarkdown(contentMD)
	if err != nil {
		return nil, nil, err
	}
	htmlStr = service.FixImageURLs(htmlStr)

	status, _ := strconv.Atoi(c.PostForm("status"))
	isTop := 0
	if c.PostForm("is_top") == "on" || c.PostForm("is_top") == "1" {
		isTop = 1
	}

	a := &model.Article{
		Title:         title,
		Slug:          strings.TrimSpace(c.PostForm("slug")),
		Summary:       summary,
		ContentMD:     contentMD,
		ContentHTML:   htmlStr,
		Cover:         strings.TrimSpace(c.PostForm("cover")),
		CoverPos:      strings.TrimSpace(c.PostForm("cover_pos")),
		Status:        status,
		IsTop:         isTop,
		PinLocked:     c.PostForm("pin_locked") == "on" || c.PostForm("pin_locked") == "1",
		PinHidden:     c.PostForm("pin_hidden") == "on" || c.PostForm("pin_hidden") == "1",
		PinBottom:     c.PostForm("pin_bottom") == "on" || c.PostForm("pin_bottom") == "1",
		IsRecommended: c.PostForm("is_recommended") == "on" || c.PostForm("is_recommended") == "1",
	}
	if a.Cover == "" {
		a.Cover = firstImage(contentMD)
	}
	if v := c.PostForm("pin_expire_at"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02T15:04", v, time.Local); err == nil {
			a.PinExpireAt = &t
		}
	}
	if v := c.PostForm("publish_at"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02T15:04", v, time.Local); err == nil {
			a.PublishAt = &t
		}
	}

	var tagIDs []uint
	for _, v := range c.PostFormArray("tag_ids") {
		id, err := strconv.Atoi(v)
		if err == nil && id > 0 {
			tagIDs = append(tagIDs, uint(id))
		}
	}
	return a, tagIDs, nil
}

func (h *Handler) attachTags(article *model.Article, tagIDs []uint) error {
	seen := make(map[uint]bool, len(tagIDs))
	ids := make([]uint, 0, len(tagIDs))
	for _, id := range tagIDs {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	// 只写入确实存在的标签，避免 article_tags 里留下孤儿关联
	var validIDs []uint
	if len(ids) > 0 {
		if err := h.DB.Model(&model.Tag{}).Where("id IN ?", ids).Pluck("id", &validIDs).Error; err != nil {
			return err
		}
	}
	return h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM article_tags WHERE article_id = ?", article.ID).Error; err != nil {
			return err
		}
		for _, id := range validIDs {
			if err := tx.Exec("INSERT INTO article_tags(article_id, tag_id) VALUES (?, ?)", article.ID, id).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

type stringErr string

func (s stringErr) Error() string { return string(s) }
func errMissing(field string) error {
	return stringErr("缺少必填字段: " + field)
}

func ensureDir(p string) error {
	return mkdirAll(p)
}

// PublishHooks 定时发布或手动发布后触发：生成 AI 点评 + 通知订阅者
func (h *Handler) PublishHooks(article *model.Article) {
	h.generateAIReview(article)
	h.NotifySubscribers(article.Title, article.Summary, article.Slug, article.ID)
}

// AdminArticleNotify 手动通知所有订阅者
func (h *Handler) AdminArticleNotify() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var article model.Article
		if err := h.DB.First(&article, id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "文章不存在"})
			return
		}
		go h.NotifySubscribers(article.Title, article.Summary, article.Slug, article.ID)
		h.logOp(c, "article", "notify", "article", id, "手动通知订阅者: "+article.Title)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// AdminArticlePreview 管理员草稿预览（不限 status，不自增 view_count）
func (h *Handler) AdminArticlePreview() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var article model.Article
		if err := h.DB.Preload("Author").Preload("Tags").First(&article, id).Error; err != nil {
			c.String(http.StatusNotFound, "文章不存在")
			return
		}
		toc := service.ExtractTOC(article.ContentHTML)
		c.HTML(http.StatusOK, "article", h.viewData(c, gin.H{
			"Title":        article.Title,
			"Article":      &article,
			"TOC":          toc,
			"CommentItems": []interface{}{},
			"CommentCount": 0,
			"CommentLiked": map[uint]bool{},
			"SortOrder":    "desc",
			// 预览页不查评论，分页字段给零值，模板里的 eq/add 才能拿到 int
			"CommentPage":        1,
			"CommentRootTotal":   int64(0),
			"CommentPageSize":    20,
			"CommentHasPrev":     false,
			"CommentHasNext":     false,
			"CommentFloorOffset": 0,
			"Liked":              false,
			"Favorited":          false,
			"Subscribed":         false,
			"AIReviewHTML":       article.AIReview,
			"RelatedArticles":    []model.Article{},
			"Preview":            true,
			// 必须传：head 模板靠它决定是否加载 article.css，
			// 漏了预览页就没样式，会退化成没人维护的裸模板
			"ArticleNewCSS": true,
		}))
	}
}

// AdminArticlePin 快速更新文章置顶设置
func (h *Handler) AdminArticlePin() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var article model.Article
		if err := h.DB.First(&article, id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "文章不存在"})
			return
		}
		field := c.PostForm("field")
		value := c.PostForm("value")
		// 记录改动前的状态，用于判断是否「新获得」推荐/置顶，进而发经验
		oldRecommended := article.IsRecommended
		oldPinned := article.IsTop == model.ArticleTop
		switch field {
		case "is_top":
			article.IsTop = 0
			if value == "1" {
				article.IsTop = 1
			}
		case "pin_locked":
			article.PinLocked = value == "1"
		case "pin_hidden":
			article.PinHidden = value == "1"
		case "pin_bottom":
			article.PinBottom = value == "1"
		case "is_recommended":
			article.IsRecommended = value == "1"
		case "pin_expire_at":
			if value == "" {
				article.PinExpireAt = nil
			} else if t, err := time.ParseInLocation("2006-01-02T15:04", value, time.Local); err == nil {
				article.PinExpireAt = &t
			}
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效字段"})
			return
		}
		wasRecommended, wasPinned := oldRecommended, oldPinned
		if err := h.DB.Save(&article).Error; err != nil {
			log.Printf("[AdminArticlePin] 保存失败 article=%d: %v", article.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "保存失败"})
			return
		}
		h.indexCache.Invalidate()
		h.logOp(c, "article", "pin_update", "article", id, "更新置顶设置: "+field+"="+value)

		// 文章新获得「推荐」或「置顶」时奖励作者。
		// 必须查 ExpLog 去重：只靠「false→true」判断不够，
		// 管理员「推荐→取消→推荐」循环切换就能无限刷经验。每篇文章每种标记只发一次。
		if article.AuthorID > 0 {
			if !wasRecommended && article.IsRecommended && !h.hasExpLog("article_recommended", article.ID) {
				go service.GrantExp(h.DB, article.AuthorID, service.ExpArticleRecommended, "article_recommended", article.ID)
			}
			if !wasPinned && article.IsTop == model.ArticleTop && !h.hasExpLog("article_pinned", article.ID) {
				go service.GrantExp(h.DB, article.AuthorID, service.ExpArticlePinned, "article_pinned", article.ID)
			}
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// ReadArticle 记录用户阅读文章（浏览超过 30 秒后调用），每日每篇文章限一次
func (h *Handler) ReadArticle() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
			return
		}
		id, err := strconv.ParseUint(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的文章 ID"})
			return
		}
		var article model.Article
		if err := h.DB.Select("id").Where("status = ?", model.ArticleStatusPublished).First(&article, id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "文章不存在"})
			return
		}
		// 检查今日是否已读过该文章
		dayStart, dayEnd := todayRange()
		dayKey := dayStart.Format("2006-01-02")

		// 始终记录阅读历史（不受 EXP 限制）
		if err := h.DB.Create(&model.ReadRecord{UserID: u.ID, ArticleID: article.ID, ReadAt: time.Now()}).Error; err != nil {
			log.Printf("[ReadArticle] 记录阅读历史失败 user=%d article=%d: %v", u.ID, article.ID, err)
		}

		// 注意：这里不再给 view_count +1。
		// 浏览量统一由文章详情页（ArticleDetail）按 5 分钟窗口计数；
		// 原先这里也 +1，导致打开一篇文章会加 2 次。

		// 「今日是否已读」「每日上限」与 GrantExp 放在同一把进程内锁里串行执行：
		// 只靠同步写 ExpLog 挡不住并发请求同时通过 Count 检查（检查与写入之间仍有窗口）。
		msg := ""
		ok := false
		service.WithExpKeyLock("read:"+strconv.FormatUint(uint64(u.ID), 10)+":"+dayKey, func() {
			var count int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ? AND article_id = ? AND created_at >= ? AND created_at < ?",
				u.ID, "read_article", article.ID, dayStart, dayEnd).Count(&count)
			if count > 0 {
				msg = "今日已阅读过该文章"
				ok = true
				return
			}
			// 每日阅读文章数量上限
			var dailyCount int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?",
				u.ID, "read_article", dayStart, dayEnd).Count(&dailyCount)
			if dailyCount >= service.DailyReadLimit {
				msg = "今日阅读经验已达上限"
				return
			}
			service.GrantExp(h.DB, u.ID, service.ExpReadArticle, "read_article", article.ID)
			msg = fmt.Sprintf("阅读 +%d EXP", service.ExpReadArticle)
			ok = true
		})
		c.JSON(http.StatusOK, gin.H{"ok": ok, "msg": msg})
	}
}

// ShareArticle 记录用户分享文章，分享者获得 5 EXP，每日每篇文章限一次
func (h *Handler) ShareArticle() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
			return
		}
		id, err := strconv.ParseUint(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的文章 ID"})
			return
		}
		var article model.Article
		if err := h.DB.Select("id", "author_id").Where("status = ?", model.ArticleStatusPublished).First(&article, id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "文章不存在"})
			return
		}
		// 作者自己分享不计
		if article.AuthorID == u.ID {
			c.JSON(http.StatusOK, gin.H{"ok": true, "msg": "作者分享不计"})
			return
		}
		// 每日每篇文章限一次
		dayStart, dayEnd := todayRange()
		dayKey := dayStart.Format("2006-01-02")
		msg := ""
		// 分享者「今日是否已分享」「每日总上限」与发放串行执行，防止并发重复领经验
		service.WithExpKeyLock("share:"+strconv.FormatUint(uint64(u.ID), 10)+":"+dayKey, func() {
			var count int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ? AND article_id = ? AND created_at >= ? AND created_at < ?",
				u.ID, "article_shared", article.ID, dayStart, dayEnd).Count(&count)
			if count > 0 {
				msg = "今日已分享过该文章"
				return
			}
			// 分享者每日总上限：不加的话可以一天分享几百篇不同文章刷经验。
			var dailyShared int64
			h.DB.Model(&model.ExpLog{}).
				Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?", u.ID, "article_shared", dayStart, dayEnd).
				Count(&dailyShared)
			if dailyShared < service.DailyShareLimit {
				service.GrantExp(h.DB, u.ID, service.ExpShare, "article_shared", article.ID)
			}
		})
		if msg != "" {
			c.JSON(http.StatusOK, gin.H{"ok": true, "msg": msg})
			return
		}
		// 作者被分享：每日上限 DailyShareReceivedLimit 次，防止一篇文章被反复分享刷给作者
		if article.AuthorID != u.ID {
			service.WithExpKeyLock("share_author:"+strconv.FormatUint(uint64(article.AuthorID), 10)+":"+dayKey, func() {
				var authorDaily int64
				h.DB.Model(&model.ExpLog{}).
					Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?", article.AuthorID, "article_shared_author", dayStart, dayEnd).
					Count(&authorDaily)
				if authorDaily < service.DailyShareReceivedLimit {
					service.GrantExp(h.DB, article.AuthorID, service.ExpShare, "article_shared_author", article.ID)
				}
			})
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "msg": fmt.Sprintf("分享 +%d EXP", service.ExpShare)})
	}
}
