package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"fool_blog_go/internal/email"
	"fool_blog_go/internal/i18n"
	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
	"fool_blog_go/internal/util"
)

// Dashboard 后台首页
func (h *Handler) Dashboard() gin.HandlerFunc {
	return func(c *gin.Context) {
		stats, err := service.GetDashboard(h.DB)
		if err != nil {
			log.Printf("[Dashboard] 获取统计数据失败: %v", err)
			c.String(http.StatusInternalServerError, "获取统计数据失败")
			return
		}
		var todoComments, todoReports, draftArticles int64
		h.DB.Model(&model.Comment{}).Where("status <> ?", model.CommentStatusNormal).Count(&todoComments)
		h.DB.Model(&model.CommentReport{}).Where("status = ?", 0).Count(&todoReports)
		h.DB.Model(&model.Article{}).Where("status = ?", model.ArticleStatusDraft).Count(&draftArticles)
		c.HTML(http.StatusOK, "admin_dashboard", h.adminView(c, gin.H{
			"Title":         "仪表盘",
			"Stats":         stats,
			"TodoComments":  todoComments,
			"TodoReports":   todoReports,
			"DraftArticles": draftArticles,
		}))
	}
}

// VisitorStatsAPI 近 14 天访客趋势
func (h *Handler) VisitorStatsAPI() gin.HandlerFunc {
	return func(c *gin.Context) {
		today := time.Now()
		start := today.AddDate(0, 0, -13)
		startStr := start.Format("2006-01-02")

		var rows []model.VisitorStats
		h.DB.Where("date >= ?", startStr).Order("date ASC").Find(&rows)

		statsMap := make(map[string]int64, len(rows))
		for _, r := range rows {
			statsMap[r.Date] = r.TodayCount
		}

		dates := make([]string, 0, 14)
		counts := make([]int64, 0, 14)
		for i := 0; i < 14; i++ {
			d := start.AddDate(0, 0, i).Format("2006-01-02")
			dates = append(dates, d)
			counts = append(counts, statsMap[d])
		}

		c.JSON(200, gin.H{"dates": dates, "counts": counts})
	}
}

// Tags 标签管理
func (h *Handler) AdminTags() gin.HandlerFunc {
	return func(c *gin.Context) {
		var tags []model.Tag
		h.DB.Order("name").Find(&tags)
		c.HTML(http.StatusOK, "admin_tags", h.adminView(c, gin.H{
			"Title": "标签管理",
			"Tags":  tags,
		}))
	}
}

func (h *Handler) AdminTagCreate() gin.HandlerFunc {
	return func(c *gin.Context) {
		name := strings.TrimSpace(c.PostForm("name"))
		slug := strings.TrimSpace(c.PostForm("slug"))
		if name == "" {
			c.Redirect(http.StatusFound, "/admin/tags")
			return
		}
		tag := &model.Tag{Name: name, Slug: slug, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		if err := h.DB.Create(tag).Error; err != nil {
			log.Printf("[AdminTagCreate] 创建标签失败: %v", err)
			c.String(http.StatusInternalServerError, "创建标签失败")
			return
		}
		h.logOp(c, "tag", "create", "tag", strconv.Itoa(int(tag.ID)), "新增标签: "+name)
		c.Redirect(http.StatusFound, "/admin/tags")
	}
}

func (h *Handler) AdminTagUpdate() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		name := strings.TrimSpace(c.PostForm("name"))
		slug := strings.TrimSpace(c.PostForm("slug"))
		if err := h.DB.Model(&model.Tag{}).Where("id = ?", id).Updates(map[string]any{
			"name": name, "slug": slug, "updated_at": time.Now(),
		}).Error; err != nil {
			log.Printf("[AdminTagUpdate] 更新标签失败 id=%s: %v", id, err)
			c.String(http.StatusInternalServerError, "更新标签失败")
			return
		}
		h.logOp(c, "tag", "update", "tag", id, "编辑标签: "+name)
		c.Redirect(http.StatusFound, "/admin/tags")
	}
}

func (h *Handler) AdminTagDelete() gin.HandlerFunc {
	errTagInUse := errors.New("tag in use")
	return func(c *gin.Context) {
		id := c.Param("id")
		err := h.DB.Transaction(func(tx *gorm.DB) error {
			var count int64
			if err := tx.Table("article_tags").Where("tag_id = ?", id).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return errTagInUse
			}
			return tx.Delete(&model.Tag{}, id).Error
		})
		if errors.Is(err, errTagInUse) {
			c.String(http.StatusBadRequest, "该标签下仍有文章，无法删除")
			return
		}
		if err != nil {
			log.Printf("[AdminTagDelete] 删除标签失败 id=%s: %v", id, err)
			c.String(http.StatusInternalServerError, "删除标签失败")
			return
		}
		h.logOp(c, "tag", "delete", "tag", id, "删除标签")
		c.Redirect(http.StatusFound, "/admin/tags")
	}
}

// Comments 评论管理
func (h *Handler) AdminComments() gin.HandlerFunc {
	return func(c *gin.Context) {
		articleID := c.Query("article_id")
		userID := c.Query("user_id")
		q := strings.TrimSpace(c.Query("q"))
		status := c.Query("status")
		sortBy := c.DefaultQuery("sort", "new")

		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		// 统一构造筛选条件，count 与 list 共用
		applyFilter := func(db *gorm.DB) *gorm.DB {
			if articleID != "" {
				db = db.Where("article_id = ?", articleID)
			}
			if userID != "" {
				db = db.Where("user_id = ?", userID)
			}
			if q != "" {
				db = db.Where("content LIKE ?", "%"+q+"%")
			}
			if status != "" {
				db = db.Where("status = ?", status)
			}
			return db
		}

		var total int64
		applyFilter(h.DB.Model(&model.Comment{})).Count(&total)
		page = clampPage(page, total, pageSize)

		// 排序：默认最新在前，可选最旧/最多赞
		order := "created_at DESC"
		switch sortBy {
		case "old":
			order = "created_at ASC"
		case "like":
			order = "like_count DESC, created_at DESC"
		}

		var comments []model.Comment
		applyFilter(h.DB.Preload("User").Preload("Article")).
			Order(order).Offset((page - 1) * pageSize).Limit(pageSize).Find(&comments)

		// 各状态计数，用于筛选标签上的数字
		var cntNormal, cntPending int64
		h.DB.Model(&model.Comment{}).Where("status = ?", model.CommentStatusNormal).Count(&cntNormal)
		h.DB.Model(&model.Comment{}).Where("status <> ?", model.CommentStatusNormal).Count(&cntPending)

		c.HTML(http.StatusOK, "admin_comments", h.adminView(c, gin.H{
			"Title":      "评论管理",
			"Comments":   comments,
			"Page":       page,
			"PageSize":   pageSize,
			"Total":      total,
			"HasNext":    int64(page*pageSize) < total,
			"HasPrev":    page > 1,
			"Q":          q,
			"Status":     status,
			"Sort":       sortBy,
			"ArticleID":  articleID,
			"UserID":     userID,
			"CntNormal":  cntNormal,
			"CntPending": cntPending,
		}))
	}
}

func (h *Handler) AdminCommentDelete() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		err := h.DB.Transaction(func(tx *gorm.DB) error {
			var cm model.Comment
			if err := tx.First(&cm, id).Error; err != nil {
				return err
			}
			return h.deleteCommentTree(tx, &cm)
		})
		if err != nil {
			log.Printf("[AdminCommentDelete] 删除评论失败 id=%s: %v", id, err)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				c.String(http.StatusNotFound, "评论不存在")
			} else {
				c.String(http.StatusInternalServerError, "删除评论失败")
			}
			return
		}
		h.logOp(c, "comment", "delete", "comment", id, "删除评论")
		c.Redirect(http.StatusFound, backURL(c, "/admin/comments"))
	}
}

// deleteCommentTree 删除一条评论，并把它的直接子回复提升为根评论。
//
// 为什么不是连坐删除：回复往往也是对文章有价值的讨论，删父评论不该顺带清空。
// 但也不能什么都不做——渲染时只从 ParentID=0 展开，父评论一删，
// 子评论就变成永远显示不出来的孤儿（标题评论数却还算着它）。
func (h *Handler) deleteCommentTree(tx *gorm.DB, cm *model.Comment) error {
	if err := tx.Delete(cm).Error; err != nil {
		return err
	}
	// 子回复提升为根评论
	if err := tx.Model(&model.Comment{}).Where("parent_id = ?", cm.ID).
		UpdateColumn("parent_id", 0).Error; err != nil {
		return err
	}
	// 只减掉被删的这一条；子评论还在，计数里本来就算着它们
	return tx.Model(&model.Article{}).Where("id = ?", cm.ArticleID).
		UpdateColumn("comment_count", gorm.Expr("CASE WHEN comment_count > 0 THEN comment_count - 1 ELSE 0 END")).Error
}

// AdminCommentBatch 批量操作评论（delete / approve）
func (h *Handler) AdminCommentBatch() gin.HandlerFunc {
	return func(c *gin.Context) {
		ids := c.PostFormArray("ids")
		action := c.PostForm("action")
		if len(ids) == 0 {
			c.Redirect(http.StatusFound, backURL(c, "/admin/comments"))
			return
		}
		switch action {
		case "delete":
			// 逐个删，保证文章评论数同步递减、子回复正确提升为根评论
			var comments []model.Comment
			err := h.DB.Transaction(func(tx *gorm.DB) error {
				if err := tx.Where("id IN ?", ids).Find(&comments).Error; err != nil {
					return err
				}
				for i := range comments {
					if err := h.deleteCommentTree(tx, &comments[i]); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				log.Printf("[AdminCommentBatch] 批量删除评论失败: %v", err)
				c.String(http.StatusInternalServerError, "批量删除评论失败")
				return
			}
			h.logOp(c, "comment", "batch_delete", "comment", strings.Join(ids, ","),
				fmt.Sprintf("批量删除 %d 条评论", len(comments)))
		case "approve":
			if err := h.DB.Model(&model.Comment{}).Where("id IN ?", ids).
				Update("status", model.CommentStatusNormal).Error; err != nil {
				log.Printf("[AdminCommentBatch] 批量通过评论失败: %v", err)
				c.String(http.StatusInternalServerError, "批量通过评论失败")
				return
			}
			h.logOp(c, "comment", "batch_approve", "comment", strings.Join(ids, ","),
				fmt.Sprintf("批量通过 %d 条评论", len(ids)))
		}
		c.Redirect(http.StatusFound, backURL(c, "/admin/comments"))
	}
}

// AdminCommentApprove 单条通过审核
func (h *Handler) AdminCommentApprove() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if err := h.DB.Model(&model.Comment{}).Where("id = ?", id).
			Update("status", model.CommentStatusNormal).Error; err != nil {
			log.Printf("[AdminCommentApprove] 通过评论审核失败 id=%s: %v", id, err)
			c.String(http.StatusInternalServerError, "通过评论审核失败")
			return
		}
		h.logOp(c, "comment", "approve", "comment", id, "通过评论审核")
		c.Redirect(http.StatusFound, backURL(c, "/admin/comments"))
	}
}

// backURL 从表单的 _back 字段取返回地址，缺省用 def。
// 这样在筛选/翻页状态下操作后能回到原来的列表位置。
func backURL(c *gin.Context, def string) string {
	if b := c.PostForm("_back"); b != "" && strings.HasPrefix(b, "/admin/") {
		return b
	}
	return def
}

// AdminMessages 留言管理列表
func (h *Handler) AdminMessages() gin.HandlerFunc {
	return func(c *gin.Context) {
		status := c.Query("status")
		q := strings.TrimSpace(c.Query("q"))
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		applyFilter := func(db *gorm.DB) *gorm.DB {
			if status != "" {
				db = db.Where("status = ?", status)
			}
			if q != "" {
				db = db.Where("content LIKE ? OR nickname LIKE ?", "%"+q+"%", "%"+q+"%")
			}
			return db
		}

		var total int64
		applyFilter(h.DB.Model(&model.Message{})).Count(&total)
		page = clampPage(page, total, pageSize)

		var messages []model.Message
		applyFilter(h.DB.Preload("User")).Order("created_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&messages)

		var cntNormal, cntHidden int64
		h.DB.Model(&model.Message{}).Where("status = ?", model.CommentStatusNormal).Count(&cntNormal)
		h.DB.Model(&model.Message{}).Where("status <> ?", model.CommentStatusNormal).Count(&cntHidden)

		c.HTML(http.StatusOK, "admin_messages", h.adminView(c, gin.H{
			"Title":     "留言管理",
			"Messages":  messages,
			"Page":      page,
			"PageSize":  pageSize,
			"Total":     total,
			"HasNext":   int64(page*pageSize) < total,
			"HasPrev":   page > 1,
			"Status":    status,
			"Q":         q,
			"CntNormal": cntNormal,
			"CntHidden": cntHidden,
		}))
	}
}

// AdminMessageDelete 删除留言
func (h *Handler) AdminMessageDelete() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var msg model.Message
		if err := h.DB.First(&msg, id).Error; err != nil {
			log.Printf("[AdminMessageDelete] 查询留言失败 id=%s: %v", id, err)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				c.String(http.StatusNotFound, "留言不存在")
			} else {
				c.String(http.StatusInternalServerError, "查询留言失败")
			}
			return
		}
		if err := h.DB.Delete(&msg).Error; err != nil {
			log.Printf("[AdminMessageDelete] 删除留言失败 id=%s: %v", id, err)
			c.String(http.StatusInternalServerError, "删除留言失败")
			return
		}
		h.logOp(c, "message", "delete", "message", id, "删除留言")
		c.Redirect(http.StatusFound, backURL(c, "/admin/messages"))
	}
}

// AdminMessageBatch 批量删除/隐藏留言
func (h *Handler) AdminMessageBatch() gin.HandlerFunc {
	return func(c *gin.Context) {
		ids := c.PostFormArray("ids")
		action := c.PostForm("action")
		if len(ids) == 0 {
			c.Redirect(http.StatusFound, backURL(c, "/admin/messages"))
			return
		}
		switch action {
		case "delete":
			if err := h.DB.Where("id IN ?", ids).Delete(&model.Message{}).Error; err != nil {
				log.Printf("[AdminMessageBatch] 批量删除留言失败: %v", err)
				c.String(http.StatusInternalServerError, "批量删除留言失败")
				return
			}
			h.logOp(c, "message", "batch_delete", "message", strings.Join(ids, ","),
				fmt.Sprintf("批量删除 %d 条留言", len(ids)))
		case "hide":
			if err := h.DB.Model(&model.Message{}).Where("id IN ?", ids).
				Update("status", model.CommentStatusHidden).Error; err != nil {
				log.Printf("[AdminMessageBatch] 批量隐藏留言失败: %v", err)
				c.String(http.StatusInternalServerError, "批量隐藏留言失败")
				return
			}
			h.logOp(c, "message", "batch_hide", "message", strings.Join(ids, ","),
				fmt.Sprintf("批量隐藏 %d 条留言", len(ids)))
		case "show":
			if err := h.DB.Model(&model.Message{}).Where("id IN ?", ids).
				Update("status", model.CommentStatusNormal).Error; err != nil {
				log.Printf("[AdminMessageBatch] 批量恢复留言失败: %v", err)
				c.String(http.StatusInternalServerError, "批量恢复留言失败")
				return
			}
			h.logOp(c, "message", "batch_show", "message", strings.Join(ids, ","),
				fmt.Sprintf("批量恢复 %d 条留言", len(ids)))
		}
		c.Redirect(http.StatusFound, backURL(c, "/admin/messages"))
	}
}

// Users 用户管理
func (h *Handler) AdminUsers() gin.HandlerFunc {
	return func(c *gin.Context) {
		q := strings.TrimSpace(c.Query("q"))
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		countDB := h.DB.Model(&model.User{})
		listDB := h.DB.Order("id ASC")
		if q != "" {
			like := "%" + q + "%"
			countDB = countDB.Where("username LIKE ? OR nickname LIKE ? OR email LIKE ?", like, like, like)
			listDB = listDB.Where("username LIKE ? OR nickname LIKE ? OR email LIKE ?", like, like, like)
		}
		var total int64
		countDB.Count(&total)

		var users []model.User
		listDB.Offset((page - 1) * pageSize).Limit(pageSize).Find(&users)

		c.HTML(http.StatusOK, "admin_users", h.adminView(c, gin.H{
			"Title":    "用户管理",
			"Users":    users,
			"Q":        q,
			"Page":     page,
			"PageSize": pageSize,
			"Total":    total,
			"HasNext":  int64(page*pageSize) < total,
			"HasPrev":  page > 1,
		}))
	}
}

func (h *Handler) AdminUserRole() gin.HandlerFunc {
	return func(c *gin.Context) {
		me := middleware.CurrentUser(c)
		if me == nil || !me.IsSuperAdmin() {
			c.String(http.StatusForbidden, "只有超级管理员才能修改用户角色")
			return
		}
		id := c.Param("id")
		role, err := strconv.Atoi(c.PostForm("role"))
		if err != nil || role < model.RoleUser || role > model.RoleAI {
			c.String(http.StatusBadRequest, "无效的角色")
			return
		}
		var target model.User
		if err := h.DB.First(&target, id).Error; err != nil {
			c.String(http.StatusNotFound, "用户不存在")
			return
		}
		if target.Role == model.RoleSuperAdmin && role != model.RoleSuperAdmin {
			var superCount int64
			if err := h.DB.Model(&model.User{}).Where("role = ?", model.RoleSuperAdmin).Count(&superCount).Error; err != nil {
				c.String(http.StatusInternalServerError, "检查管理员数量失败")
				return
			}
			if superCount <= 1 {
				c.String(http.StatusBadRequest, "不能降级最后一个超级管理员")
				return
			}
		}
		if err := h.DB.Model(&model.User{}).Where("id = ?", target.ID).Updates(map[string]any{
			"role":            role,
			"session_version": gorm.Expr("session_version + 1"),
		}).Error; err != nil {
			log.Printf("[AdminUserRole] 更新角色失败 user=%s: %v", id, err)
			c.String(http.StatusInternalServerError, "修改角色失败")
			return
		}
		middleware.InvalidateUserCache(target.ID)
		h.logOp(c, "user", "role", "user", id, "修改角色为 "+strconv.Itoa(role))
		c.Redirect(http.StatusFound, "/admin/users")
	}
}

func (h *Handler) AdminUserStatus() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		me := middleware.CurrentUser(c)
		if me == nil {
			c.String(http.StatusForbidden, "无权限")
			return
		}
		var target model.User
		if err := h.DB.First(&target, id).Error; err != nil {
			c.String(http.StatusNotFound, "用户不存在")
			return
		}
		// 非超管：仅能修改普通用户状态，且不能改自己
		if !me.IsSuperAdmin() && (target.Role != model.RoleUser || target.ID == me.ID) {
			c.String(http.StatusForbidden, "无权修改该用户状态")
			return
		}
		if target.ID == me.ID {
			c.String(http.StatusBadRequest, "不能修改当前登录账号状态")
			return
		}
		status, err := strconv.Atoi(c.PostForm("status"))
		if err != nil || (status != model.UserStatusActive && status != model.UserStatusDisabled) {
			c.String(http.StatusBadRequest, "无效的用户状态")
			return
		}
		if target.Role == model.RoleSuperAdmin && status != model.UserStatusActive {
			var activeSuperCount int64
			if err := h.DB.Model(&model.User{}).
				Where("role = ? AND status = ?", model.RoleSuperAdmin, model.UserStatusActive).
				Count(&activeSuperCount).Error; err != nil {
				c.String(http.StatusInternalServerError, "检查管理员数量失败")
				return
			}
			if activeSuperCount <= 1 {
				c.String(http.StatusBadRequest, "不能禁用最后一个可用的超级管理员")
				return
			}
		}
		if err := h.DB.Model(&model.User{}).Where("id = ?", target.ID).Updates(map[string]any{
			"status":          status,
			"session_version": gorm.Expr("session_version + 1"),
		}).Error; err != nil {
			log.Printf("[AdminUserStatus] 更新状态失败 user=%s: %v", id, err)
			c.String(http.StatusInternalServerError, "修改用户状态失败")
			return
		}
		middleware.InvalidateUserCache(target.ID)
		h.logOp(c, "user", "status", "user", id, "修改状态为 "+strconv.Itoa(status))
		c.Redirect(http.StatusFound, "/admin/users")
	}
}

// AdminUserDelete 删除用户（同时会删该用户的评论）
func (h *Handler) AdminUserDelete() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		me := middleware.CurrentUser(c)
		if me != nil && strconv.Itoa(int(me.ID)) == id {
			c.String(http.StatusBadRequest, "不能删除当前登录账号")
			return
		}
		var target model.User
		if err := h.DB.First(&target, id).Error; err != nil {
			c.String(http.StatusNotFound, "用户不存在")
			return
		}
		// 非超管：仅能删除普通用户
		if me == nil || (!me.IsSuperAdmin() && target.Role != model.RoleUser) {
			c.String(http.StatusForbidden, "无权删除该用户")
			return
		}
		if target.Role == model.RoleSuperAdmin {
			var superCount int64
			if err := h.DB.Model(&model.User{}).Where("role = ?", model.RoleSuperAdmin).Count(&superCount).Error; err != nil {
				c.String(http.StatusInternalServerError, "检查管理员数量失败")
				return
			}
			if superCount <= 1 {
				c.String(http.StatusBadRequest, "不能删除最后一个超级管理员")
				return
			}
		}
		err := h.DB.Transaction(func(tx *gorm.DB) error {
			var commentIDs []uint
			if err := tx.Model(&model.Comment{}).Where("user_id = ?", target.ID).Pluck("id", &commentIDs).Error; err != nil {
				return err
			}
			if len(commentIDs) > 0 {
				type articleCommentCount struct {
					ArticleID uint
					Count     int
				}
				var affected []articleCommentCount
				if err := tx.Model(&model.Comment{}).Select("article_id, COUNT(*) AS count").
					Where("id IN ?", commentIDs).Group("article_id").Scan(&affected).Error; err != nil {
					return err
				}
				if err := tx.Model(&model.Comment{}).Where("parent_id IN ?", commentIDs).Update("parent_id", 0).Error; err != nil {
					return err
				}
				if err := tx.Where("comment_id IN ?", commentIDs).Delete(&model.CommentLike{}).Error; err != nil {
					return err
				}
				if err := tx.Where("comment_id IN ?", commentIDs).Delete(&model.CommentReport{}).Error; err != nil {
					return err
				}
				if err := tx.Where("id IN ?", commentIDs).Delete(&model.Comment{}).Error; err != nil {
					return err
				}
				for _, item := range affected {
					if err := tx.Model(&model.Article{}).Where("id = ?", item.ArticleID).
						UpdateColumn("comment_count", gorm.Expr("CASE WHEN comment_count > ? THEN comment_count - ? ELSE 0 END", item.Count, item.Count)).Error; err != nil {
						return err
					}
				}
			}
			// 删除该用户给其他评论点的赞，并同步减少对应评论的 like_count。
			// 上面已经删掉了该用户自己评论收到的赞（评论本身也被删了），这里不会重复统计。
			type commentLikeCount struct {
				CommentID uint
				Count     int
			}
			var commentLikes []commentLikeCount
			if err := tx.Model(&model.CommentLike{}).Select("comment_id, COUNT(*) AS count").
				Where("user_id = ?", target.ID).Group("comment_id").Scan(&commentLikes).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ?", target.ID).Delete(&model.CommentLike{}).Error; err != nil {
				return err
			}
			for _, item := range commentLikes {
				if err := tx.Model(&model.Comment{}).Where("id = ?", item.CommentID).
					UpdateColumn("like_count", gorm.Expr("CASE WHEN like_count > ? THEN like_count - ? ELSE 0 END", item.Count, item.Count)).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("user_id = ?", target.ID).Delete(&model.CommentReport{}).Error; err != nil {
				return err
			}
			// 删除该用户给文章点的赞，并同步减少对应文章的 like_count。
			type articleLikeCount struct {
				ArticleID uint
				Count     int
			}
			var articleLikes []articleLikeCount
			if err := tx.Model(&model.ArticleLike{}).Select("article_id, COUNT(*) AS count").
				Where("user_id = ?", target.ID).Group("article_id").Scan(&articleLikes).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ?", target.ID).Delete(&model.ArticleLike{}).Error; err != nil {
				return err
			}
			for _, item := range articleLikes {
				if err := tx.Model(&model.Article{}).Where("id = ?", item.ArticleID).
					UpdateColumn("like_count", gorm.Expr("CASE WHEN like_count > ? THEN like_count - ? ELSE 0 END", item.Count, item.Count)).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("user_id = ?", target.ID).Delete(&model.Favorite{}).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ? OR actor_id = ?", target.ID, target.ID).Delete(&model.Notification{}).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ?", target.ID).Delete(&model.ReadRecord{}).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ?", target.ID).Delete(&model.ExpLog{}).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ?", target.ID).Delete(&model.Subscription{}).Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ?", target.ID).Delete(&model.Message{}).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.Article{}).Where("author_id = ?", target.ID).Update("author_id", 0).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.SiteSetting{}).
				Where("author_id = ?", target.ID).Update("author_id", nil).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.SiteSetting{}).
				Where("ai_author_id = ?", target.ID).Update("ai_author_id", nil).Error; err != nil {
				return err
			}
			return tx.Delete(&model.User{}, target.ID).Error
		})
		if err != nil {
			log.Printf("[AdminUserDelete] 删除用户失败 user=%s: %v", id, err)
			c.String(http.StatusInternalServerError, "删除用户失败")
			return
		}
		middleware.InvalidateUserCache(target.ID)
		h.logOp(c, "user", "delete", "user", id, "删除用户")
		c.Redirect(http.StatusFound, "/admin/users")
	}
}

// AdminResetPassword 超级管理员重置用户密码
func (h *Handler) AdminResetPassword() gin.HandlerFunc {
	return func(c *gin.Context) {
		me := middleware.CurrentUser(c)
		if me == nil || !me.IsSuperAdmin() {
			c.JSON(http.StatusForbidden, gin.H{"error": "需要超级管理员权限"})
			return
		}
		id := c.Param("id")
		var user model.User
		if err := h.DB.First(&user, id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "用户不存在"})
			return
		}
		newPwd := strings.TrimSpace(c.PostForm("password"))
		if len(newPwd) < 6 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "密码至少 6 位"})
			return
		}
		hash, err := util.HashPassword(newPwd)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "加密失败"})
			return
		}
		if err := h.DB.Model(&user).Updates(map[string]any{
			"password_hash":   hash,
			"session_version": gorm.Expr("session_version + 1"),
		}).Error; err != nil {
			log.Printf("[AdminResetPassword] 重置密码失败 user=%s: %v", id, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "重置密码失败"})
			return
		}
		middleware.InvalidateUserCache(user.ID)
		h.logOp(c, "user", "reset_password", "user", id, "重置用户密码: "+user.Username)
		c.JSON(http.StatusOK, gin.H{"ok": true, "msg": "密码已重置"})
	}
}

// AdminGrantExp 管理员给用户赠送经验
func (h *Handler) AdminGrantExp() gin.HandlerFunc {
	return func(c *gin.Context) {
		me := middleware.CurrentUser(c)
		if me == nil || !me.IsAdmin() {
			c.JSON(http.StatusForbidden, gin.H{"error": "需要管理员权限"})
			return
		}
		id := c.Param("id")
		var user model.User
		if err := h.DB.First(&user, id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "用户不存在"})
			return
		}
		amount, _ := strconv.Atoi(c.PostForm("amount"))
		if amount <= 0 || amount > 10000 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "经验值范围 1-10000"})
			return
		}
		if err := service.GrantExpChecked(h.DB, user.ID, amount, "admin_grant"); err != nil {
			log.Printf("[AdminGrantExp] 赠送经验失败 user=%s: %v", id, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "赠送经验失败"})
			return
		}
		h.logOp(c, "user", "grant_exp", "user", id, fmt.Sprintf("赠送 %d 经验给用户: %s", amount, user.Username))
		c.JSON(http.StatusOK, gin.H{"ok": true, "msg": "已赠送 " + strconv.Itoa(amount) + " 经验"})
	}
}

// AdminNotifyUser 超级管理员给指定用户发送文章更新邮件通知
func (h *Handler) AdminNotifyUser() gin.HandlerFunc {
	return func(c *gin.Context) {
		me := middleware.CurrentUser(c)
		if me == nil || !me.IsSuperAdmin() {
			c.JSON(http.StatusForbidden, gin.H{"error": "需要超级管理员权限"})
			return
		}
		id := c.Param("id")
		var user model.User
		if err := h.DB.First(&user, id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "用户不存在"})
			return
		}
		if user.Email == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "该用户未设置邮箱"})
			return
		}
		var article model.Article
		if err := h.DB.Where("status = ?", model.ArticleStatusPublished).Order("created_at DESC").First(&article).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "暂无已发布文章"})
			return
		}
		site := h.loadSite()
		slugOrID := article.Slug
		if slugOrID == "" {
			slugOrID = strconv.Itoa(int(article.ID))
		}
		link := h.siteHost() + "/article/" + slugOrID
		if err := email.SendArticleNotify(user.Email, site.SiteName, article.Title, article.Summary, link); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "发送失败: " + err.Error()})
			return
		}
		log.Printf("[AdminNotify] 通知邮件已发送 email=%s article=%s", user.Email, article.Title)
		h.logOp(c, "user", "notify", "user", id, "发送通知邮件: "+user.Username)
		c.JSON(http.StatusOK, gin.H{"ok": true, "msg": "通知已发送"})
	}
}

// Site 站点设置
func (h *Handler) AdminSite() gin.HandlerFunc {
	return func(c *gin.Context) {
		site := h.loadSite()
		var articles []model.Article
		h.DB.Where("status = ?", model.ArticleStatusPublished).Order("title").Select("id", "title").Find(&articles)
		var users []model.User
		h.DB.Order("username").Select("id", "username", "nickname").Find(&users)
		var selectedArticleID uint
		if site.AnnouncementArticleID != nil {
			selectedArticleID = *site.AnnouncementArticleID
		}
		var selectedAboutArticleID uint
		if site.AboutArticleID != nil {
			selectedAboutArticleID = *site.AboutArticleID
		}
		var selectedPrivacyArticleID uint
		if site.PrivacyArticleID != nil {
			selectedPrivacyArticleID = *site.PrivacyArticleID
		}
		var selectedTermsArticleID uint
		if site.TermsArticleID != nil {
			selectedTermsArticleID = *site.TermsArticleID
		}
		var selectedAuthorID uint
		if site.AuthorID != nil {
			selectedAuthorID = *site.AuthorID
		}
		var selectedAIAuthorID uint
		if site.AIAuthorID != nil {
			selectedAIAuthorID = *site.AIAuthorID
		}
		c.HTML(http.StatusOK, "admin_site", h.adminView(c, gin.H{
			"Title":                    "站点设置",
			"Setting":                  site,
			"Articles":                 articles,
			"Users":                    users,
			"SelectedArticleID":        selectedArticleID,
			"SelectedAboutArticleID":   selectedAboutArticleID,
			"SelectedPrivacyArticleID": selectedPrivacyArticleID,
			"SelectedTermsArticleID":   selectedTermsArticleID,
			"SelectedAuthorID":         selectedAuthorID,
			"SelectedAIAuthorID":       selectedAIAuthorID,
			"Saved":                    c.Query("ok") == "1",
		}))
	}
}

func (h *Handler) AdminSiteUpdate() gin.HandlerFunc {
	return func(c *gin.Context) {
		var site model.SiteSetting
		if err := h.DB.First(&site).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				c.String(http.StatusInternalServerError, "站点设置不存在")
			} else {
				log.Printf("[AdminSiteUpdate] 读取站点设置失败: %v", err)
				c.String(http.StatusInternalServerError, "读取站点设置失败")
			}
			return
		}
		site.SiteName = c.PostForm("site_name")
		site.SiteSubtitle = c.PostForm("site_subtitle")
		site.WelcomeText = c.PostForm("welcome_text")
		site.FooterText = c.PostForm("footer_text")
		site.FooterExtra = c.PostForm("footer_extra")
		site.Announcement = c.PostForm("announcement")
		site.AuthorIntro = c.PostForm("author_intro")
		site.WallpaperAPI = strings.TrimSpace(c.PostForm("wallpaper_api"))
		site.CustomWallpaper = strings.TrimSpace(c.PostForm("custom_wallpaper"))
		site.EnableWallpaper = c.PostForm("enable_wallpaper") == "on"
		site.DefaultCover = strings.TrimSpace(c.PostForm("default_cover"))
		site.DefaultBgColor = strings.TrimSpace(c.PostForm("default_bg_color"))
		site.DefaultPrimaryColor = strings.TrimSpace(c.PostForm("default_primary_color"))
		// 敏感词过滤配置：开关默认开启（未提交表示关闭），Key 非空才更新（留空保留原 Key）
		site.ProfanityEnabled = c.PostForm("profanity_enabled") == "on"
		if key := strings.TrimSpace(c.PostForm("profanity_api_key")); key != "" {
			site.ProfanityAPIKey = key
		}
		site.ICPInfo = c.PostForm("icp_info")
		site.SecurityRecordInfo = c.PostForm("security_record_info")
		site.GitHubURL = strings.TrimSpace(c.PostForm("github_url"))
		site.BilibiliURL = strings.TrimSpace(c.PostForm("bilibili_url"))
		site.CSDNURL = strings.TrimSpace(c.PostForm("csdn_url"))

		if !validSiteURL(site.WallpaperAPI, true) {
			c.String(http.StatusBadRequest, "壁纸 API 地址无效")
			return
		}
		if !validSiteURL(site.CustomWallpaper, true) {
			c.String(http.StatusBadRequest, "自定义壁纸地址无效")
			return
		}
		if !validSiteURL(site.DefaultCover, true) {
			c.String(http.StatusBadRequest, "默认封面地址无效")
			return
		}
		if !validSiteURL(site.GitHubURL, false) {
			c.String(http.StatusBadRequest, "GitHub 地址无效")
			return
		}
		if !validSiteURL(site.BilibiliURL, false) {
			c.String(http.StatusBadRequest, "Bilibili 地址无效")
			return
		}
		if !validSiteURL(site.CSDNURL, false) {
			c.String(http.StatusBadRequest, "CSDN 地址无效")
			return
		}
		if !validHexColor(site.DefaultBgColor) {
			c.String(http.StatusBadRequest, "默认背景色格式无效")
			return
		}
		if !validHexColor(site.DefaultPrimaryColor) {
			c.String(http.StatusBadRequest, "默认主题色格式无效")
			return
		}

		announcementArticleID, ok := parseOptionalPositiveID(c.PostForm("announcement_article_id"))
		if !ok {
			c.String(http.StatusBadRequest, "公告文章 ID 无效")
			return
		}
		site.AnnouncementArticleID = announcementArticleID
		aboutArticleID, ok := parseOptionalPositiveID(c.PostForm("about_article_id"))
		if !ok {
			c.String(http.StatusBadRequest, "关于页文章 ID 无效")
			return
		}
		site.AboutArticleID = aboutArticleID
		privacyArticleID, ok := parseOptionalPositiveID(c.PostForm("privacy_article_id"))
		if !ok {
			c.String(http.StatusBadRequest, "隐私政策文章 ID 无效")
			return
		}
		site.PrivacyArticleID = privacyArticleID
		termsArticleID, ok := parseOptionalPositiveID(c.PostForm("terms_article_id"))
		if !ok {
			c.String(http.StatusBadRequest, "用户协议文章 ID 无效")
			return
		}
		site.TermsArticleID = termsArticleID
		authorID, ok := parseOptionalPositiveID(c.PostForm("author_id"))
		if !ok {
			c.String(http.StatusBadRequest, "作者用户 ID 无效")
			return
		}
		site.AuthorID = authorID
		aiAuthorID, ok := parseOptionalPositiveID(c.PostForm("ai_author_id"))
		if !ok {
			c.String(http.StatusBadRequest, "AI 作者用户 ID 无效")
			return
		}
		site.AIAuthorID = aiAuthorID

		articleRefs := []struct {
			label string
			id    *uint
		}{
			{"公告文章", site.AnnouncementArticleID},
			{"关于页文章", site.AboutArticleID},
			{"隐私政策文章", site.PrivacyArticleID},
			{"用户协议文章", site.TermsArticleID},
		}
		for _, ref := range articleRefs {
			exists, err := siteReferenceExists(h.DB, &model.Article{}, ref.id)
			if err != nil {
				log.Printf("[AdminSiteUpdate] 校验%s失败: %v", ref.label, err)
				c.String(http.StatusInternalServerError, "校验关联文章失败")
				return
			}
			if !exists {
				c.String(http.StatusBadRequest, ref.label+"不存在")
				return
			}
		}
		userRefs := []struct {
			label string
			id    *uint
		}{
			{"作者用户", site.AuthorID},
			{"AI 作者用户", site.AIAuthorID},
		}
		for _, ref := range userRefs {
			exists, err := siteReferenceExists(h.DB, &model.User{}, ref.id)
			if err != nil {
				log.Printf("[AdminSiteUpdate] 校验%s失败: %v", ref.label, err)
				c.String(http.StatusInternalServerError, "校验关联用户失败")
				return
			}
			if !exists {
				c.String(http.StatusBadRequest, ref.label+"不存在")
				return
			}
		}

		if value := strings.TrimSpace(c.PostForm("site_created_at")); value != "" {
			t, err := time.ParseInLocation("2006-01-02T15:04", value, time.Local)
			if err != nil {
				c.String(http.StatusBadRequest, "建站时间格式无效")
				return
			}
			site.SiteCreatedAt = &t
		}
		site.UpdatedAt = time.Now()
		if err := h.DB.Save(&site).Error; err != nil {
			log.Printf("[AdminSiteUpdate] 保存站点设置失败: %v", err)
			c.String(http.StatusInternalServerError, "保存站点设置失败")
			return
		}
		h.siteCache.Set(site, 5*time.Minute)
		h.logOp(c, "site", "update", "site", "1", "更新站点设置")
		c.Redirect(http.StatusFound, "/admin/site?ok=1")
	}
}

func validSiteURL(raw string, allowRelative bool) bool {
	if raw == "" {
		return true
	}
	if strings.ContainsAny(raw, "\\\r\n\x00") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "" || u.Host != "" {
		if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
			return false
		}
		return u.Host != "" && u.User == nil
	}
	if !allowRelative {
		return false
	}
	return strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") && u.Host == ""
}

func validHexColor(s string) bool {
	if s == "" {
		return true
	}
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < len(s); i++ {
		ch := s[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

func parseOptionalPositiveID(raw string) (*uint, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, true
	}
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return nil, false
	}
	uid := uint(id)
	return &uid, true
}

func siteReferenceExists(db *gorm.DB, table any, id *uint) (bool, error) {
	if id == nil {
		return true, nil
	}
	var count int64
	if err := db.Model(table).Where("id = ?", *id).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// Logs 操作日志
func (h *Handler) AdminLogs() gin.HandlerFunc {
	return func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var total int64
		h.DB.Model(&model.OperationLog{}).Count(&total)

		var logs []model.OperationLog
		h.DB.Order("created_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&logs)

		c.HTML(http.StatusOK, "admin_logs", h.adminView(c, gin.H{
			"Title":    "操作日志",
			"Logs":     logs,
			"Page":     page,
			"PageSize": pageSize,
			"Total":    total,
			"HasNext":  int64(page*pageSize) < total,
			"HasPrev":  page > 1,
		}))
	}
}

func (h *Handler) adminView(c *gin.Context, data gin.H) gin.H {
	if data == nil {
		data = gin.H{}
	}
	data["Site"] = h.loadSite()
	data["CurrentUser"] = middleware.CurrentUser(c)
	if _, exists := data["NavPendingComments"]; !exists {
		var navPending int64
		h.DB.Model(&model.Comment{}).Where("status <> ?", model.CommentStatusNormal).Count(&navPending)
		data["NavPendingComments"] = navPending
	}
	// 后台列表页需要它做「操作后回到原筛选位置」的返回地址
	data["RequestURI"] = c.Request.RequestURI
	// 后台复用了前台的分页模板（partials.html 的 pagination），它内部调用
	// {{ call .T "pg.prev" }} 等文案函数。不注入 T/TF 时模板执行到分页处就中断，
	// 后面的批量操作脚本、admin.js 全都不输出——表现就是「勾选了但已选 0 条」、
	// 「删除按钮点了没反应」。所以后台也必须注入同一套语言函数。
	langCode := middleware.CurrentLang(c)
	tr := i18n.Translator(langCode)
	data["Lang"] = langCode
	data["T"] = tr
	data["TF"] = i18n.TranslatorF(tr)
	return data
}

func (h *Handler) logOp(c *gin.Context, module, action, targetType, targetID, summary string) {
	u := middleware.CurrentUser(c)
	log := &model.OperationLog{
		Module:     module,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Summary:    summary,
		IP:         c.ClientIP(),
		UserAgent:  c.Request.UserAgent(),
		CreatedAt:  time.Now(),
	}
	if u != nil {
		log.OperatorID = u.ID
		log.Operator = u.Username
	}
	service.WriteLog(h.DB, log)
}

// AdminSubscriptions 订阅管理列表
func (h *Handler) AdminSubscriptions() gin.HandlerFunc {
	return func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var total int64
		h.DB.Model(&model.Subscription{}).Count(&total)
		page = clampPage(page, total, pageSize)

		var subs []model.Subscription
		h.DB.Order("created_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&subs)

		// 批量加载用户信息
		var userIDs []uint
		for _, s := range subs {
			userIDs = append(userIDs, s.UserID)
		}
		var users []model.User
		userMap := map[uint]model.User{}
		if len(userIDs) > 0 {
			h.DB.Where("id IN ?", userIDs).Find(&users)
			for _, u := range users {
				userMap[u.ID] = u
			}
		}

		type subItem struct {
			model.Subscription
			User model.User
		}
		var items []subItem
		for _, s := range subs {
			u := userMap[s.UserID]
			items = append(items, subItem{Subscription: s, User: u})
		}

		c.HTML(http.StatusOK, "admin_subscriptions", h.adminView(c, gin.H{
			"Title":         "订阅管理",
			"Subscriptions": items,
			"Page":          page,
			"PageSize":      pageSize,
			"Total":         total,
			"HasNext":       int64(page*pageSize) < total,
			"HasPrev":       page > 1,
		}))
	}
}

// AdminSubscriptionDelete 取消用户订阅
func (h *Handler) AdminSubscriptionDelete() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var sub model.Subscription
		if err := h.DB.First(&sub, id).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "订阅记录不存在"})
			return
		}
		if err := h.DB.Delete(&sub).Error; err != nil {
			log.Printf("[AdminSubscriptionDelete] 删除订阅失败 id=%s: %v", id, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "取消订阅失败"})
			return
		}
		h.logOp(c, "subscription", "delete", "subscription", id, "取消用户订阅")
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// AdminReports 举报管理
func (h *Handler) AdminReports() gin.HandlerFunc {
	return func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		const pageSize = 20

		var total int64
		countQ := h.DB.Model(&model.CommentReport{})
		countQ.Count(&total)

		var reports []model.CommentReport
		h.DB.Preload("Comment").Preload("Comment.User").Preload("Comment.Article").
			Order("created_at DESC").
			Offset((page - 1) * pageSize).Limit(pageSize).Find(&reports)

		c.HTML(http.StatusOK, "admin_reports", h.adminView(c, gin.H{
			"Title":    "举报管理",
			"Reports":  reports,
			"Page":     page,
			"PageSize": pageSize,
			"Total":    total,
			"HasNext":  int64(page*pageSize) < total,
			"HasPrev":  page > 1,
		}))
	}
}

// AdminReportHandle 处理举报
func (h *Handler) AdminReportHandle() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		action := c.PostForm("action")
		if action != "delete" && action != "ignore" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的处理操作"})
			return
		}

		errAlreadyHandled := errors.New("report already handled")
		err := h.DB.Transaction(func(tx *gorm.DB) error {
			var report model.CommentReport
			if err := tx.First(&report, id).Error; err != nil {
				return err
			}
			if report.Status != 0 {
				return errAlreadyHandled
			}
			if action == "delete" {
				var cm model.Comment
				err := tx.First(&cm, report.CommentID).Error
				if err == nil {
					if err := tx.Model(&cm).UpdateColumn("status", model.CommentStatusHidden).Error; err != nil {
						return err
					}
				} else if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
			}
			return tx.Model(&report).Update("status", 1).Error
		})
		if err != nil {
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				c.JSON(http.StatusNotFound, gin.H{"error": "举报不存在"})
			case errors.Is(err, errAlreadyHandled):
				c.JSON(http.StatusBadRequest, gin.H{"error": "举报已处理"})
			default:
				log.Printf("[AdminReportHandle] 处理举报失败 id=%s: %v", id, err)
				c.JSON(http.StatusInternalServerError, gin.H{"error": "处理举报失败"})
			}
			return
		}
		h.logOp(c, "report", "handle", "report", id, "处理举报: "+action)
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// AdminLevels 等级称号管理
func (h *Handler) AdminLevels() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == "POST" {
			var configs []model.LevelConfig
			if err := h.DB.Order("level ASC").Find(&configs).Error; err != nil {
				log.Printf("[AdminLevels] 读取等级配置失败: %v", err)
				c.String(http.StatusInternalServerError, "读取等级配置失败")
				return
			}

			type levelUpdate struct {
				level int
				title string
				exp   *int
			}
			updates := make([]levelUpdate, 0, len(configs))
			for _, lc := range configs {
				title := c.PostForm("title_" + strconv.Itoa(lc.Level))
				var expPtr *int
				if exp := strings.TrimSpace(c.PostForm("exp_" + strconv.Itoa(lc.Level))); exp != "" {
					v, err := strconv.Atoi(exp)
					if err != nil || v < 0 {
						c.String(http.StatusBadRequest, "经验值必须是非负整数")
						return
					}
					expPtr = &v
				}
				if title != "" || expPtr != nil {
					updates = append(updates, levelUpdate{level: lc.Level, title: title, exp: expPtr})
				}
			}

			if len(updates) > 0 {
				err := h.DB.Transaction(func(tx *gorm.DB) error {
					for _, u := range updates {
						values := map[string]any{}
						if u.title != "" {
							values["title"] = u.title
						}
						if u.exp != nil {
							values["exp_threshold"] = *u.exp
						}
						if err := tx.Model(&model.LevelConfig{}).
							Where("level = ?", u.level).Updates(values).Error; err != nil {
							return err
						}
					}
					return nil
				})
				if err != nil {
					log.Printf("[AdminLevels] 更新等级配置失败: %v", err)
					c.String(http.StatusInternalServerError, "更新等级配置失败")
					return
				}
			}

			// 重新加载全局阈值
			model.LoadLevelThresholds(h.DB)
			h.logOp(c, "level", "update", "level", "", "更新等级配置")
			c.Redirect(http.StatusFound, "/admin/levels?ok=1")
			return
		}
		levels := service.GetAllLevelTitles(h.DB)
		// 兜底：如果数据库为空，显示默认配置
		if len(levels) == 0 {
			levels = []model.LevelConfig{
				{Level: 1, Title: "初来乍到", ExpThreshold: 0},
				{Level: 2, Title: "略有小成", ExpThreshold: 100},
				{Level: 3, Title: "渐入佳境", ExpThreshold: 500},
				{Level: 4, Title: "炉火纯青", ExpThreshold: 1000},
				{Level: 5, Title: "登峰造极", ExpThreshold: 2000},
				{Level: 6, Title: "一代宗师", ExpThreshold: 5000},
				{Level: 7, Title: "", ExpThreshold: 1000000},
			}
		}
		c.HTML(http.StatusOK, "admin_levels", h.adminView(c, gin.H{
			"Title":  "等级管理",
			"Levels": levels,
			"Saved":  c.Query("ok") == "1",
		}))
	}
}
