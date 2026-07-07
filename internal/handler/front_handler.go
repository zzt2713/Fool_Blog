package handler

import (
	"html/template"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/ai"
	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
)

// clampPage 把页码限制在 [1, 最后一页]，超界时回到最后一页（total 为 0 时返回 1）
func clampPage(page int, total int64, pageSize int) int {
	if pageSize <= 0 {
		return 1
	}
	last := int((total + int64(pageSize) - 1) / int64(pageSize))
	if last < 1 {
		last = 1
	}
	if page > last {
		page = last
	}
	if page < 1 {
		page = 1
	}
	return page
}

// Index 首页：置顶 + 最新文章列表
func (h *Handler) Index() gin.HandlerFunc {
	return func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 10

		var topArticles []model.Article
		h.DB.Preload("Author").Preload("Tags").
			Where("status = ? AND is_top = ? AND pin_hidden = ? AND (pin_expire_at IS NULL OR pin_expire_at > ?)",
				model.ArticleStatusPublished, model.ArticleTop, false, time.Now()).
			Order("COALESCE(published_at, created_at) DESC").Limit(5).Find(&topArticles)

		var articles []model.Article
		var total int64
		h.DB.Model(&model.Article{}).Where("status = ? AND is_top = ? AND pin_hidden = ?", model.ArticleStatusPublished, model.ArticleNotTop, false).Count(&total)
		page = clampPage(page, total, pageSize)
		h.DB.Preload("Author").Preload("Tags").
			Where("status = ? AND is_top = ? AND pin_hidden = ?", model.ArticleStatusPublished, model.ArticleNotTop, false).
			Order("pin_bottom ASC, COALESCE(published_at, created_at) DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)

		var tags []model.Tag
		h.DB.Order("name").Find(&tags)

		site := h.loadSite()
		var announcementArticle *model.Article
		if site.AnnouncementArticleID != nil {
			h.DB.Where("id = ? AND status = ?", *site.AnnouncementArticleID, model.ArticleStatusPublished).First(&announcementArticle)
		}
		var aboutArticle *model.Article
		if site.AboutArticleID != nil {
			h.DB.Preload("Author").Preload("Tags").Where("id = ? AND status = ?", *site.AboutArticleID, model.ArticleStatusPublished).First(&aboutArticle)
		}
		var authorUser *model.User
		if site.AuthorID != nil {
			h.DB.Where("id = ?", *site.AuthorID).First(&authorUser)
		}

		data := h.viewData(c, gin.H{
			"Title":       "首页",
			"TopArticles": topArticles,
			"Articles":    articles,
			"Tags":        tags,
			"Page":        page,
			"PageSize":    pageSize,
			"Total":       total,
			"HasNext":     int64(page*pageSize) < total,
			"HasPrev":     page > 1,
		})
		data["AnnouncementArticle"] = announcementArticle
		data["AboutArticle"] = aboutArticle
		data["AuthorUser"] = authorUser
		data["FavCounts"] = h.favoriteCounts(topArticles, articles)
		c.HTML(http.StatusOK, "index", data)
	}
}

// favoriteCounts 聚合统计给定文章的收藏数（一次查询），返回 articleID -> 收藏数
func (h *Handler) favoriteCounts(lists ...[]model.Article) map[uint]int {
	counts := map[uint]int{}
	var ids []uint
	for _, list := range lists {
		for _, a := range list {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return counts
	}
	type favRow struct {
		ArticleID uint
		Cnt       int
	}
	var rows []favRow
	h.DB.Model(&model.Favorite{}).
		Select("article_id, COUNT(*) as cnt").
		Where("article_id IN ?", ids).
		Group("article_id").Scan(&rows)
	for _, r := range rows {
		counts[r.ArticleID] = r.Cnt
	}
	return counts
}

// ArticleDetail 文章详情
func (h *Handler) ArticleDetail() gin.HandlerFunc {
	return func(c *gin.Context) {
		slug := c.Param("slug")
		var article model.Article
		// 先尝试按 slug 查，找不到再按 ID 查
		q := h.DB.Preload("Author").Preload("Tags").Where("status = ?", model.ArticleStatusPublished)
		if err := q.Where("slug = ?", slug).First(&article).Error; err != nil {
			log.Printf("[ArticleDetail] slug=%q not found, trying ID lookup", slug)
			if err := h.DB.Preload("Author").Preload("Tags").Where("status = ? AND id = ?", model.ArticleStatusPublished, slug).First(&article).Error; err != nil {
				log.Printf("[ArticleDetail] id=%q not found: %v", slug, err)
				c.String(http.StatusNotFound, "文章不存在")
				return
			}
		}
		// 重新渲染 contentHTML，注入代码语言标签
		if rendered, err := service.RenderMarkdown(article.ContentMD); err == nil {
			article.ContentHTML = service.FixImageURLs(rendered)
		}
		// 浏览量 + 1
		h.DB.Model(&article).UpdateColumn("view_count", article.ViewCount+1)
		article.ViewCount++

		// 从点赞表重新计算，确保一致
		var realLikeCount int64
		h.DB.Model(&model.ArticleLike{}).Where("article_id = ?", article.ID).Count(&realLikeCount)
		article.LikeCount = int(realLikeCount)
		h.DB.Model(&article).UpdateColumn("like_count", article.LikeCount)

		toc := service.ExtractTOC(article.ContentHTML)

		sortOrder := c.DefaultQuery("sort", "new") // new 或 hot

		var comments []model.Comment
		if sortOrder == "hot" {
			h.DB.Preload("User").Preload("Parent.User").Where("article_id = ? AND status = ?", article.ID, model.CommentStatusNormal).
				Order("like_count DESC, created_at DESC").Find(&comments)
		} else {
			h.DB.Preload("User").Preload("Parent.User").Where("article_id = ? AND status = ?", article.ID, model.CommentStatusNormal).
				Order("created_at ASC").Find(&comments)
		}
		// 加载当前用户对每条评论的点赞状态
		commentLikedMap := make(map[uint]bool)
		if u := middleware.CurrentUser(c); u != nil {
			var likedIDs []uint
			h.DB.Model(&model.CommentLike{}).Where("user_id = ?", u.ID).Pluck("comment_id", &likedIDs)
			for _, id := range likedIDs {
				commentLikedMap[id] = true
			}
		}

		// 构建评论树，展平为带深度的列表
		type CommentItem struct {
			Comment model.Comment
			Depth   int
		}
		nodeMap := make(map[uint]*model.Comment)
		for i := range comments {
			nodeMap[comments[i].ID] = &comments[i]
		}
		childrenMap := make(map[uint][]model.Comment)
		var rootComments []model.Comment
		for _, cm := range comments {
			if cm.ParentID > 0 {
				childrenMap[cm.ParentID] = append(childrenMap[cm.ParentID], cm)
			} else {
				rootComments = append(rootComments, cm)
			}
		}
		var flatList []CommentItem
		var flatten func(list []model.Comment, depth int)
		flatten = func(list []model.Comment, depth int) {
			for _, cm := range list {
				flatList = append(flatList, CommentItem{Comment: cm, Depth: depth})
				flatten(childrenMap[cm.ID], depth+1)
			}
		}
		flatten(rootComments, 0)

		var liked bool
		var subscribed bool
		var favorited bool
		if u := middleware.CurrentUser(c); u != nil {
			var count int64
			h.DB.Model(&model.ArticleLike{}).Where("article_id = ? AND user_id = ?", article.ID, u.ID).Count(&count)
			liked = count > 0
			var subCount int64
			h.DB.Model(&model.Subscription{}).Where("user_id = ?", u.ID).Count(&subCount)
			subscribed = subCount > 0
			var favCount int64
			h.DB.Model(&model.Favorite{}).Where("article_id = ? AND user_id = ?", article.ID, u.ID).Count(&favCount)
			favorited = favCount > 0
		}

		var aiReviewHTML template.HTML
		if article.AIReview != "" {
			if rendered, err := service.RenderMarkdown(article.AIReview); err == nil {
				aiReviewHTML = template.HTML(rendered)
			}
		}

			var relatedArticles []model.Article
			if len(article.Tags) > 0 {
				var tagIDs []uint
				for _, t := range article.Tags {
					tagIDs = append(tagIDs, t.ID)
				}
				h.DB.Distinct("articles.*").Preload("Tags").
					Joins("JOIN article_tags at ON at.article_id = articles.id").
					Where("at.tag_id IN ? AND articles.id != ? AND articles.status = ?",
						tagIDs, article.ID, model.ArticleStatusPublished).
					Order("articles.created_at DESC").
					Limit(6).Find(&relatedArticles)
			}

			c.HTML(http.StatusOK, "article", h.viewData(c, gin.H{
				"Title":         article.Title,
				"Article":       article,
				"TOC":           toc,
				"CommentItems":  flatList,
				"CommentCount":  len(comments),
				"CommentLiked":  commentLikedMap,
				"SortOrder":     sortOrder,
				"Liked":         liked,
				"Favorited":     favorited,
				"Subscribed":    subscribed,
				"AIReviewHTML":    aiReviewHTML,
				"RelatedArticles": relatedArticles,
			}));
	}
}

// Search 文章搜索（标题/摘要/正文/标签）
func (h *Handler) Search() gin.HandlerFunc {
	return func(c *gin.Context) {
		q := strings.TrimSpace(c.Query("q"))
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var articles []model.Article
		var total int64
		if q != "" {
			like := "%" + strings.NewReplacer("%", `\%`, "_", `\_`).Replace(q) + "%"
			subTag := h.DB.Table("article_tags at").
				Select("at.article_id").
				Joins("JOIN tags t ON t.id = at.tag_id").
				Where("t.name LIKE ?", like)

			countQ := h.DB.Model(&model.Article{}).
				Where("status = ?", model.ArticleStatusPublished).
				Where("title LIKE ? OR summary LIKE ? OR content_md LIKE ? OR id IN (?)",
					like, like, like, subTag)
			countQ.Count(&total)
			page = clampPage(page, total, pageSize)

			h.DB.Preload("Author").Preload("Tags").
				Where("status = ?", model.ArticleStatusPublished).
				Where("title LIKE ? OR summary LIKE ? OR content_md LIKE ? OR id IN (?)",
					like, like, like, subTag).
				Order("published_at DESC, created_at DESC").
				Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)
		}
		c.HTML(http.StatusOK, "search", h.viewData(c, gin.H{
			"Title":    "搜索: " + q,
			"Q":        q,
			"Articles": articles,
			"Page":     page,
			"PageSize": pageSize,
			"Total":    total,
			"HasNext":  int64(page*pageSize) < total,
			"HasPrev":  page > 1,
		}))
	}
}

// TagList 所有标签
func (h *Handler) TagList() gin.HandlerFunc {
	return func(c *gin.Context) {
		var tags []model.Tag
		h.DB.Order("name").Find(&tags)

		type _tagCount struct {
			TagID uint
			Count int64
		}
		var _tcList []_tagCount
		h.DB.Table("article_tags").
			Select("tag_id, COUNT(*) AS count").
			Joins("JOIN articles ON articles.id = article_tags.article_id").
			Where("articles.status = ?", model.ArticleStatusPublished).
			Group("tag_id").
			Find(&_tcList)
		tagCounts := make(map[uint]int64)
		for _, t := range _tcList {
			tagCounts[t.TagID] = t.Count
		}

		c.HTML(http.StatusOK, "tags", h.viewData(c, gin.H{
			"Title":     "标签",
			"Tags":      tags,
			"TagCounts": tagCounts,
		}))
	}
}

// TagDetail 标签下的文章
func (h *Handler) TagDetail() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var tag model.Tag
		if err := h.DB.First(&tag, id).Error; err != nil {
			c.String(http.StatusNotFound, "标签不存在")
			return
		}

		var total int64
		h.DB.Model(&model.Article{}).
			Joins("JOIN article_tags at ON at.article_id = articles.id").
			Where("at.tag_id = ? AND articles.status = ?", tag.ID, model.ArticleStatusPublished).
			Count(&total)
		page = clampPage(page, total, pageSize)

		var articles []model.Article
		h.DB.Preload("Author").Preload("Tags").
			Joins("JOIN article_tags at ON at.article_id = articles.id").
			Where("at.tag_id = ? AND articles.status = ?", tag.ID, model.ArticleStatusPublished).
			Order("articles.published_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)

		c.HTML(http.StatusOK, "tag", h.viewData(c, gin.H{
			"Title":    "标签: " + tag.Name,
			"Tag":      tag,
			"Articles": articles,
			"Page":     page,
			"PageSize": pageSize,
			"Total":    total,
			"HasNext":  int64(page*pageSize) < total,
			"HasPrev":  page > 1,
		}))
	}
}

// Archive 归档
type archiveYear struct {
	Year          int
	Months        []archiveMonth
	TotalArticles int
}

type archiveMonth struct {
	Month    int
	Articles []model.Article
}

func (h *Handler) Archive() gin.HandlerFunc {
	return func(c *gin.Context) {
		tagID := c.Query("tag")
		var tagName string
		var filterTag bool

		var articles []model.Article
		query := h.DB.Where("status = ?", model.ArticleStatusPublished)

		if tagID != "" {
			var tag model.Tag
			if err := h.DB.First(&tag, tagID).Error; err == nil {
				tagName = tag.Name
				filterTag = true
				query = query.Joins("JOIN article_tags at ON at.article_id = articles.id").
					Where("at.tag_id = ?", tagID)
			}
		}

		query.Order("published_at DESC").Find(&articles)

		groups := map[int]map[int][]model.Article{}
		for _, a := range articles {
			t := a.CreatedAt
			if a.PublishedAt != nil {
				t = *a.PublishedAt
			}
			y, m := t.Year(), int(t.Month())
			if _, ok := groups[y]; !ok {
				groups[y] = map[int][]model.Article{}
			}
			groups[y][m] = append(groups[y][m], a)
		}

		var years []archiveYear
		var ys []int
		for y := range groups {
			ys = append(ys, y)
		}
		sort.Sort(sort.Reverse(sort.IntSlice(ys)))
		for _, y := range ys {
			months := groups[y]
			var ms []int
			for m := range months {
				ms = append(ms, m)
			}
			sort.Sort(sort.Reverse(sort.IntSlice(ms)))
			var mList []archiveMonth
			for _, m := range ms {
				mList = append(mList, archiveMonth{Month: m, Articles: months[m]})
			}
			totalArticles := 0
			for _, m := range mList {
				totalArticles += len(m.Articles)
			}
			years = append(years, archiveYear{Year: y, Months: mList, TotalArticles: totalArticles})
		}

		var tags []model.Tag
		h.DB.Order("name").Find(&tags)

		type _tagCount struct {
			TagID uint
			Count int64
		}
		var _tcList []_tagCount
		h.DB.Table("article_tags").
			Select("tag_id, COUNT(*) AS count").
			Joins("JOIN articles ON articles.id = article_tags.article_id").
			Where("articles.status = ?", model.ArticleStatusPublished).
			Group("tag_id").
			Find(&_tcList)
		tagCounts := make(map[uint]int64)
		for _, t := range _tcList {
			tagCounts[t.TagID] = t.Count
		}

		c.HTML(http.StatusOK, "archive", h.viewData(c, gin.H{
			"Title":     "归档",
			"Years":     years,
			"Tags":      tags,
			"TagName":   tagName,
			"FilterTag": filterTag,
			"TagCounts": tagCounts,
		}))
	}
}

// Guestbook 留言板
func (h *Handler) Guestbook() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == "POST" {
			u := middleware.CurrentUser(c)
			if u == nil {
				c.Redirect(http.StatusFound, "/login")
				return
			}
			content := strings.TrimSpace(c.PostForm("content"))
			if content == "" {
				c.Redirect(http.StatusFound, "/guestbook?error=1")
				return
			}
			// AI 内容审核
			safe, reason, aiErr := ai.CheckComment(content)
			if aiErr != nil {
				log.Printf("[AI] 留言审核失败: %v", aiErr)
			} else if !safe {
				c.Redirect(http.StatusFound, "/guestbook?error=2&reason="+reason)
				return
			}
			msg := &model.Message{
				UserID:    u.ID,
				Nickname:  u.Nickname,
				Content:   content,
				IP:        c.ClientIP(),
				Status:    model.MessageStatusNormal,
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			}
			h.DB.Create(msg)
			go service.GrantExp(h.DB, u.ID, 1, "guestbook")
			c.Redirect(http.StatusFound, "/guestbook?posted=1")
			return
		}

		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var total int64
		h.DB.Model(&model.Message{}).Where("status = ?", model.MessageStatusNormal).Count(&total)
		page = clampPage(page, total, pageSize)

		var messages []model.Message
		h.DB.Preload("User").
			Where("status = ?", model.MessageStatusNormal).
			Order("created_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&messages)

		c.HTML(http.StatusOK, "guestbook", h.viewData(c, gin.H{
			"Title":    "留言板",
			"Messages": messages,
			"Page":     page,
			"PageSize": pageSize,
			"Total":    total,
			"HasNext":  int64(page*pageSize) < total,
			"HasPrev":  page > 1,
		}))
	}
}

// About 关于页面
func (h *Handler) About() gin.HandlerFunc {
	return func(c *gin.Context) {
		site := h.loadSite()
		var aboutArticle *model.Article
		if site.AboutArticleID != nil {
			h.DB.Preload("Author").Preload("Tags").Where("id = ? AND status = ?", *site.AboutArticleID, model.ArticleStatusPublished).First(&aboutArticle)
		}
		var authorUser *model.User
			if site.AuthorID != nil {
				h.DB.Where("id = ?", *site.AuthorID).First(&authorUser)
			}
			var favorited bool
			if u := middleware.CurrentUser(c); u != nil && aboutArticle != nil && aboutArticle.ID > 0 {
				var favCount int64
				h.DB.Model(&model.Favorite{}).Where("article_id = ? AND user_id = ?", aboutArticle.ID, u.ID).Count(&favCount)
				favorited = favCount > 0
			}
			c.HTML(http.StatusOK, "about", h.viewData(c, gin.H{
				"Title":       "关于",
				"AboutArticle": aboutArticle,
				"AuthorUser":   authorUser,
				"Favorited":    favorited,
			}))
	}
}

// LikeArticle 点赞文章（每用户一次）
func (h *Handler) LikeArticle() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "请先登录"})
			return
		}
		id := c.Param("id")
		var a model.Article
		if err := h.DB.First(&a, id).Error; err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "文章不存在"})
			return
		}
		var count int64
		h.DB.Model(&model.ArticleLike{}).Where("article_id = ? AND user_id = ?", a.ID, u.ID).Count(&count)
		if count > 0 {
			var realCount int64
			h.DB.Model(&model.ArticleLike{}).Where("article_id = ?", a.ID).Count(&realCount)
			c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "你已经点过赞了", "data": gin.H{"like_count": int(realCount), "liked": true}})
			return
		}
		h.DB.Create(&model.ArticleLike{ArticleID: a.ID, UserID: u.ID})
		var realCount int64
		h.DB.Model(&model.ArticleLike{}).Where("article_id = ?", a.ID).Count(&realCount)
		h.DB.Model(&a).UpdateColumn("like_count", int(realCount))
		if a.AuthorID > 0 && a.AuthorID != u.ID {
			go service.GrantExp(h.DB, a.AuthorID, 3, "article_liked")
			go service.Notify(h.DB, a.AuthorID, u.ID, model.NotifyArticleLiked, a.ID, 0)
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"like_count": int(realCount), "liked": true}})
	}
}

// PostComment 发表评论（要求登录）
func (h *Handler) PostComment() gin.HandlerFunc {
	return func(c *gin.Context) {
		isAJAX := strings.Contains(c.GetHeader("Accept"), "application/json") || c.GetHeader("X-Requested-With") == "XMLHttpRequest"
		respond := func(code int, data gin.H) {
			if isAJAX {
				c.JSON(code, data)
			} else {
				c.Redirect(http.StatusFound, "/article/"+c.Param("id"))
			}
		}
		u := middleware.CurrentUser(c)
		if u == nil {
			if isAJAX {
				c.JSON(401, gin.H{"error": "请先登录"})
			} else {
				c.Redirect(http.StatusFound, "/login")
			}
			return
		}
		id := c.Param("id")
		var a model.Article
		if err := h.DB.First(&a, id).Error; err != nil {
			respond(http.StatusNotFound, gin.H{"error": "文章不存在"})
			return
		}
		if a.PinLocked {
			respond(403, gin.H{"error": "此文章已锁定，暂不支持评论"})
			return
		}
		content := strings.TrimSpace(c.PostForm("content"))
		if content == "" {
			respond(400, gin.H{"error": "评论内容不能为空"})
			return
		}
		// AI 内容审核
		safe, reason, aiErr := ai.CheckComment(content)
		if aiErr != nil {
			log.Printf("[AI] 评论审核失败: %v", aiErr)
			// AI 服务异常时放行，不影响用户评论
		} else if !safe {
			respond(400, gin.H{"error": "评论内容违规：" + reason})
			return
		}
		var parentID uint
		if pid := c.PostForm("parent_id"); pid != "" {
			if id, err := strconv.Atoi(pid); err == nil && id > 0 {
				parentID = uint(id)
			}
		}
		cm := &model.Comment{
			ArticleID: a.ID,
			UserID:    u.ID,
			ParentID:  parentID,
			Content:   content,
			IP:        c.ClientIP(),
			Status:    model.CommentStatusNormal,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		h.DB.Create(cm)
		h.DB.Model(&a).UpdateColumn("comment_count", a.CommentCount+1)
		go service.GrantExp(h.DB, u.ID, 2, "comment")
		if a.AuthorID > 0 && a.AuthorID != u.ID {
			go service.GrantExp(h.DB, a.AuthorID, 5, "comment_received")
		}
		if parentID > 0 {
			var parent model.Comment
			if err := h.DB.First(&parent, parentID).Error; err == nil {
				go service.Notify(h.DB, parent.UserID, u.ID, model.NotifyCommentReply, a.ID, cm.ID)
			}
		} else {
			go service.Notify(h.DB, a.AuthorID, u.ID, model.NotifyCommentReceived, a.ID, cm.ID)
		}
		respond(200, gin.H{"ok": true, "msg": "评论发表成功"})
	}
}

// LikeComment 评论点赞（每用户一次）
func (h *Handler) LikeComment() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "请先登录"})
			return
		}
		commentID := c.Param("comment_id")
		var cm model.Comment
		if err := h.DB.First(&cm, commentID).Error; err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "评论不存在"})
			return
		}
		var count int64
		h.DB.Model(&model.CommentLike{}).Where("comment_id = ? AND user_id = ?", commentID, u.ID).Count(&count)
		if count > 0 {
			h.DB.Delete(&model.CommentLike{}, "comment_id = ? AND user_id = ?", commentID, u.ID)
			var realCount int64
			h.DB.Model(&model.CommentLike{}).Where("comment_id = ?", commentID).Count(&realCount)
			h.DB.Model(&cm).UpdateColumn("like_count", int(realCount))
			c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"like_count": int(realCount), "liked": false}})
			return
		}
		h.DB.Create(&model.CommentLike{CommentID: cm.ID, UserID: u.ID})
		var realCount int64
		h.DB.Model(&model.CommentLike{}).Where("comment_id = ?", commentID).Count(&realCount)
		h.DB.Model(&cm).UpdateColumn("like_count", int(realCount))
		go service.GrantExp(h.DB, cm.UserID, 3, "like_received")
		go service.Notify(h.DB, cm.UserID, u.ID, model.NotifyCommentLiked, cm.ArticleID, cm.ID)
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"like_count": int(realCount), "liked": true}})
	}
}

// ReportComment 举报评论
func (h *Handler) ReportComment() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "请先登录"})
			return
		}
		commentID := c.Param("comment_id")
		var cm model.Comment
		if err := h.DB.First(&cm, commentID).Error; err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "评论不存在"})
			return
		}
		reason := strings.TrimSpace(c.PostForm("reason"))
		if reason == "" {
			c.JSON(http.StatusOK, gin.H{"code": 400, "msg": "请填写举报理由"})
			return
		}
		var existingReport model.CommentReport
		err := h.DB.Where("comment_id = ? AND user_id = ? AND status = ?", commentID, u.ID, 0).First(&existingReport).Error
		if err == nil {
			c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "你已经举报过了"})
			return
		}
		report := &model.CommentReport{
			CommentID: cm.ID,
			UserID:    u.ID,
			Reason:    reason,
			Status:    0,
		}
		h.DB.Create(report)
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "已提交举报"})
	}
}

// viewData 注入公共模板上下文（站点配置、当前用户、壁纸 URL 等）
func (h *Handler) viewData(c *gin.Context, data gin.H) gin.H {
	site := h.loadSite()
	if data == nil {
		data = gin.H{}
	}
	data["Site"] = site
	data["RequestURI"] = c.Request.RequestURI
	cu := middleware.CurrentUser(c)
	data["CurrentUser"] = cu
	if cu != nil {
		data["UnreadNotifications"] = service.CountUnread(h.DB, cu.ID)
	}
	data["Wallpaper"] = h.resolveWallpaper(site)
	// 隐私政策和用户协议文章 slug
	if site.PrivacyArticleID != nil {
		var article model.Article
		if err := h.DB.Select("slug", "id").First(&article, *site.PrivacyArticleID).Error; err == nil {
			if article.Slug != "" {
				data["PrivacyArticleSlug"] = article.Slug
			} else {
				data["PrivacyArticleSlug"] = strconv.Itoa(int(article.ID))
			}
		}
	}
	if site.TermsArticleID != nil {
		var article model.Article
		if err := h.DB.Select("slug", "id").First(&article, *site.TermsArticleID).Error; err == nil {
			if article.Slug != "" {
				data["TermsArticleSlug"] = article.Slug
			} else {
				data["TermsArticleSlug"] = strconv.Itoa(int(article.ID))
			}
		}
	}
	// 建站运行秒数：当前时间 - 建站时间
	if site.SiteCreatedAt != nil {
		sec := int(time.Since(*site.SiteCreatedAt).Seconds())
		if sec < 0 {
			sec = 0
		}
		data["SiteSeconds"] = sec
	} else {
		data["SiteSeconds"] = 0
	}
	vs := middleware.GetVisitorStats(c)
	data["TodayVisitors"] = vs.TodayCount
	data["TotalVisitors"] = vs.TotalCount
	// 文章总浏览数
	var totalArticleViews int64
	h.DB.Model(&model.Article{}).Select("COALESCE(SUM(view_count), 0)").Scan(&totalArticleViews)
	data["TotalArticleViews"] = totalArticleViews
	return data
}

// NotFound 自定义 404 页面
func (h *Handler) NotFound() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.HTML(http.StatusNotFound, "404", h.viewData(c, gin.H{
			"Title": "页面不存在",
		}))
	}
}

// FavoriteArticle 收藏/取消收藏文章
func (h *Handler) FavoriteArticle() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "请先登录"})
			return
		}
		id := c.Param("id")
		var a model.Article
		if err := h.DB.First(&a, id).Error; err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 404, "msg": "文章不存在"})
			return
		}
		var count int64
		h.DB.Model(&model.Favorite{}).Where("article_id = ? AND user_id = ?", a.ID, u.ID).Count(&count)
		if count > 0 {
			// 已收藏→取消
			h.DB.Where("article_id = ? AND user_id = ?", a.ID, u.ID).Delete(&model.Favorite{})
			c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "已取消收藏", "data": gin.H{"favorited": false}})
			return
		}
		// 收藏
		h.DB.Create(&model.Favorite{ArticleID: a.ID, UserID: u.ID})
		// 收藏者 EXP（每日上限 5 次）
		today := time.Now().Format("2006-01-02")
		var daily int64
		h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ? AND DATE(created_at) = ?",
			u.ID, "favorite_article", today).Count(&daily)
		if daily < 5 {
			service.GrantExp(h.DB, u.ID, 2, "favorite_article", a.ID)
		}
		// 作者 EXP（无上限）
		if a.AuthorID > 0 && a.AuthorID != u.ID {
			service.GrantExp(h.DB, a.AuthorID, 3, "favorite_author", a.ID)
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "收藏成功 +2 EXP", "data": gin.H{"favorited": true}})
	}
}

// UserProfile 用户个人主页
func (h *Handler) UserProfile() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var user model.User
		if err := h.DB.First(&user, id).Error; err != nil {
			c.String(http.StatusNotFound, "用户不存在")
			return
		}
		tab := c.DefaultQuery("tab", "favorites")
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var articles []model.Article
		var total int64

		switch tab {
		case "favorites":
			// 用户收藏的文章（只显示已发布）
			h.DB.Model(&model.Article{}).
				Joins("JOIN favorites ON favorites.article_id = articles.id").
				Where("favorites.user_id = ? AND articles.status = ?", user.ID, model.ArticleStatusPublished).
				Count(&total)
			page = clampPage(page, total, pageSize)

			h.DB.Preload("Tags").
				Joins("JOIN favorites ON favorites.article_id = articles.id").
				Where("favorites.user_id = ? AND articles.status = ?", user.ID, model.ArticleStatusPublished).
				Order("favorites.created_at DESC").
				Offset((page - 1) * pageSize).Limit(pageSize).
				Find(&articles)

		case "comments":
			h.DB.Model(&model.Comment{}).
				Where("user_id = ? AND status = ?", user.ID, model.CommentStatusNormal).
				Count(&total)
			page = clampPage(page, total, pageSize)

			// 查文章标题
			type commentWithTitle struct {
				model.Comment
				ArticleTitle string `json:"article_title"`
			}
			var cwtList []commentWithTitle
			h.DB.Table("comments").
				Select("comments.*, articles.title AS article_title").
				Joins("JOIN articles ON articles.id = comments.article_id").
				Where("comments.user_id = ? AND comments.status = ?", user.ID, model.CommentStatusNormal).
				Order("comments.created_at DESC").
				Offset((page - 1) * pageSize).Limit(pageSize).Find(&cwtList)

			levelTitle := service.GetLevelTitle(h.DB, user.Level)
			c.HTML(http.StatusOK, "user_profile", h.viewData(c, gin.H{
				"Title":          user.Nickname + " 的个人主页",
				"ProfileUser":    &user,
				"LevelTitle":     levelTitle,
				"Tab":            tab,
				"Comments":       cwtList,
				"Page":           page,
				"PageSize":       pageSize,
				"Total":          total,
				"HasNext":        int64(page*pageSize) < total,
				"HasPrev":        page > 1,
			}))
			return

		case "articles":
			// 仅管理员可查看发布的文章
			if !user.IsAdmin() {
				c.String(http.StatusNotFound, "页面不存在")
				return
			}
			h.DB.Model(&model.Article{}).
				Where("author_id = ? AND status = ?", user.ID, model.ArticleStatusPublished).
				Count(&total)
			page = clampPage(page, total, pageSize)

			h.DB.Model(&model.Article{}).Preload("Tags").
				Where("author_id = ? AND status = ?", user.ID, model.ArticleStatusPublished).
				Order("published_at DESC, created_at DESC").
				Offset((page - 1) * pageSize).Limit(pageSize).
				Find(&articles)
		}

		levelTitle := service.GetLevelTitle(h.DB, user.Level)
		c.HTML(http.StatusOK, "user_profile", h.viewData(c, gin.H{
			"Title":       user.Nickname + " 的个人主页",
			"ProfileUser": &user,
			"LevelTitle":  levelTitle,
			"Tab":         tab,
			"Articles":    articles,
			"Page":        page,
			"PageSize":    pageSize,
			"Total":       total,
			"HasNext":     int64(page*pageSize) < total,
			"HasPrev":     page > 1,
		}))
	}
}

// NotificationsPage 当前用户的站内通知列表，打开即标记全部已读
func (h *Handler) NotificationsPage() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.Redirect(http.StatusFound, "/login")
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var total int64
		h.DB.Model(&model.Notification{}).Where("user_id = ?", u.ID).Count(&total)
		page = clampPage(page, total, pageSize)

		type notifyView struct {
			model.Notification
			ActorNickname string `json:"actor_nickname"`
			ActorAvatar   string `json:"actor_avatar"`
			ArticleTitle  string `json:"article_title"`
			ArticleSlug   string `json:"article_slug"`
		}
		var list []notifyView
		h.DB.Table("notifications").
			Select("notifications.*, users.nickname AS actor_nickname, users.avatar AS actor_avatar, articles.title AS article_title, articles.slug AS article_slug").
			Joins("LEFT JOIN users ON users.id = notifications.actor_id").
			Joins("LEFT JOIN articles ON articles.id = notifications.article_id").
			Where("notifications.user_id = ?", u.ID).
			Order("notifications.created_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&list)

		// 拉取后统一标记已读
		h.DB.Model(&model.Notification{}).Where("user_id = ? AND is_read = ?", u.ID, false).Update("is_read", true)

		c.HTML(http.StatusOK, "notifications", h.viewData(c, gin.H{
			"Title":         "我的通知",
			"Notifications": list,
			"Page":          page,
			"PageSize":      pageSize,
			"Total":         total,
			"HasNext":       int64(page*pageSize) < total,
			"HasPrev":       page > 1,
		}))
	}
}

func (h *Handler) resolveWallpaper(site model.SiteSetting) string {
	if !site.EnableWallpaper {
		return ""
	}
	if site.CustomWallpaper != "" {
		return site.CustomWallpaper
	}
	if site.WallpaperAPI != "" {
		return site.WallpaperAPI
	}
	if h.Cfg.Wallpaper.CustomURL != "" {
		return h.Cfg.Wallpaper.CustomURL
	}
	return h.Cfg.Wallpaper.API
}
