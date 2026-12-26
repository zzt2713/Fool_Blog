package handler

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"fool_blog_go/internal/ai"
	"fool_blog_go/internal/email"
	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
	"net/http"
)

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
			middleware.RecordLoginFail(c.ClientIP())
			c.JSON(200, gin.H{"code": 1, "msg": err.Error()})
			return
		}
		middleware.ClearLoginAttempts(c.ClientIP())
		now := time.Now()
		if u.LastLoginAt == nil || u.LastLoginAt.Format("2006-01-02") != now.Format("2006-01-02") {
			go service.GrantExp(h.DB, u.ID, service.ExpLogin, "login")
			if err := h.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("last_login_at", now).Error; err != nil {
				fmt.Printf("[APILogin] 更新最后登录时间失败 uid=%d: %v\n", u.ID, err)
			}
		}
		if err := middleware.SetLoginSession(c, u); err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "登录状态保存失败，请重试"})
			return
		}

		levelTitle := service.GetLevelTitle(h.DB, u.Level)
		nextExp := model.NextLevelExp(u.Level)
		c.JSON(200, gin.H{"code": 0, "msg": "ok", "data": gin.H{
			"user": gin.H{
				"id":                   u.ID,
				"username":             u.Username,
				"nickname":             u.Nickname,
				"email":                u.Email,
				"avatar":               u.Avatar,
				"avatar_frame":         u.AvatarFrame,
				"bio":                  u.Bio,
				"role":                 u.Role,
				"level":                u.Level,
				"exp":                  u.Exp,
				"level_title":          levelTitle,
				"next_exp":             nextExp,
				"consecutive_check_in": u.ConsecutiveCheckIn,
				"created_at":           u.CreatedAt,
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
			Email    string `json:"email"`
			Code     string `json:"code"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "参数格式错误"})
			return
		}
		emailAddr := strings.TrimSpace(req.Email)
		if emailAddr == "" {
			c.JSON(200, gin.H{"code": 1, "msg": "邮箱不能为空"})
			return
		}
		if !validEmailAddress(emailAddr) {
			c.JSON(200, gin.H{"code": 1, "msg": "邮箱格式不正确"})
			return
		}
		// 与网页注册一致：必须先通过邮箱验证码校验，不能绕过验证批量建号
		if !email.VerifyCode(emailAddr, strings.TrimSpace(req.Code), "register") {
			c.JSON(200, gin.H{"code": 1, "msg": "邮箱验证码错误或已过期"})
			return
		}
		u, err := service.Register(h.DB, strings.TrimSpace(req.Username), req.Password, strings.TrimSpace(req.Nickname), emailAddr)
		if err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": err.Error()})
			return
		}
		if err := middleware.SetLoginSession(c, u); err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "注册成功但登录状态保存失败，请重新登录"})
			return
		}
		go service.GrantExp(h.DB, u.ID, service.ExpRegister, "register")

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
		service.ExcludeAI(h.DB.Select(articleCardCols).Preload("Author").Preload("Tags").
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
		if err := h.DB.Where("id = ? AND status = ?", id, model.ArticleStatusPublished).First(&a).Error; err != nil {
			// 文章不存在时静默返回 code:1（避免闪退）
			c.JSON(200, gin.H{"code": 404, "msg": "文章不存在"})
			return
		}
		var count int64
		h.DB.Model(&model.ArticleLike{}).Where("article_id = ? AND user_id = ?", a.ID, u.ID).Count(&count)
		if count > 0 {
			// 已点赞 → 取消点赞
			if err := h.DB.Transaction(func(tx *gorm.DB) error {
				delRes := tx.Where("article_id = ? AND user_id = ?", a.ID, u.ID).Delete(&model.ArticleLike{})
				if delRes.Error != nil {
					return delRes.Error
				}
				if delRes.RowsAffected > 0 {
					return tx.Model(&model.Article{}).Where("id = ?", a.ID).
						UpdateColumn("like_count", gorm.Expr("CASE WHEN like_count > 0 THEN like_count - 1 ELSE 0 END")).Error
				}
				return nil
			}); err != nil {
				log.Printf("[APIArticleLike] 取消点赞失败 article=%d user=%d: %v", a.ID, u.ID, err)
				c.JSON(200, gin.H{"code": 500, "msg": "操作失败，请稍后重试"})
				return
			}
			var realCount int64
			h.DB.Model(&model.Article{}).Where("id = ?", a.ID).Pluck("like_count", &realCount)
			c.JSON(200, gin.H{"code": 0, "msg": "ok", "data": gin.H{"like_count": int(realCount), "liked": false}})
			return
		}
		// 未点赞 → 点赞。
		// Create 失败说明并发下另一请求已经插入过（唯一索引 idx_article_user 冲突），
		// 此时不能再发经验，否则连点可以给作者刷取大量 EXP。
		var created bool
		if err := h.DB.Transaction(func(tx *gorm.DB) error {
			createRes := tx.Clauses(clause.OnConflict{DoNothing: true}).
				Create(&model.ArticleLike{ArticleID: a.ID, UserID: u.ID})
			if createRes.Error != nil {
				return createRes.Error
			}
			if createRes.RowsAffected == 0 {
				return nil
			}
			created = true
			// 计数用原子 +1，避免并发点赞时「数一遍再写回」互相覆盖
			return tx.Model(&model.Article{}).Where("id = ?", a.ID).
				UpdateColumn("like_count", gorm.Expr("like_count + 1")).Error
		}); err != nil {
			log.Printf("[APIArticleLike] 点赞失败 article=%d user=%d: %v", a.ID, u.ID, err)
			c.JSON(200, gin.H{"code": 500, "msg": "操作失败，请稍后重试"})
			return
		}
		var realCount int64
		h.DB.Model(&model.Article{}).Where("id = ?", a.ID).Pluck("like_count", &realCount)
		// 只有真正插入了新记录才发经验/通知
		if created && a.AuthorID > 0 && a.AuthorID != u.ID {
			// 每日前 N 次点赞才给作者经验。计数直接数今天已发的 article_liked，
			// 不插 Amount=0 的占位日志（会在经验列表里显示成「+0 EXP」）。
			dayStart, dayEnd := todayRange()
			var todayLikes int64
			h.DB.Model(&model.ExpLog{}).
				Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?", a.AuthorID, "article_liked", dayStart, dayEnd).
				Count(&todayLikes)
			if todayLikes < service.DailyLikeGivenLimit {
				go service.GrantExp(h.DB, a.AuthorID, service.ExpLikeGiven, "article_liked", a.ID)
			}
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
		// 裸表名 + 字符串 JOIN 时 GORM 不会给 articles 附加软删除条件，必须显式过滤
		h.DB.Table("article_tags").
			Select("tag_id, COUNT(*) AS count").
			Joins("JOIN articles ON articles.id = article_tags.article_id").
			Where("articles.status = ? AND articles.pin_hidden = ? AND articles.deleted_at IS NULL", model.ArticleStatusPublished, false).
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
		service.ExcludeAI(h.DB.Select(articleCardCols).Preload("Author").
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
				"author":     author,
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
			content := strings.TrimSpace(req.Content)
			// 与网页端留言一致：先过 AI 内容审核
			safe, reason, aiErr := ai.CheckComment(content)
			if aiErr != nil {
				log.Printf("[AI] 留言审核失败: %v", aiErr)
			} else if !safe {
				c.JSON(200, gin.H{"code": 1, "msg": "留言内容违规：" + reason})
				return
			}
			msg := &model.Message{
				UserID: u.ID, Nickname: u.Nickname, Content: content,
				IP: c.ClientIP(), Status: model.MessageStatusNormal, CreatedAt: time.Now(), UpdatedAt: time.Now(),
			}
			if err := h.DB.Create(msg).Error; err != nil {
				log.Printf("[APIGuestbook] 保存留言失败 user=%d: %v", u.ID, err)
				c.JSON(200, gin.H{"code": 1, "msg": "留言失败，请稍后重试"})
				return
			}
			go service.GrantExp(h.DB, u.ID, service.ExpGuestbook, "guestbook")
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
		prevExp := model.GetLevelThreshold(u.Level)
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
				"checked_in_today":     checkedInToday,
				"consecutive_check_in": u.ConsecutiveCheckIn,
				"created_at":           u.CreatedAt,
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
		today := now.Format("2006-01-02")
		if u.LastCheckInAt != nil && u.LastCheckInAt.Format("2006-01-02") == today {
			c.JSON(200, gin.H{"code": 1, "msg": "今天已签到"})
			return
		}
		// 按自然日判断，跨月（10-31 → 11-01）也能正确接上
		consecutive := 1
		if u.LastCheckInAt != nil && isNextDay(*u.LastCheckInAt, now) {
			consecutive = u.ConsecutiveCheckIn + 1
		}
		// 用带条件的 UPDATE 抢占签到权：只有「上次签到不是今天」的请求才会改到行。
		// 原来先 SELECT 判断再 UPDATE，两个并发请求会同时通过判断、各发一次经验。
		dayStart, _ := todayRange()
		res := h.DB.Model(&model.User{}).
			Where("id = ? AND (last_check_in_at IS NULL OR last_check_in_at < ?)", u.ID, dayStart).
			Updates(map[string]any{
				"last_check_in_at":     now,
				"consecutive_check_in": consecutive,
			})
		if res.Error != nil || res.RowsAffected == 0 {
			c.JSON(200, gin.H{"code": 1, "msg": "今天已签到"})
			return
		}
		// 基础经验：连续天数 × 2 + 基数，封顶 ExpCheckinMax
		expAmount := consecutive*2 + service.ExpCheckinBase
		if expAmount > service.ExpCheckinMax {
			expAmount = service.ExpCheckinMax
		}
		service.GrantExp(h.DB, u.ID, expAmount, "checkin")
		service.CheckStreakAchievement(h.DB, u.ID, consecutive)
		// 首次里程碑额外奖励
		milestones := map[int]int{3: 3, 7: 7, 14: 14, 30: 30}
		if bonus, ok := milestones[consecutive]; ok {
			service.GrantExp(h.DB, u.ID, bonus, "checkin_streak_"+strconv.Itoa(consecutive))
		}
		c.JSON(200, gin.H{"code": 0, "msg": "签到成功 +" + strconv.Itoa(expAmount) + " EXP", "data": gin.H{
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
		if err := h.DB.Select("id").Where("status = ? AND (slug = ? OR id = ?)", model.ArticleStatusPublished, slug, slug).First(&article).Error; err != nil {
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
			Comment model.Comment `json:"comment"`
			Depth   int           `json:"depth"`
			Liked   bool          `json:"liked"`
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
			Where("favorites.user_id = ? AND articles.status = ? AND articles.pin_hidden = ?", user.ID, model.ArticleStatusPublished, false).
			Count(&total)

		if lastPage := (int(total) + pageSize - 1) / pageSize; page > lastPage && lastPage > 0 {
			page = lastPage
		}

		var articles []model.Article
		h.DB.Select(articleCardCols).Preload("Tags").
			Joins("JOIN favorites ON favorites.article_id = articles.id").
			Where("favorites.user_id = ? AND articles.status = ? AND articles.pin_hidden = ?", user.ID, model.ArticleStatusPublished, false).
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
			Joins("JOIN articles ON articles.id = comments.article_id").
			Where("comments.user_id = ? AND comments.status = ? AND articles.status = ? AND articles.pin_hidden = ? AND articles.deleted_at IS NULL",
				user.ID, model.CommentStatusNormal, model.ArticleStatusPublished, false).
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
			Where("comments.user_id = ? AND comments.status = ? AND articles.status = ? AND articles.pin_hidden = ? AND articles.deleted_at IS NULL",
				user.ID, model.CommentStatusNormal, model.ArticleStatusPublished, false).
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
			Nickname  *string `json:"nickname"`
			Email     *string `json:"email"`
			Bio       *string `json:"bio"`
			EmailCode string  `json:"email_code"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "参数格式错误"})
			return
		}
		updates := map[string]any{"updated_at": time.Now()}
		// 未传的字段保持原值，不再无条件写空（旧逻辑会把邮箱/简介清空）
		nickname := ""
		if req.Nickname != nil {
			nickname = strings.TrimSpace(*req.Nickname)
			if nickname != "" {
				updates["nickname"] = nickname
			}
		}
		bio := ""
		if req.Bio != nil {
			bio = strings.TrimSpace(*req.Bio)
			updates["bio"] = bio
		}
		// 改邮箱必须带邮箱验证码；空值视为不修改
		if req.Email != nil {
			newEmail := strings.TrimSpace(*req.Email)
			if newEmail != "" && newEmail != u.Email {
				if !validEmailAddress(newEmail) {
					c.JSON(200, gin.H{"code": 1, "msg": "邮箱格式不正确"})
					return
				}
				code := strings.TrimSpace(req.EmailCode)
				if code == "" {
					c.JSON(200, gin.H{"code": 1, "msg": "修改邮箱需要邮箱验证码"})
					return
				}
				if !email.VerifyCode(newEmail, code, "email_change") {
					c.JSON(200, gin.H{"code": 1, "msg": "邮箱验证码错误或已过期"})
					return
				}
				var cnt int64
				if err := h.DB.Model(&model.User{}).Where("email = ? AND id <> ?", newEmail, u.ID).Count(&cnt).Error; err != nil {
					c.JSON(200, gin.H{"code": 1, "msg": "服务暂时不可用，请稍后重试"})
					return
				}
				if cnt > 0 {
					c.JSON(200, gin.H{"code": 1, "msg": "该邮箱已被其他账号使用"})
					return
				}
				updates["email"] = newEmail
			}
		}

		if err := h.DB.Model(&model.User{}).Where("id = ?", u.ID).Updates(updates).Error; err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "保存失败，请稍后重试"})
			return
		}
		middleware.InvalidateUserCache(u.ID)

		if nickname != "" && u.Nickname == "" {
			var cnt int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ?", u.ID, "profile_nickname").Count(&cnt)
			if cnt == 0 {
				service.GrantExp(h.DB, u.ID, service.ExpProfileEdit, "profile_nickname")
			}
		}
		if bio != "" && u.Bio == "" {
			var cnt int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ?", u.ID, "profile_bio").Count(&cnt)
			if cnt == 0 {
				service.GrantExp(h.DB, u.ID, service.ExpProfileEdit, "profile_bio")
			}
		}

		if err := h.DB.First(u, u.ID).Error; err != nil {
			c.JSON(200, gin.H{"code": 1, "msg": "读取用户信息失败"})
			return
		}
		levelTitle := service.GetLevelTitle(h.DB, u.Level)
		nextExp := model.NextLevelExp(u.Level)
		prevExp := model.GetLevelThreshold(u.Level)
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
				"checked_in_today":     checkedInToday,
				"consecutive_check_in": u.ConsecutiveCheckIn,
				"created_at":           u.CreatedAt,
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
		prevExp := model.GetLevelThreshold(u.Level)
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

		// 只暴露已发布文章：这是公开接口，不过滤状态会把作者的草稿、
		// 定时待发布文章一并列出来（标题/摘要/封面全泄露）。
		var total int64
		h.DB.Model(&model.Article{}).
			Where("author_id = ? AND status = ? AND pin_hidden = ?", id, model.ArticleStatusPublished, false).
			Count(&total)

		var articles []model.Article
		h.DB.Select(articleCardCols).Where("author_id = ? AND status = ? AND pin_hidden = ?", id, model.ArticleStatusPublished, false).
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
			ID            uint      `json:"id"`
			Type          string    `json:"type"`
			ActorID       uint      `json:"actor_id"`
			ActorNickname string    `json:"actor_nickname"`
			ActorAvatar   string    `json:"actor_avatar"`
			ArticleID     uint      `json:"article_id"`
			ArticleTitle  string    `json:"article_title"`
			ArticleSlug   string    `json:"article_slug"`
			IsRead        bool      `json:"is_read"`
			CreatedAt     time.Time `json:"created_at"`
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
			h.DB.Select("id", "title", "slug").Where("id IN ?", articleIDs).Find(&articles)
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
		q := trimSearchQuery(c.Query("q"))
		if q == "" {
			c.JSON(200, gin.H{"code": 0, "data": gin.H{"articles": []gin.H{}, "total": 0}})
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 10
		like := "%" + escapeLike(q) + "%"
		var total int64
		h.DB.Model(&model.Article{}).Where("status = ? AND pin_hidden = ? AND (title LIKE ? OR summary LIKE ? OR content_md LIKE ?)",
			model.ArticleStatusPublished, false, like, like, like).Count(&total)
		var articles []model.Article
		h.DB.Select(articleCardCols).Preload("Author").Preload("Tags").
			Where("status = ? AND pin_hidden = ? AND (title LIKE ? OR summary LIKE ? OR content_md LIKE ?)",
				model.ArticleStatusPublished, false, like, like, like).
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
		// 按文章去重，取最新阅读时间；只统计仍然公开可见的文章
		var total int64
		h.DB.Model(&model.ReadRecord{}).
			Joins("JOIN articles ON articles.id = read_records.article_id").
			Where("read_records.user_id = ? AND articles.status = ? AND articles.pin_hidden = ? AND articles.deleted_at IS NULL",
				u.ID, model.ArticleStatusPublished, false).
			Distinct("read_records.article_id").Count(&total)
		var records []model.ReadRecord
		h.DB.Table("read_records").
			Select("read_records.*").
			Joins("JOIN articles ON articles.id = read_records.article_id").
			Where("read_records.user_id = ? AND articles.status = ? AND articles.pin_hidden = ? AND articles.deleted_at IS NULL",
				u.ID, model.ArticleStatusPublished, false).
			Where("read_records.id IN (SELECT MAX(id) FROM read_records WHERE user_id = ? GROUP BY article_id)", u.ID).
			Order("read_records.read_at DESC").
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
			h.DB.Select(articleCardCols).Preload("Author").Preload("Tags").Where("id IN ?", articleIDs).Find(&articles)
			for _, a := range articles {
				articleMap[a.ID] = a
			}
		}

		type readItem struct {
			ID           uint      `json:"id"`
			Slug         string    `json:"slug"`
			Title        string    `json:"title"`
			Summary      string    `json:"summary"`
			Cover        string    `json:"cover"`
			LikeCount    int       `json:"like_count"`
			ViewCount    int       `json:"view_count"`
			CommentCount int       `json:"comment_count"`
			Author       gin.H     `json:"author"`
			ReadAt       time.Time `json:"read_at"`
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
		if err := h.DB.Preload("Tags").Where("slug = ? AND status = ?", slug, model.ArticleStatusPublished).First(&article).Error; err != nil {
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
			Where("at.tag_id IN ? AND articles.id != ? AND articles.status = ? AND articles.pin_hidden = ?",
				tagIDs, article.ID, model.ArticleStatusPublished, false)
		if article.IsAI {
			q = service.OnlyAI(q)
		} else {
			q = service.ExcludeAI(q)
		}
		var related []model.Article
		q.Order("articles.created_at DESC").Limit(6).Find(&related)

		type authorItem struct {
			ID           uint   `json:"id"`
			Nickname     string `json:"nickname"`
			Avatar       string `json:"avatar"`
			AvatarFrame  string `json:"avatar_frame"`
			Level        int    `json:"level"`
			LevelTitle   string `json:"level_title"`
			IsAdmin      bool   `json:"is_admin"`
			IsSuperAdmin bool   `json:"is_super_admin"`
		}
		type articleItem struct {
			ID           uint        `json:"id"`
			Slug         string      `json:"slug"`
			Title        string      `json:"title"`
			Cover        string      `json:"cover"`
			Summary      string      `json:"summary"`
			LikeCount    int         `json:"like_count"`
			CommentCount int         `json:"comment_count"`
			ViewCount    int         `json:"view_count"`
			CreatedAt    time.Time   `json:"created_at"`
			Author       *authorItem `json:"author,omitempty"`
		}
		result := make([]articleItem, 0, len(related))
		for _, a := range related {
			var author *authorItem
			if a.Author != nil {
				author = &authorItem{
					ID: a.Author.ID, Nickname: a.Author.Nickname, Avatar: a.Author.Avatar,
					AvatarFrame: a.Author.AvatarFrame, Level: a.Author.Level,
					LevelTitle: model.GetLevelTitleFromMap(a.Author.Level),
					IsAdmin:    a.Author.IsAdmin(), IsSuperAdmin: a.Author.IsSuperAdmin(),
				}
			}
			result = append(result, articleItem{
				ID: a.ID, Slug: a.Slug, Title: a.Title, Cover: a.Cover,
				Summary: a.Summary, LikeCount: a.LikeCount, CommentCount: a.CommentCount,
				ViewCount: a.ViewCount, CreatedAt: a.CreatedAt, Author: author,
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
