package service

import (
	"log"

	"gorm.io/gorm"

	"fool_blog_go/internal/model"
)

// Notify 创建一条站内通知。给自己发的通知会被忽略。
func Notify(db *gorm.DB, userID, actorID uint, ntype string, articleID, commentID uint) {
	if userID == 0 || userID == actorID {
		return
	}
	// 点赞类通知按「接收者 + 操作者 + 类型 + 文章 + 评论」去重：
	// 反复点赞→取消→再点赞不应该每次都新建一条通知
	if ntype == model.NotifyArticleLiked || ntype == model.NotifyCommentLiked {
		var cnt int64
		if err := db.Model(&model.Notification{}).
			Where("user_id = ? AND actor_id = ? AND type = ? AND article_id = ? AND comment_id = ?",
				userID, actorID, ntype, articleID, commentID).
			Count(&cnt).Error; err == nil && cnt > 0 {
			return
		}
	}
	if err := db.Create(&model.Notification{
		UserID:    userID,
		ActorID:   actorID,
		Type:      ntype,
		ArticleID: articleID,
		CommentID: commentID,
	}).Error; err != nil {
		log.Printf("[Notify] 创建通知失败 user=%d actor=%d type=%s: %v", userID, actorID, ntype, err)
	}
}

// CountUnread 返回用户未读通知数量。
func CountUnread(db *gorm.DB, userID uint) int64 {
	var n int64
	if err := db.Model(&model.Notification{}).Where("user_id = ? AND is_read = ?", userID, false).Count(&n).Error; err != nil {
		log.Printf("[Notify] 统计未读通知失败 user=%d: %v", userID, err)
	}
	return n
}
