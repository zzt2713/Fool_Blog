package model

import "time"

// AchievementClaim 记录用户已领取的一次性成就。
// 唯一索引 (user_id, source) 用于并发检查时的幂等控制。
type AchievementClaim struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"not null;uniqueIndex:idx_achievement_user_source" json:"user_id"`
	Source    string    `gorm:"size:32;not null;uniqueIndex:idx_achievement_user_source" json:"source"`
	CreatedAt time.Time `json:"created_at"`
}

func (AchievementClaim) TableName() string { return "achievement_claims" }
