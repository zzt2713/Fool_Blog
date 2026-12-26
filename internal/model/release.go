package model

import "time"

// ReleaseNote 是前台「更新公告」弹窗的数据。
// 每次在后台发布一条新的 ReleaseNote，前台所有访客关掉弹窗后，
// 下一次有新记录发布时会再弹一次（前端用 localStorage 记录已看过的 ID）。
type ReleaseNote struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Title       string    `gorm:"size:255;not null" json:"title"`
	Author      string    `gorm:"size:64" json:"author"`
	ContentMD   string    `gorm:"type:longtext" json:"content_md"`
	ContentHTML string    `gorm:"type:longtext" json:"content_html"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (ReleaseNote) TableName() string { return "release_notes" }
