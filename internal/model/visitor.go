package model

import "time"

// VisitorStats 全站访问统计（单行记录）
type VisitorStats struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Date       string    `gorm:"size:10;uniqueIndex" json:"date"`
	TodayCount int64     `json:"today_count"`
	// 索引是给 SELECT MAX(total_count) 用的：没索引时全表扫描，
	// middleware 每请求都会算一次（已加 60s 缓存，索引作为双保险）。
	TotalCount int64     `gorm:"index" json:"total_count"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (VisitorStats) TableName() string { return "visitor_stats" }

// VisitorLog 每日 IP 去重日志
type VisitorLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Date      string    `gorm:"size:10;index:idx_ip_date,unique" json:"date"`
	IP        string    `gorm:"size:45;index:idx_ip_date,unique" json:"ip"`
	CreatedAt time.Time `json:"created_at"`
}

func (VisitorLog) TableName() string { return "visitor_logs" }
