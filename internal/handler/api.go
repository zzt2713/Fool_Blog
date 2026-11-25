package handler

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
	"net/http"
)

// APIQQLogin QQ 一键登录（移动端：SDK 已完成 OAuth，直接传 openid）
func (h *Handler) APIQQLogin() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			QQOpenID string `json:"qq_openid"`
			QQToken  string `json:"qq_token"`
			Nickname string `json:"nickname"`
			Avatar   string `json:"avatar"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "参数格式错误"})
			return
		}
		if req.QQOpenID == "" {
			c.JSON(200, gin.H{"code": 1, "msg": "缺少 QQ OpenID"})
			return
		}

		u, err := service.FindOrCreateByQQ(h.DB, req.QQOpenID, req.Nickname, req.Avatar)
		if err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "QQ 登录失败: " + err.Error()})
			return
		}

		// 每日登录经验
		now := time.Now()
		if u.LastLoginAt == nil || u.LastLoginAt.Format("2006-01-02") != now.Format("2006-01-02") {
			go service.GrantExp(h.DB, u.ID, 1, "login")
			h.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("last_login_at", now)
		}

		s := sessions.Default(c)
		s.Set(middleware.SessionUserID, u.ID)
		_ = s.Save()

		levelTitle := service.GetLevelTitle(h.DB, u.Level)
		nextExp := model.NextLevelExp(u.Level)
		c.JSON(200, gin.H{"code": 0, "msg": "ok", "data": gin.H{
			"user": gin.H{
				"id":                  u.ID,
				"username":            u.Username,
				"nickname":            u.Nickname,
				"email":               u.Email,
				"avatar":              u.Avatar,
				"avatar_frame":        u.AvatarFrame,
				"bio":                 u.Bio,
				"role":                u.Role,
				"level":               u.Level,
				"exp":                 u.Exp,
				"level_title":         levelTitle,
				"next_exp":            nextExp,
				"consecutive_check_in": u.ConsecutiveCheckIn,
				"created_at":          u.CreatedAt,
			},
		}})
	}
}

// APILogin 账号登录
func (h *Handler) APILogin() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "参数格式错误"})
			return
		}
		u, err := service.Authenticate(h.DB, strings.TrimSpace(req.Username), req.Password)
		if err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": err.Error()})
			return
		}
		now := time.Now()
		if u.LastLoginAt == nil || u.LastLoginAt.Format("2006-01-02") != now.Format("2006-01-02") {
			go service.GrantExp(h.DB, u.ID, 1, "login")
			h.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("last_login_at", now)
		}
		s := sessions.Default(c)
		s.Set(middleware.SessionUserID, u.ID)
		_ = s.Save()

		levelTitle := service.GetLevelTitle(h.DB, u.Level)
		nextExp := model.NextLevelExp(u.Level)
		c.JSON(200, gin.H{"code": 0, "msg": "ok", "data": gin.H{
			"user": gin.H{
				"id":                  u.ID,
				"username":            u.Username,
				"nickname":            u.Nickname,
				"email":               u.Email,
				"avatar":              u.Avatar,
				"avatar_frame":        u.AvatarFrame,
				"bio":                 u.Bio,
				"role":                u.Role,
				"level":               u.Level,
				"exp":                 u.Exp,
				"level_title":         levelTitle,
				"next_exp":            nextExp,
				"consecutive_check_in": u.ConsecutiveCheckIn,
				"created_at":          u.CreatedAt,
			},
		}})
	}
}

// APIRegister 注册
func (h *Handler) APIRegister() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
			Nickname string `json:"nickname"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "参数格式错误"})
			return
		}
		u, err := service.Register(h.DB, strings.TrimSpace(req.Username), req.Password, strings.TrimSpace(req.Nickname), "")
		if err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": err.Error()})
			return
		}
		s := sessions.Default(c)
		s.Set(middleware.SessionUserID, u.ID)
		_ = s.Save()
		go service.GrantExp(h.DB, u.ID, 5, "register")

		c.JSON(200, gin.H{"code": 0, "msg": "注册成功", "data": gin.H{
			"user": gin.H{"id": u.ID, "username": u.Username, "nickname": u.Nickname},
		}})
	}
}

// APIVersion 版本检查
func (h *Handler) APIVersion() gin.HandlerFunc {
	return func(c *gin.Context) {
		var site model.SiteSetting
		h.DB.First(&site)
		c.JSON(200, gin.H{
			"code": 0,
			"data": gin.H{
				"latest_version": h.Cfg.Update.LatestVersion,
				"download_url":   h.Cfg.Update.DownloadURL,
				"update_notes":   h.Cfg.Update.UpdateNotes,
				"default_cover":  site.DefaultCover,
			},
		})
	}
}

// articleUserStatus 批量查询当前用户对文章列表的点赞/收藏状态
func (h *Handler) articleUserStatus(c *gin.Context, articleIDs []uint) (likedIDs, favIDs map[uint]bool) {
	likedIDs = make(map[uint]bool)
	favIDs = make(map[uint]bool)
	u := middleware.CurrentUser(c)
	if u == nil || len(articleIDs) == 0 {
		return
	}
	var lIDs []uint
	h.DB.Model(&model.ArticleLike{}).Where("user_id = ? AND article_id IN ?", u.ID, articleIDs).Pluck("article_id", &lIDs)
	for _, id := range lIDs {
		likedIDs[id] = true
	}
	var fIDs []uint
	h.DB.Model(&model.Favorite{}).Where("user_id = ? AND article_id IN ?", u.ID, articleIDs).Pluck("article_id", &fIDs)
	for _, id := range fIDs {
		favIDs[id] = true
	}
	return
}

// APIArticles 文章列表
func (h *Handler) APIArticles() gin.HandlerFunc {
	return func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 10
		// 与 /posts 同口径：排除 AI 发布文章，避免 AI 内容混进用户列表
		var total int64
		service.ExcludeAI(h.DB.Model(&model.Article{}).
			Where("status = ? AND pin_hidden = ?", model.ArticleStatusPublished, false)).Count(&total)
		if lastPage := (int(total) + pageSize - 1) / pageSize; page > lastPage && lastPage > 0 {
			page = lastPage
		}
		var articles []model.Article
		service.ExcludeAI(h.DB.Preload("Author").Preload("Tags").
			Where("status = ? AND pin_hidden = ?", model.ArticleStatusPublished, false)).
			Order("is_top DESC, pin_bottom ASC, display_time DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)

		// 批量查询当前用户的点赞/收藏状态
		articleIDs := make([]uint, len(articles))
		for i, a := range articles {
			articleIDs[i] = a.ID
		}
		likedIDs, favIDs := h.articleUserStatus(c, articleIDs)

		result := make([]gin.H, len(articles))
		for i, a := range articles {
			tags := make([]gin.H, len(a.Tags))
			for j, t := range a.Tags {
				tags[j] = gin.H{"id": t.ID, "name": t.Name}
			}
			author := gin.H{}
			if a.Author != nil {
				author = gin.H{"id": a.Author.ID, "nickname": a.Author.Nickname, "avatar": a.Author.Avatar, "avatar_frame": a.Author.AvatarFrame, "level": a.Author.Level, "level_title": model.GetLevelTitleFromMap(a.Author.Level), "is_admin": a.Author.IsAdmin(), "is_super_admin": a.Author.IsSuperAdmin()}
			}
			result[i] = gin.H{
				"id": a.ID, "slug": a.Slug, "title": a.Title, "summary": a.Summary,
				"cover": a.Cover, "is_top": a.IsTop, "is_recommended": a.IsRecommended,
				"like_count": a.LikeCount, "comment_count": a.CommentCount, "view_count": a.ViewCount,
				"liked": likedIDs[a.ID], "favorited": favIDs[a.ID],
				"author": author, "tags": tags,
				"created_at": a.CreatedAt, "published_at": a.PublishedAt,
			}
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{
			"articles": result, "page": page, "total": total, "has_next": int64(page*pageSize) < total,
		}})
	}
}

// APIArticleDetail 文章详情
func (h *Handler) APIArticleDetail() gin.HandlerFunc {
	return func(c *gin.Context) {
		slug := c.Param("slug")
		var article model.Article
		if err := h.DB.Preload("Author").Preload("Tags").Where("status = ?", model.ArticleStatusPublished).
			Where("slug = ? OR id = ?", slug, slug).First(&article).Error; err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "文章不存在"})
			return
		}
		if rendered, err := service.RenderMarkdown(article.ContentMD); err == nil {
			article.ContentHTML = rendered
		}
		tags := make([]gin.H, len(article.Tags))
		for i, t := range article.Tags {
			tags[i] = gin.H{"id": t.ID, "name": t.Name}
		}
		author := gin.H{}
		if article.Author != nil {
			author = gin.H{"id": article.Author.ID, "nickname": article.Author.Nickname, "avatar": article.Author.Avatar, "avatar_frame": article.Author.AvatarFrame, "level": article.Author.Level, "level_title": model.GetLevelTitleFromMap(article.Author.Level), "is_admin": article.Author.IsAdmin(), "is_super_admin": article.Author.IsSuperAdmin()}
		}
		// 检查当前用户的点赞和收藏状态
		liked := false
		favorited := false
		if u := middleware.CurrentUser(c); u != nil {
			var likeCount int64
			h.DB.Model(&model.ArticleLike{}).Where("article_id = ? AND user_id = ?", article.ID, u.ID).Count(&likeCount)
			liked = likeCount > 0
			var favCount int64
			h.DB.Model(&model.Favorite{}).Where("article_id = ? AND user_id = ?", article.ID, u.ID).Count(&favCount)
			favorited = favCount > 0
		}
		aiReviewRendered := ""
		if article.AIReview != "" {
			aiReviewRendered, _ = service.RenderAIReview(article.AIReview)
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{
			"id": article.ID, "slug": article.Slug, "title": article.Title,
			"content_html": article.ContentHTML, "ai_review": article.AIReview, "ai_review_rendered": aiReviewRendered, "cover": article.Cover,
			"like_count": article.LikeCount, "comment_count": article.CommentCount, "view_count": article.ViewCount,
			"liked": liked, "favorited": favorited,
			"author": author, "tags": tags,
			"created_at": article.CreatedAt, "published_at": article.PublishedAt,
		}})
	}
}

// APIArticleLike 文章点赞（toggle 模式：已点赞再点 = 取消）
func (h *Handler) APIArticleLike() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			// 未登录时静默返回 code:1（避免闪退）
			c.JSON(200, gin.H{"code": 401, "msg": "请先登录"})
			return
		}
		id := c.Param("id")
		var a model.Article
		if err := h.DB.First(&a, id).Error; err != nil {
			// 文章不存在时静默返回 code:1（避免闪退）
			c.JSON(200, gin.H{"code": 404, "msg": "文章不存在"})
			return
		}
		var count int64
		h.DB.Model(&model.ArticleLike{}).Where("article_id = ? AND user_id = ?", a.ID, u.ID).Count(&count)
		if count > 0 {
			// 已点赞 → 取消点赞
			h.DB.Where("article_id = ? AND user_id = ?", a.ID, u.ID).Delete(&model.ArticleLike{})
			var realCount int64
			h.DB.Model(&model.ArticleLike{}).Where("article_id = ?", a.ID).Count(&realCount)
			h.DB.Model(&a).UpdateColumn("like_count", int(realCount))
			c.JSON(200, gin.H{"code": 0, "msg": "ok", "data": gin.H{"like_count": int(realCount), "liked": false}})
			return
		}
		// 未点赞 → 点赞
		h.DB.Create(&model.ArticleLike{ArticleID: a.ID, UserID: u.ID})
		var realCount int64
		h.DB.Model(&model.ArticleLike{}).Where("article_id = ?", a.ID).Count(&realCount)
		h.DB.Model(&a).UpdateColumn("like_count", int(realCount))
		if a.AuthorID > 0 && a.AuthorID != u.ID {
			go service.GrantExp(h.DB, a.AuthorID, 3, "article_liked")
			go service.Notify(h.DB, a.AuthorID, u.ID, model.NotifyArticleLiked, a.ID, 0)
		}
		c.JSON(200, gin.H{"code": 0, "msg": "ok", "data": gin.H{"like_count": int(realCount), "liked": true}})
	}
}

// APIArticleFavorite 收藏
func (h *Handler) APIArticleFavorite() gin.HandlerFunc {
	return h.FavoriteArticle()
}

// APITags 标签列表
func (h *Handler) APITags() gin.HandlerFunc {
	return func(c *gin.Context) {
		var tags []model.Tag
		h.DB.Order("name").Find(&tags)

		type tagCount struct {
			TagID uint
			Count int64
		}
		var tcList []tagCount
		h.DB.Table("article_tags").
			Select("tag_id, COUNT(*) AS count").
			Joins("JOIN articles ON articles.id = article_tags.article_id").
			Where("articles.status = ? AND articles.pin_hidden = ?", model.ArticleStatusPublished, false).
			Group("tag_id").
			Find(&tcList)
		tagCounts := make(map[uint]int64)
		for _, t := range tcList {
			tagCounts[t.TagID] = t.Count
		}

		result := make([]gin.H, len(tags))
		for i, t := range tags {
			result[i] = gin.H{"id": t.ID, "name": t.Name, "count": tagCounts[t.ID]}
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{"tags": result}})
	}
}

// APITagArticles 标签下文章
func (h *Handler) APITagArticles() gin.HandlerFunc {
	return func(c *gin.Context) {
		tagID, _ := strconv.Atoi(c.Param("id"))
		if tagID == 0 {
			c.JSON(200, gin.H{"code": 1, "msg": "标签ID错误"})
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 10
		// 与 /posts、/archive 同口径：排除 AI 发布文章
		var total int64
		service.ExcludeAI(h.DB.Model(&model.Article{}).
			Joins("JOIN article_tags at ON at.article_id = articles.id").
			Where("at.tag_id = ? AND articles.status = ? AND articles.pin_hidden = ?", tagID, model.ArticleStatusPublished, false)).
			Count(&total)
		if lastPage := (int(total) + pageSize - 1) / pageSize; page > lastPage && lastPage > 0 {
			page = lastPage
		}
		var articles []model.Article
		service.ExcludeAI(h.DB.Preload("Author").
			Joins("JOIN article_tags at ON at.article_id = articles.id").
			Where("at.tag_id = ? AND articles.status = ? AND articles.pin_hidden = ?", tagID, model.ArticleStatusPublished, false)).
			Order("articles.created_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)

		articleIDs := make([]uint, len(articles))
		for i, a := range articles {
			articleIDs[i] = a.ID
		}
		likedIDs, favIDs := h.articleUserStatus(c, articleIDs)

		result := make([]gin.H, len(articles))
		for i, a := range articles {
			author := gin.H{}
			if a.Author != nil {
				author = gin.H{"id": a.Author.ID, "nickname": a.Author.Nickname, "avatar": a.Author.Avatar, "avatar_frame": a.Author.AvatarFrame, "level": a.Author.Level, "level_title": model.GetLevelTitleFromMap(a.Author.Level), "is_admin": a.Author.IsAdmin(), "is_super_admin": a.Author.IsSuperAdmin()}
			}
			result[i] = gin.H{
				"id": a.ID, "slug": a.Slug, "title": a.Title, "summary": a.Summary,
				"cover": a.Cover, "is_top": a.IsTop, "is_recommended": a.IsRecommended,
				"like_count": a.LikeCount, "comment_count": a.CommentCount, "view_count": a.ViewCount,
				"liked": likedIDs[a.ID], "favorited": favIDs[a.ID],
				"author": author,
				"created_at": a.CreatedAt, "published_at": a.PublishedAt,
			}
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{
			"articles": result, "page": page, "total": total, "has_next": int64(page*pageSize) < total,
		}})
	}
}

// APIGuestbook 留言列表
func (h *Handler) APIGuestbook() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == "POST" {
			u := middleware.CurrentUser(c)
			if u == nil {
				c.JSON(200, gin.H{"code": 1, "msg": "未登录"})
				return
			}
			var req struct {
				Content string `json:"content"`
			}
			if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Content) == "" {
				c.JSON(200, gin.H{"code": 1, "msg": "内容不能为空"})
				return
			}
			msg := &model.Message{
				UserID: u.ID, Nickname: u.Nickname, Content: strings.TrimSpace(req.Content),
				IP: c.ClientIP(), Status: model.MessageStatusNormal, CreatedAt: time.Now(), UpdatedAt: time.Now(),
			}
			h.DB.Create(msg)
			go service.GrantExp(h.DB, u.ID, 1, "guestbook")
			c.JSON(200, gin.H{"code": 0, "msg": "留言成功"})
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20
		var total int64
		h.DB.Model(&model.Message{}).Where("status = ?", model.MessageStatusNormal).Count(&total)
		if lastPage := (int(total) + pageSize - 1) / pageSize; page > lastPage && lastPage > 0 {
			page = lastPage
		}
		var messages []model.Message
		h.DB.Preload("User").Where("status = ?", model.MessageStatusNormal).
			Order("created_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&messages)
		result := make([]gin.H, len(messages))
		for i, m := range messages {
			user := gin.H{}
			if m.User != nil {
				user = gin.H{"id": m.User.ID, "nickname": m.User.Nickname, "avatar": m.User.Avatar, "avatar_frame": m.User.AvatarFrame, "level": m.User.Level, "level_title": model.GetLevelTitleFromMap(m.User.Level), "is_admin": m.User.IsAdmin(), "is_super_admin": m.User.IsSuperAdmin()}
			}
			result[i] = gin.H{"id": m.ID, "nickname": m.Nickname, "content": m.Content, "user": user, "created_at": m.CreatedAt}
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{
			"messages": result, "page": page, "total": total, "has_next": int64(page*pageSize) < total,
		}})
	}
}

// APIMe 当前用户信息
func (h *Handler) APIMe() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(200, gin.H{"code": 1, "msg": "未登录"})
			return
		}
		levelTitle := service.GetLevelTitle(h.DB, u.Level)
		nextExp := model.NextLevelExp(u.Level)
		var prevExp int
		if th, ok := model.LevelThresholds[u.Level]; ok {
			prevExp = th
		}
		checkedInToday := false
		if u.LastCheckInAt != nil && u.LastCheckInAt.Format("2006-01-02") == time.Now().Format("2006-01-02") {
			checkedInToday = true
		}
		var expLogs []model.ExpLog
		h.DB.Where("user_id = ?", u.ID).Order("created_at DESC").Limit(20).Find(&expLogs)
		c.JSON(200, gin.H{"code": 0, "data": gin.H{
			"user": gin.H{
				"id": u.ID, "username": u.Username, "nickname": u.Nickname, "email": u.Email,
				"avatar": u.Avatar, "avatar_frame": u.AvatarFrame, "bio": u.Bio,
				"role": u.Role, "level": u.Level, "exp": u.Exp,
				"level_title": levelTitle, "next_exp": nextExp, "prev_exp": prevExp,
				"is_admin": u.IsAdmin(), "is_super_admin": u.IsSuperAdmin(),
				"checked_in_today":    checkedInToday,
				"consecutive_check_in": u.ConsecutiveCheckIn,
				"created_at":          u.CreatedAt,
			},
			"exp_logs": expLogs,
		}})
	}
}

// APICheckIn 签到
func (h *Handler) APICheckIn() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(200, gin.H{"code": 1, "msg": "未登录"})
			return
		}
		now := time.Now()
		if u.LastCheckInAt != nil && u.LastCheckInAt.Format("2006-01-02") == now.Format("2006-01-02") {
			c.JSON(200, gin.H{"code": 1, "msg": "今天已签到"})
			return
		}
		// 按自然日判断，跨月（10-31 → 11-01）也能正确接上
		consecutive := 1
		if u.LastCheckInAt != nil && isNextDay(*u.LastCheckInAt, now) {
			consecutive = u.ConsecutiveCheckIn + 1
		}
		h.DB.Model(u).Updates(map[string]any{
			"last_check_in_at":    now,
			"consecutive_check_in": consecutive,
		})
		// 基础经验：连续天数，上限7
		expAmount := consecutive
		if expAmount > 7 {
			expAmount = 7
		}
		service.GrantExp(h.DB, u.ID, expAmount, "checkin")
		// 首次里程碑额外奖励
		milestones := map[int]int{3: 3, 7: 7, 14: 14, 30: 30}
		if bonus, ok := milestones[consecutive]; ok {
			service.GrantExp(h.DB, u.ID, bonus, "checkin_streak_"+strconv.Itoa(consecutive))
		}
		c.JSON(200, gin.H{"code": 0, "msg": "签到成功 +"+strconv.Itoa(expAmount)+" EXP", "data": gin.H{
			"consecutive_check_in": consecutive, "exp_granted": expAmount,
		}})
	}
}

// APIArticleComment 评论
func (h *Handler) APIArticleComment() gin.HandlerFunc {
	return h.PostComment()
}

// APICommentLike 评论点赞
func (h *Handler) APICommentLike() gin.HandlerFunc {
	return h.LikeComment()
}

// APILogout 退出登录
func (h *Handler) APILogout() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := sessions.Default(c)
		s.Clear()
		_ = s.Save()
		c.JSON(200, gin.H{"code": 0, "msg": "已退出"})
	}
}

// APIArticleComments 文章评论列表
func (h *Handler) APIArticleComments() gin.HandlerFunc {
	return func(c *gin.Context) {
		slug := c.Param("slug")
		var article model.Article
		if err := h.DB.Where("slug = ? OR id = ?", slug, slug).First(&article).Error; err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "文章不存在"})
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20
		sortOrder := c.DefaultQuery("sort", "new")

		var total int64
		h.DB.Model(&model.Comment{}).Where("article_id = ? AND status = ?", article.ID, model.CommentStatusNormal).Count(&total)

		var comments []model.Comment
		orderClause := "created_at ASC"
		if sortOrder == "hot" {
			orderClause = "like_count DESC, created_at DESC"
		}
		h.DB.Preload("User").Preload("Parent.User").
			Where("article_id = ? AND status = ?", article.ID, model.CommentStatusNormal).
			Order(orderClause).
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&comments)

		// 加载当前用户对本页评论的点赞状态（只查当前页的 comment_id）
		commentLikedMap := make(map[uint]bool)
		if u := middleware.CurrentUser(c); u != nil && len(comments) > 0 {
			var commentIDs []uint
			for _, cm := range comments {
				commentIDs = append(commentIDs, cm.ID)
			}
			var likedIDs []uint
			h.DB.Model(&model.CommentLike{}).Where("user_id = ? AND comment_id IN ?", u.ID, commentIDs).Pluck("comment_id", &likedIDs)
			for _, id := range likedIDs {
				commentLikedMap[id] = true
			}
		}

		// 构建评论树，展平为带深度的列表
		type CommentItem struct {
			Comment  model.Comment `json:"comment"`
			Depth    int           `json:"depth"`
			Liked    bool          `json:"liked"`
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
				flatList = append(flatList, CommentItem{Comment: cm, Depth: depth, Liked: commentLikedMap[cm.ID]})
				flatten(childrenMap[cm.ID], depth+1)
			}
		}
		flatten(rootComments, 0)

		result := make([]gin.H, len(flatList))
		for i, item := range flatList {
			userInfo := gin.H{}
			if item.Comment.User != nil {
				userInfo = gin.H{"id": item.Comment.User.ID, "nickname": item.Comment.User.Nickname, "avatar": item.Comment.User.Avatar, "avatar_frame": item.Comment.User.AvatarFrame, "level": item.Comment.User.Level, "level_title": model.GetLevelTitleFromMap(item.Comment.User.Level), "is_admin": item.Comment.User.IsAdmin(), "is_super_admin": item.Comment.User.IsSuperAdmin()}
			}
			parentInfo := gin.H{}
			if item.Comment.Parent != nil {
				parentInfo = gin.H{"id": item.Comment.Parent.ID, "content": item.Comment.Parent.Content}
				if item.Comment.Parent.User != nil {
					parentInfo["nickname"] = item.Comment.Parent.User.Nickname
				}
			}
			result[i] = gin.H{
				"id":         item.Comment.ID,
				"article_id": item.Comment.ArticleID,
				"user":       userInfo,
				"parent_id":  item.Comment.ParentID,
				"parent":     parentInfo,
				"content":    item.Comment.Content,
				"like_count": item.Comment.LikeCount,
				"liked":      item.Liked,
				"depth":      item.Depth,
				"created_at": item.Comment.CreatedAt,
			}
		}

		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{
			"comments": result,
			"page":     page,
			"total":    total,
			"has_next": int64(page*pageSize) < total,
		}})
	}
}

// APIUserFavorites 用户收藏的文章列表
func (h *Handler) APIUserFavorites() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var user model.User
		if err := h.DB.First(&user, id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"code": 1, "msg": "用户不存在"})
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var total int64
		h.DB.Model(&model.Article{}).
			Joins("JOIN favorites ON favorites.article_id = articles.id").
			Where("favorites.user_id = ? AND articles.status = ?", user.ID, model.ArticleStatusPublished).
			Count(&total)

		if lastPage := (int(total) + pageSize - 1) / pageSize; page > lastPage && lastPage > 0 {
			page = lastPage
		}

		var articles []model.Article
		h.DB.Preload("Tags").
			Joins("JOIN favorites ON favorites.article_id = articles.id").
			Where("favorites.user_id = ? AND articles.status = ?", user.ID, model.ArticleStatusPublished).
			Order("favorites.created_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).
			Find(&articles)

		articleIDs := make([]uint, len(articles))
		for i, a := range articles {
			articleIDs[i] = a.ID
		}
		likedIDs, favIDs := h.articleUserStatus(c, articleIDs)

		result := make([]gin.H, len(articles))
		for i, a := range articles {
			tags := make([]gin.H, len(a.Tags))
			for j, t := range a.Tags {
				tags[j] = gin.H{"id": t.ID, "name": t.Name}
			}
			result[i] = gin.H{
				"id": a.ID, "slug": a.Slug, "title": a.Title,
				"like_count": a.LikeCount, "comment_count": a.CommentCount, "view_count": a.ViewCount,
				"liked": likedIDs[a.ID], "favorited": favIDs[a.ID],
				"tags": tags, "created_at": a.CreatedAt,
			}
		}

		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{
			"articles": result, "page": page, "total": total, "has_next": int64(page*pageSize) < total,
		}})
	}
}

// APIUserComments 用户的评论列表
func (h *Handler) APIUserComments() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var user model.User
		if err := h.DB.First(&user, id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"code": 1, "msg": "用户不存在"})
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var total int64
		h.DB.Model(&model.Comment{}).
			Where("user_id = ? AND status = ?", user.ID, model.CommentStatusNormal).
			Count(&total)

		if lastPage := (int(total) + pageSize - 1) / pageSize; page > lastPage && lastPage > 0 {
			page = lastPage
		}

		type commentWithTitle struct {
			model.Comment
			ArticleTitle string `json:"article_title"`
			ArticleSlug  string `json:"article_slug"`
		}
		var cwtList []commentWithTitle
		h.DB.Table("comments").
			Select("comments.*, articles.title AS article_title, articles.slug AS article_slug").
			Joins("JOIN articles ON articles.id = comments.article_id").
			Where("comments.user_id = ? AND comments.status = ?", user.ID, model.CommentStatusNormal).
			Order("comments.created_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&cwtList)

		result := make([]gin.H, len(cwtList))
		for i, cwt := range cwtList {
			result[i] = gin.H{
				"id":            cwt.ID,
				"article_id":    cwt.ArticleID,
				"article_title": cwt.ArticleTitle,
				"article_slug":  cwt.ArticleSlug,
				"content":       cwt.Content,
				"like_count":    cwt.LikeCount,
				"created_at":    cwt.CreatedAt,
			}
		}

		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{
			"comments": result, "page": page, "total": total, "has_next": int64(page*pageSize) < total,
		}})
	}
}

// APIUserUpdate 更新个人资料（JSON）
func (h *Handler) APIUserUpdate() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(200, gin.H{"code": 1, "msg": "未登录"})
			return
		}
		var req struct {
			Nickname string `json:"nickname"`
			Email    string `json:"email"`
			Bio      string `json:"bio"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "参数格式错误"})
			return
		}
		updates := map[string]any{"updated_at": time.Now()}
		if strings.TrimSpace(req.Nickname) != "" {
			updates["nickname"] = strings.TrimSpace(req.Nickname)
		}
		updates["email"] = strings.TrimSpace(req.Email)
		updates["bio"] = strings.TrimSpace(req.Bio)

		h.DB.Model(&model.User{}).Where("id = ?", u.ID).Updates(updates)

		if strings.TrimSpace(req.Nickname) != "" && u.Nickname == "" {
			var cnt int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ?", u.ID, "profile_nickname").Count(&cnt)
			if cnt == 0 {
				service.GrantExp(h.DB, u.ID, 3, "profile_nickname")
			}
		}
		if strings.TrimSpace(req.Bio) != "" && u.Bio == "" {
			var cnt int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ?", u.ID, "profile_bio").Count(&cnt)
			if cnt == 0 {
				service.GrantExp(h.DB, u.ID, 3, "profile_bio")
			}
		}

		h.DB.First(u, u.ID)
		levelTitle := service.GetLevelTitle(h.DB, u.Level)
		nextExp := model.NextLevelExp(u.Level)
		var prevExp int
		if th, ok := model.LevelThresholds[u.Level]; ok {
			prevExp = th
		}
		checkedInToday := false
		if u.LastCheckInAt != nil && u.LastCheckInAt.Format("2006-01-02") == time.Now().Format("2006-01-02") {
			checkedInToday = true
		}
		c.JSON(200, gin.H{"code": 0, "msg": "保存成功", "data": gin.H{
			"user": gin.H{
				"id": u.ID, "username": u.Username, "nickname": u.Nickname, "email": u.Email,
				"avatar": u.Avatar, "avatar_frame": u.AvatarFrame, "bio": u.Bio,
				"role": u.Role, "level": u.Level, "exp": u.Exp,
				"level_title": levelTitle, "next_exp": nextExp, "prev_exp": prevExp,
				"is_admin": u.IsAdmin(), "is_super_admin": u.IsSuperAdmin(),
				"checked_in_today":    checkedInToday,
				"consecutive_check_in": u.ConsecutiveCheckIn,
				"created_at":          u.CreatedAt,
			},
		}})
	}
}

// APIUserProfile 获取用户公开信息
func (h *Handler) APIUserProfile() gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseUint(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "参数错误"})
			return
		}
		var u model.User
		if err := h.DB.First(&u, id).Error; err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "用户不存在"})
			return
		}
		levelTitle := service.GetLevelTitle(h.DB, u.Level)
		nextExp := model.NextLevelExp(u.Level)
		var prevExp int
		if th, ok := model.LevelThresholds[u.Level]; ok {
			prevExp = th
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{
			"id": u.ID, "nickname": u.Nickname, "avatar": u.Avatar,
			"avatar_frame": u.AvatarFrame, "bio": u.Bio,
			"level": u.Level, "level_title": levelTitle, "exp": u.Exp,
			"next_exp": nextExp, "prev_exp": prevExp,
			"role": u.Role, "is_admin": u.IsAdmin(), "is_super_admin": u.IsSuperAdmin(),
			"created_at": u.CreatedAt,
		}})
	}
}

// APIUpdates 检查是否有新内容（文章、留言）
func (h *Handler) APIUpdates() gin.HandlerFunc {
	return func(c *gin.Context) {
		var latestArticle model.Article
		h.DB.Where("status = ?", model.ArticleStatusPublished).
			Order("display_time DESC").First(&latestArticle)

		var latestMessage model.Message
		h.DB.Where("status = ?", 0).
			Order("created_at DESC").First(&latestMessage)

		var articleCount int64
		h.DB.Model(&model.Article{}).Where("status = ?", model.ArticleStatusPublished).Count(&articleCount)

		var messageCount int64
		h.DB.Model(&model.Message{}).Where("status = ?", 0).Count(&messageCount)

		latestArticleAt := latestArticle.CreatedAt
		if latestArticle.PublishedAt != nil && latestArticle.PublishedAt.After(latestArticleAt) {
			latestArticleAt = *latestArticle.PublishedAt
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{
			"latest_article_at": latestArticleAt,
			"latest_message_at": latestMessage.CreatedAt,
			"article_count":     articleCount,
			"message_count":     messageCount,
		}})
	}
}

// APIUserArticles 获取用户发布的文章
func (h *Handler) APIUserArticles() gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseUint(c.Param("id"), 10, 64)
		if err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "参数错误"})
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		pageSize := 10
		offset := (page - 1) * pageSize

		var total int64
		h.DB.Model(&model.Article{}).Where("author_id = ?", id).Count(&total)

		var articles []model.Article
		h.DB.Where("author_id = ?", id).
			Order("created_at DESC").
			Offset(offset).Limit(pageSize).
			Preload("Author").Preload("Tags").
			Find(&articles)

		articleIDs := make([]uint, len(articles))
		for i, a := range articles {
			articleIDs[i] = a.ID
		}
		likedIDs, favIDs := h.articleUserStatus(c, articleIDs)

		result := make([]gin.H, len(articles))
		for i, a := range articles {
			tags := make([]gin.H, len(a.Tags))
			for j, t := range a.Tags {
				tags[j] = gin.H{"id": t.ID, "name": t.Name}
			}
			author := gin.H{}
			if a.Author != nil {
				author = gin.H{"id": a.Author.ID, "nickname": a.Author.Nickname, "avatar": a.Author.Avatar, "avatar_frame": a.Author.AvatarFrame, "level": a.Author.Level, "level_title": model.GetLevelTitleFromMap(a.Author.Level), "is_admin": a.Author.IsAdmin(), "is_super_admin": a.Author.IsSuperAdmin()}
			}
			result[i] = gin.H{
				"id": a.ID, "slug": a.Slug, "title": a.Title, "summary": a.Summary,
				"cover": a.Cover, "like_count": a.LikeCount, "comment_count": a.CommentCount,
				"view_count": a.ViewCount, "liked": likedIDs[a.ID], "favorited": favIDs[a.ID],
				"author": author, "tags": tags,
				"created_at": a.CreatedAt,
			}
		}
		if result == nil {
			result = []gin.H{}
		}
		c.JSON(200, gin.H{
			"code": 0,
			"data": gin.H{
				"articles": result,
				"page":     page,
				"has_next": int64(offset+pageSize) < total,
			},
		})
	}
}

// APINotifications 通知列表（JSON）
func (h *Handler) APINotifications() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "未登录"})
			return
		}
		type notifyItem struct {
			ID           uint      `json:"id"`
			Type         string    `json:"type"`
			ActorID      uint      `json:"actor_id"`
			ActorNickname string   `json:"actor_nickname"`
			ActorAvatar  string    `json:"actor_avatar"`
			ArticleID    uint      `json:"article_id"`
			ArticleTitle string    `json:"article_title"`
			ArticleSlug  string    `json:"article_slug"`
			IsRead       bool      `json:"is_read"`
			CreatedAt    time.Time `json:"created_at"`
		}
		var notifications []model.Notification
		h.DB.Where("user_id = ?", u.ID).Order("created_at DESC").Limit(50).Find(&notifications)

		// 批量查询触发者
		actorIDs := make([]uint, 0)
		articleIDs := make([]uint, 0)
		for _, n := range notifications {
			if n.ActorID > 0 {
				actorIDs = append(actorIDs, n.ActorID)
			}
			if n.ArticleID > 0 {
				articleIDs = append(articleIDs, n.ArticleID)
			}
		}
		actorMap := make(map[uint]model.User)
		if len(actorIDs) > 0 {
			var actors []model.User
			h.DB.Where("id IN ?", actorIDs).Find(&actors)
			for _, a := range actors {
				actorMap[a.ID] = a
			}
		}
		articleMap := make(map[uint]model.Article)
		if len(articleIDs) > 0 {
			var articles []model.Article
			h.DB.Where("id IN ?", articleIDs).Find(&articles)
			for _, a := range articles {
				articleMap[a.ID] = a
			}
		}

		var result []notifyItem
		for _, n := range notifications {
			item := notifyItem{
				ID:        n.ID,
				Type:      n.Type,
				ActorID:   n.ActorID,
				ArticleID: n.ArticleID,
				IsRead:    n.IsRead,
				CreatedAt: n.CreatedAt,
			}
			if actor, ok := actorMap[n.ActorID]; ok {
				item.ActorNickname = actor.Nickname
				item.ActorAvatar = actor.Avatar
			}
			if article, ok := articleMap[n.ArticleID]; ok {
				item.ArticleTitle = article.Title
				item.ArticleSlug = article.Slug
			}
			result = append(result, item)
		}

		unreadCount := service.CountUnread(h.DB, u.ID)
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{
			"notifications": result,
			"unread_count":  unreadCount,
		}})
	}
}

// APIUnreadCount 未读通知计数（不标记已读）
func (h *Handler) APIUnreadCount() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(200, gin.H{"code": 401, "msg": "未登录"})
			return
		}
		count := service.CountUnread(h.DB, u.ID)
		c.JSON(200, gin.H{"code": 0, "data": gin.H{"unread_count": count}})
	}
}

// APIMarkNotificationsRead 标记所有通知为已读
func (h *Handler) APIMarkNotificationsRead() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "未登录"})
			return
		}
		h.DB.Model(&model.Notification{}).Where("user_id = ? AND is_read = ?", u.ID, false).Update("is_read", true)
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok"})
	}
}

// APISearchArticles 搜索文章
func (h *Handler) APISearchArticles() gin.HandlerFunc {
	return func(c *gin.Context) {
		q := strings.TrimSpace(c.Query("q"))
		if q == "" {
			c.JSON(200, gin.H{"code": 0, "data": gin.H{"articles": []gin.H{}, "total": 0}})
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 10
		like := "%" + q + "%"
		var total int64
		h.DB.Model(&model.Article{}).Where("status = ? AND pin_hidden = ? AND (title LIKE ? OR summary LIKE ?)",
			model.ArticleStatusPublished, false, like, like).Count(&total)
		var articles []model.Article
		h.DB.Preload("Author").Preload("Tags").
			Where("status = ? AND pin_hidden = ? AND (title LIKE ? OR summary LIKE ?)",
				model.ArticleStatusPublished, false, like, like).
			Order("is_top DESC, display_time DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&articles)

		articleIDs := make([]uint, len(articles))
		for i, a := range articles {
			articleIDs[i] = a.ID
		}
		likedIDs, favIDs := h.articleUserStatus(c, articleIDs)

		result := make([]gin.H, len(articles))
		for i, a := range articles {
			tags := make([]gin.H, len(a.Tags))
			for j, t := range a.Tags {
				tags[j] = gin.H{"id": t.ID, "name": t.Name}
			}
			author := gin.H{}
			if a.Author != nil {
				author = gin.H{"id": a.Author.ID, "nickname": a.Author.Nickname, "avatar": a.Author.Avatar}
			}
			result[i] = gin.H{
				"id": a.ID, "slug": a.Slug, "title": a.Title, "summary": a.Summary,
				"cover": a.Cover, "like_count": a.LikeCount, "comment_count": a.CommentCount,
				"view_count": a.ViewCount, "liked": likedIDs[a.ID], "favorited": favIDs[a.ID],
				"author": author, "tags": tags,
				"created_at": a.CreatedAt, "published_at": a.PublishedAt,
			}
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{
			"articles": result, "total": total, "page": page, "has_next": int64(page*pageSize) < total,
		}})
	}
}

// APIReadHistory 阅读历史
func (h *Handler) APIReadHistory() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(200, gin.H{"code": 401, "msg": "未登录"})
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 10
		// 按文章去重，取最新阅读时间
		var total int64
		h.DB.Model(&model.ReadRecord{}).Where("user_id = ?", u.ID).
			Select("article_id").Group("article_id").Count(&total)
		var records []model.ReadRecord
		h.DB.Where("user_id = ? AND id IN (SELECT MAX(id) FROM read_records WHERE user_id = ? GROUP BY article_id)",
			u.ID, u.ID).
			Order("read_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&records)

		articleIDs := make([]uint, 0, len(records))
		for _, r := range records {
			if r.ArticleID > 0 {
				articleIDs = append(articleIDs, r.ArticleID)
			}
		}
		articleMap := make(map[uint]model.Article)
		if len(articleIDs) > 0 {
			var articles []model.Article
			h.DB.Preload("Author").Preload("Tags").Where("id IN ?", articleIDs).Find(&articles)
			for _, a := range articles {
				articleMap[a.ID] = a
			}
		}

		type readItem struct {
			ID          uint      `json:"id"`
			Slug        string    `json:"slug"`
			Title       string    `json:"title"`
			Summary     string    `json:"summary"`
			Cover       string    `json:"cover"`
			LikeCount   int       `json:"like_count"`
			ViewCount   int       `json:"view_count"`
			CommentCount int      `json:"comment_count"`
			Author      gin.H     `json:"author"`
			ReadAt      time.Time `json:"read_at"`
		}
		result := make([]readItem, 0, len(records))
		for _, r := range records {
			a, ok := articleMap[r.ArticleID]
			if !ok {
				continue
			}
			author := gin.H{}
			if a.Author != nil {
				author = gin.H{"id": a.Author.ID, "nickname": a.Author.Nickname, "avatar": a.Author.Avatar}
			}
			result = append(result, readItem{
				ID: a.ID, Slug: a.Slug, Title: a.Title, Summary: a.Summary,
				Cover: a.Cover, LikeCount: a.LikeCount, ViewCount: a.ViewCount,
				CommentCount: a.CommentCount, Author: author, ReadAt: r.ReadAt,
			})
		}
		c.JSON(200, gin.H{"code": 0, "data": gin.H{
			"articles": result, "total": total, "page": page, "has_next": int64(page*pageSize) < total,
		}})
	}
}

// APIRelatedArticles 相关文章（基于共同标签）
func (h *Handler) APIRelatedArticles() gin.HandlerFunc {
	return func(c *gin.Context) {
		slug := c.Param("slug")
		var article model.Article
		if err := h.DB.Preload("Tags").Where("slug = ?", slug).First(&article).Error; err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "文章不存在"})
			return
		}
		if len(article.Tags) == 0 {
			c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"articles": []interface{}{}}})
			return
		}
		var tagIDs []uint
		for _, t := range article.Tags {
			tagIDs = append(tagIDs, t.ID)
		}
		// 相关文章只在同一内容池内推荐：AI 文章只推 AI，用户文章只推用户文章
		q := h.DB.Distinct("articles.*").Preload("Tags").Preload("Author").
			Joins("JOIN article_tags at ON at.article_id = articles.id").
			Where("at.tag_id IN ? AND articles.id != ? AND articles.status = ?",
				tagIDs, article.ID, model.ArticleStatusPublished)
		if article.IsAI {
			q = service.OnlyAI(q)
		} else {
			q = service.ExcludeAI(q)
		}
		var related []model.Article
		q.Order("articles.created_at DESC").Limit(6).Find(&related)

		type articleItem struct {
			ID       uint   `json:"id"`
			Slug     string `json:"slug"`
			Title    string `json:"title"`
			Cover    string `json:"cover"`
			Summary  string `json:"summary"`
			LikeCount int   `json:"like_count"`
			CommentCount int `json:"comment_count"`
			ViewCount int    `json:"view_count"`
			CreatedAt time.Time `json:"created_at"`
			Author  *model.User `json:"author,omitempty"`
		}
		var result []articleItem
		for _, a := range related {
			result = append(result, articleItem{
				ID: a.ID, Slug: a.Slug, Title: a.Title, Cover: a.Cover,
				Summary: a.Summary, LikeCount: a.LikeCount, CommentCount: a.CommentCount,
				ViewCount: a.ViewCount, CreatedAt: a.CreatedAt, Author: a.Author,
			})
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"articles": result}})
	}
}

// APICheckinCalendar 签到日历（JSON 版本）
func (h *Handler) APICheckinCalendar() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "未登录"})
			return
		}
		var year, month int
		ym := c.DefaultQuery("ym", "")
		if ym != "" {
			fmt.Sscanf(ym, "%d-%d", &year, &month)
		}
		if year == 0 {
			year = time.Now().Year()
		}
		if month == 0 {
			month = int(time.Now().Month())
		}
		monthStart := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.Local)
		monthEnd := monthStart.AddDate(0, 1, 0)
		var logs []model.ExpLog
		h.DB.Select("created_at").
			Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?",
				u.ID, "checkin", monthStart, monthEnd).
			Find(&logs)
		dates := make([]string, 0, len(logs))
		for _, l := range logs {
			dates = append(dates, l.CreatedAt.Format("2006-01-02"))
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"dates": dates}})
	}
}
