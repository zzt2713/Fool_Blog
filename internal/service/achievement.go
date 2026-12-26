package service

import (
	"fmt"
	"log"

	"fool_blog_go/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 一次性成就的经验奖励。成就靠 AchievementClaim 记录「已领取」，不可重复，
// 所以额度可以给得比日常行为大很多。
const (
	ExpFirstArticle = 100  // 首次发文
	ExpArticles10   = 200  // 累计 10 篇
	ExpArticles50   = 500  // 累计 50 篇
	ExpArticles100  = 1200 // 累计 100 篇
	ExpStreak7      = 100  // 连续签到 7 天
	ExpStreak30     = 400  // 连续签到 30 天
)

// achievement 描述一个一次性成就的判定条件。
type achievement struct {
	Source string // ExpLog 里记录的来源，用于去重
	Amount int    // 奖励经验
	Check  func(db *gorm.DB, userID uint) (bool, error)
	Label  string
}

// 文章数量类成就：统计已发布文章数
func countPublished(db *gorm.DB, userID uint) (int64, error) {
	var n int64
	err := db.Model(&model.Article{}).
		Where("author_id = ? AND status = ?", userID, model.ArticleStatusPublished).
		Count(&n).Error
	return n, err
}

var achievements = []achievement{
	{
		Source: "ach_first_article", Amount: ExpFirstArticle, Label: "首次发文",
		Check: func(db *gorm.DB, uid uint) (bool, error) {
			n, err := countPublished(db, uid)
			return n >= 1, err
		},
	},
	{
		Source: "ach_articles_10", Amount: ExpArticles10, Label: "累计 10 篇文章",
		Check: func(db *gorm.DB, uid uint) (bool, error) {
			n, err := countPublished(db, uid)
			return n >= 10, err
		},
	},
	{
		Source: "ach_articles_50", Amount: ExpArticles50, Label: "累计 50 篇文章",
		Check: func(db *gorm.DB, uid uint) (bool, error) {
			n, err := countPublished(db, uid)
			return n >= 50, err
		},
	},
	{
		Source: "ach_articles_100", Amount: ExpArticles100, Label: "累计 100 篇文章",
		Check: func(db *gorm.DB, uid uint) (bool, error) {
			n, err := countPublished(db, uid)
			return n >= 100, err
		},
	},
}

// CheckAchievements 检查并发放用户未领取的一次性成就。
// 在读经验的相关入口调用（发文章、签到后），开销是一次 COUNT + 若干次 COUNT，
// 用户量不大的博客完全可接受；不放在高频路径（如每次浏览）上。
func CheckAchievements(db *gorm.DB, userID uint) {
	for _, a := range achievements {
		awardAchievement(db, userID, a.Source, a.Label, a.Amount, a.Check)
	}
}

// CheckStreakAchievement 连续签到里程碑的一次性成就（7 天 / 30 天）。
// 注意和 checkin 里按天叠加的 streak 奖励不同：这里是「累计达成过」的一次性大额奖励。
func CheckStreakAchievement(db *gorm.DB, userID uint, consecutive int) {
	if consecutive >= 7 {
		awardAchievement(db, userID, "ach_streak_7", "连续签到 7 天", ExpStreak7, nil)
	}
	if consecutive >= 30 {
		awardAchievement(db, userID, "ach_streak_30", "连续签到 30 天", ExpStreak30, nil)
	}
}

func awardAchievement(db *gorm.DB, userID uint, source, label string, amount int, check func(*gorm.DB, uint) (bool, error)) {
	granted := false
	err := db.Transaction(func(tx *gorm.DB) error {
		// 兼容历史数据：旧版本只用 exp_logs 记录已领取，没有 achievement_claims。
		var legacyCount int64
		if err := tx.Model(&model.ExpLog{}).
			Where("user_id = ? AND source = ?", userID, source).
			Count(&legacyCount).Error; err != nil {
			return err
		}
		if legacyCount > 0 {
			return nil
		}
		if check != nil {
			ok, err := check(tx, userID)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
		}

		// 唯一索引 (user_id, source) 作为并发幂等锁：只有成功插入领取记录的事务才能发奖。
		claim := &model.AchievementClaim{UserID: userID, Source: source}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(claim)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}

		if err := GrantExpChecked(tx, userID, amount, source); err != nil {
			return err
		}
		if err := notifyAchievement(tx, userID, label, amount); err != nil {
			return err
		}
		granted = true
		return nil
	})
	if err != nil {
		log.Printf("[成就] 用户 %d 发放「%s」失败: %v", userID, label, err)
		return
	}
	if granted {
		log.Printf("[成就] 用户 %d 达成「%s」，奖励 %d EXP", userID, label, amount)
	}
}

// notifyAchievement 给用户写一条成就通知。
// 不能用 service.Notify：那个函数会跳过「接收者 == 触发者」的通知，
// 而成就正是自己触发的，必须直接建记录。
func notifyAchievement(db *gorm.DB, userID uint, label string, amount int) error {
	return db.Create(&model.Notification{
		UserID: userID,
		Type:   model.NotifyAchievement,
		Text:   fmt.Sprintf("%s +%d EXP", label, amount),
	}).Error
}
