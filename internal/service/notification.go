package service

import (
	"gorm.io/gorm"

	"fool_blog_go/internal/model"
)

// Notify 创建一条站内通知。给自己发的通知会被忽略。
func Notify(db *gorm.DB, userID, actorID uint, ntype string, articleID, commentID uint) {
	if userID == 0 || userID == actorID {
		return
	}
	db.Create(&model.Notification{
		UserID:    userID,
		ActorID:   actorID,
		Type:      ntype,
		ArticleID: articleID,
		CommentID: commentID,
	})
}

// CountUnread 返回用户未读通知数量。
func CountUnread(db *gorm.DB, userID uint) int64 {
	var n int64
	db.Model(&model.Notification{}).Where("user_id = ? AND is_read = ?", userID, false).Count(&n)
	return n
}
