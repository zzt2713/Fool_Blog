package model

import "time"

type ExpLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index;not null" json:"user_id"`
	Amount    int       `gorm:"not null" json:"amount"`
	Source    string    `gorm:"size:32" json:"source"` // login, comment, guestbook, article, like_received, checkin, register, read_article
	ArticleID uint      `gorm:"default:0;index" json:"article_id"`
	CreatedAt time.Time `json:"created_at"`
}

func (ExpLog) TableName() string { return "exp_logs" }
