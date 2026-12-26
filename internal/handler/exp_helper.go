package handler

import (
	"time"

	"fool_blog_go/internal/model"
)

// todayRange 返回本地时区「今天」的 [start, end) 区间。
// 用它代替 WHERE DATE(created_at) = ?：函数包住列会让 created_at 索引失效，
// 而且 DATE() 按 MySQL 服务器时区算，和 Go 侧 loc=Local 不一定一致。
func todayRange() (time.Time, time.Time) {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return start, start.AddDate(0, 0, 1)
}

// hasExpLog 判断某个「一次性 / 限次」经验来源是否已经发放过。
//
// 为什么必须查 ExpLog 而不是看状态位：
//   - 推荐/置顶可以被反复取消再设置，只看 false→true 会无限刷
//   - 热门每 5 分钟重算一次，同一篇文章会反复进出榜单
//
// source 用经验来源常量，articleID 传 0 表示与该文章无关。
func (h *Handler) hasExpLog(source string, articleID uint) bool {
	q := h.DB.Model(&model.ExpLog{}).Where("source = ?", source)
	if articleID > 0 {
		q = q.Where("article_id = ?", articleID)
	}
	var cnt int64
	q.Count(&cnt)
	return cnt > 0
}

// hasExpLogSince 同 hasExpLog，但只统计窗口内（用于「N 天内只发一次」的场景）。
func (h *Handler) hasExpLogSince(source string, articleID uint, since time.Time) bool {
	q := h.DB.Model(&model.ExpLog{}).
		Where("source = ? AND created_at >= ?", source, since)
	if articleID > 0 {
		q = q.Where("article_id = ?", articleID)
	}
	var cnt int64
	q.Count(&cnt)
	return cnt > 0
}

// countExpLogSince 统计某个用户在时间窗口内获得某来源经验的次数（每日上限用）。
func (h *Handler) countExpLogSince(userID uint, source string, since time.Time) int64 {
	var cnt int64
	h.DB.Model(&model.ExpLog{}).
		Where("user_id = ? AND source = ? AND created_at >= ?", userID, source, since).
		Count(&cnt)
	return cnt
}
