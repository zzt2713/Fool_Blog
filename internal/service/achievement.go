package service

import (
	"fmt"
	"log"

	"fool_blog_go/internal/model"

	"gorm.io/gorm"
)

// 一次性成就的经验奖励。成就靠 ExpLog 记录「已领取」，不可重复，
// 所以额度可以给得比日常行为大很多。
const (
	ExpFirstArticle   = 100 // 首次发文
	ExpArticles10     = 200 // 累计 10 篇
	ExpArticles50     = 500 // 累计 50 篇
	ExpArticles100    = 1200 // 累计 100 篇
	ExpStreak7        = 100 // 连续签到 7 天
	ExpStreak30       = 400 // 连续签到 30 天
)

// achievement 描述一个一次性成就的判定条件。
type achievement struct {
	Source string // ExpLog 里记录的来源，用于去重
	Amount int    // 奖励经验
	Check  func(db *gorm.DB, userID uint) bool
	Label  string
}

// 文章数量类成就：统计已发布文章数
func countPublished(db *gorm.DB, userID uint) int64 {
	var n int64
	db.Model(&model.Article{}).
		Where("author_id = ? AND status = ?", userID, model.ArticleStatusPublished).
		Count(&n)
	return n
}

var achievements = []achievement{
	{
		Source: "ach_first_article", Amount: ExpFirstArticle, Label: "首次发文",
		Check: func(db *gorm.DB, uid uint) bool { return countPublished(db, uid) >= 1 },
	},
	{
		Source: "ach_articles_10", Amount: ExpArticles10, Label: "累计 10 篇文章",
		Check: func(db *gorm.DB, uid uint) bool { return countPublished(db, uid) >= 10 },
	},
	{
		Source: "ach_articles_50", Amount: ExpArticles50, Label: "累计 50 篇文章",
		Check: func(db *gorm.DB, uid uint) bool { return countPublished(db, uid) >= 50 },
	},
	{
		Source: "ach_articles_100", Amount: ExpArticles100, Label: "累计 100 篇文章",
		Check: func(db *gorm.DB, uid uint) bool { return countPublished(db, uid) >= 100 },
	},
}

// CheckAchievements 检查并发放用户未领取的一次性成就。
// 在读经验的相关入口调用（发文章、签到后），开销是一次 COUNT + 若干次 COUNT，
// 用户量不大的博客完全可接受；不放在高频路径（如每次浏览）上。
func CheckAchievements(db *gorm.DB, userID uint) {
	for _, a := range achievements {
		// 已经领过就跳过
		var cnt int64
		db.Model(&model.ExpLog{}).
			Where("user_id = ? AND source = ?", userID, a.Source).
			Count(&cnt)
		if cnt > 0 {
			continue
		}
		if !a.Check(db, userID) {
			continue
		}
		GrantExp(db, userID, a.Amount, a.Source)
		notifyAchievement(db, userID, a.Label, a.Amount)
		log.Printf("[成就] 用户 %d 达成「%s」，奖励 %d EXP", userID, a.Label, a.Amount)
	}
}

// CheckStreakAchievement 连续签到里程碑的一次性成就（7 天 / 30 天）。
// 注意和 checkin 里按天叠加的 streak 奖励不同：这里是「累计达成过」的一次性大额奖励。
func CheckStreakAchievement(db *gorm.DB, userID uint, consecutive int) {
	if consecutive >= 7 {
		var cnt int64
		db.Model(&model.ExpLog{}).Where("user_id = ? AND source = ?", userID, "ach_streak_7").Count(&cnt)
		if cnt == 0 {
			GrantExp(db, userID, ExpStreak7, "ach_streak_7")
			notifyAchievement(db, userID, "连续签到 7 天", ExpStreak7)
			log.Printf("[成就] 用户 %d 连续签到 7 天，奖励 %d EXP", userID, ExpStreak7)
		}
	}
	if consecutive >= 30 {
		var cnt int64
		db.Model(&model.ExpLog{}).Where("user_id = ? AND source = ?", userID, "ach_streak_30").Count(&cnt)
		if cnt == 0 {
			GrantExp(db, userID, ExpStreak30, "ach_streak_30")
			notifyAchievement(db, userID, "连续签到 30 天", ExpStreak30)
			log.Printf("[成就] 用户 %d 连续签到 30 天，奖励 %d EXP", userID, ExpStreak30)
		}
	}
}

// notifyAchievement 给用户写一条成就通知。
// 不能用 service.Notify：那个函数会跳过「接收者 == 触发者」的通知，
// 而成就正是自己触发的，必须直接建记录。
func notifyAchievement(db *gorm.DB, userID uint, label string, amount int) {
	db.Create(&model.Notification{
		UserID: userID,
		Type:   model.NotifyAchievement,
		Text:   fmt.Sprintf("%s +%d EXP", label, amount),
	})
}
