package model

import "time"

const (
	NotifyCommentReply    = "comment_reply"    // 评论被回复
	NotifyCommentReceived = "comment_received" // 文章被评论
	NotifyArticleLiked    = "article_liked"    // 文章被点赞
	NotifyCommentLiked    = "comment_liked"    // 评论被点赞
	NotifyAchievement     = "achievement"      // 达成一次性成就
)

type Notification struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index;not null" json:"user_id"` // 接收者
	ActorID   uint      `gorm:"index" json:"actor_id"`         // 触发者
	Actor     *User     `gorm:"foreignKey:ActorID" json:"actor,omitempty"`
	Type      string    `gorm:"size:32" json:"type"`
	ArticleID uint      `gorm:"index" json:"article_id"`
	CommentID uint      `json:"comment_id"`
	// Text 用于成就等没有触发者的通知，直接存要展示的文案
	// （如「首次发文 +100 EXP」）。其他类型留空。
	Text string `gorm:"size:128" json:"text"`
	IsRead    bool      `gorm:"index;default:false" json:"is_read"`
	CreatedAt time.Time `json:"created_at"`
}

func (Notification) TableName() string { return "notifications" }
