package service

import (
	"gorm.io/gorm"

	"fool_blog_go/internal/model"
)

// AI 专区相关的统一判断入口。
//
// 判定依据是文章上的 articles.is_ai 显式标记，不是「作者是不是 AI 账号」——
// 这样 AI 账号自己发普通文章时不会被误收进专区，用户也可以把任意文章标记为 AI 发布。
//
// 站点设置里的 site_settings.ai_author_id 只决定「勾选 AI 发布时文章挂到哪个账号」。

// AIAuthorID 返回配置的 AI 作者用户 ID；未配置时返回 0。
func AIAuthorID(db *gorm.DB) uint {
	var site model.SiteSetting
	if err := db.Select("ai_author_id").First(&site).Error; err != nil {
		return 0
	}
	if site.AIAuthorID == nil {
		return 0
	}
	return *site.AIAuthorID
}

// ExcludeAI 给查询追加「排除 AI 发布文章」条件。
// 用 is_ai = false 而非 author_id <> x，AI 作者发的普通文章仍会出现在归档与全部文章。
func ExcludeAI(q *gorm.DB) *gorm.DB {
	return q.Where("is_ai = ?", false)
}

// OnlyAI 给查询追加「只保留 AI 发布文章」条件。
func OnlyAI(q *gorm.DB) *gorm.DB {
	return q.Where("is_ai = ?", true)
}
