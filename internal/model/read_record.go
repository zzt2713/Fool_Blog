package model

import "time"

type ReadRecord struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index;not null" json:"user_id"`
	ArticleID uint      `gorm:"index;not null" json:"article_id"`
	ReadAt    time.Time `json:"read_at"`
}

func (ReadRecord) TableName() string { return "read_records" }
