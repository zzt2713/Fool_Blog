package service

import (
	"log"
	"time"

	"fool_blog_go/internal/model"

	"gorm.io/gorm"
)

// GrantExp 给用户增加经验值，并自动升级
func GrantExp(db *gorm.DB, userID uint, amount int, source string, articleID ...uint) {
	if amount <= 0 {
		return
	}
	// 原来是「读出来 → 内存加 → 写回」，并发时后写覆盖先写会丢经验。
	// 改成一条 SQL 原子自增 exp，再在事务里按新值算等级。
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.User{}).Where("id = ?", userID).
			UpdateColumn("exp", gorm.Expr("exp + ?", amount)).Error; err != nil {
			return err
		}
		var u model.User
		if err := tx.Select("id", "username", "exp", "level").First(&u, userID).Error; err != nil {
			return err
		}
		newLevel := model.CalcLevel(u.Exp)
		if newLevel > u.Level {
			if err := tx.Model(&model.User{}).Where("id = ?", userID).
				UpdateColumn("level", newLevel).Error; err != nil {
				return err
			}
			log.Printf("[Level] 用户 %s 升级到 Lv.%d (exp=%d)", u.Username, newLevel, u.Exp)
		}
		return nil
	})
	if err != nil {
		return
	}
	// 记录经验日志
	aid := uint(0)
	if len(articleID) > 0 {
		aid = articleID[0]
	}
	db.Create(&model.ExpLog{
		UserID:    userID,
		Amount:    amount,
		Source:    source,
		ArticleID: aid,
		CreatedAt: time.Now(),
	})
}

// GetLevelTitle 获取等级称号
func GetLevelTitle(db *gorm.DB, level int) string {
	var lc model.LevelConfig
	if err := db.Where("level = ?", level).First(&lc).Error; err != nil {
		// fallback
		switch level {
		case 1:
			return "初来乍到"
		case 2:
			return "略有小成"
		case 3:
			return "渐入佳境"
		case 4:
			return "炉火纯青"
		case 5:
			return "登峰造极"
		case 6:
			return "一代宗师"
		default:
			return "初来乍到"
		}
	}
	return lc.Title
}

// GetAllLevelTitles 获取所有等级称号配置
func GetAllLevelTitles(db *gorm.DB) []model.LevelConfig {
	var configs []model.LevelConfig
	db.Order("level ASC").Find(&configs)
	return configs
}
