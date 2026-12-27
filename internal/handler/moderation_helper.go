package handler

import (
	"log"

	"fool_blog_go/internal/ai"
	"fool_blog_go/internal/moderation"
)

// checkUserText 对评论 / 留言做双层审核：
//  1. uapis 敏感词快速过滤（site_settings.profanity_enabled 开关，接口异常时降级放行不卡用户）
//  2. 原有 AI 语义审核（防广告引流、隐晦违规等）
//
// kind 为「评论」或「留言」，用于返回用户友好的提示文案。
func (h *Handler) checkUserText(content, kind string) (safe bool, reason string) {
	site := h.loadSite()
	if site.ProfanityEnabled && site.ProfanityAPIKey != "" {
		ok, hits, err := moderation.CheckProfanity(content, site.ProfanityAPIKey)
		if err != nil {
			log.Printf("[Moderation] %s敏感词接口异常，降级放行后续由 AI 审核: %v", kind, err)
		} else if !ok {
			r := moderation.FormatReason(hits)
			return false, kind + "包含不当词汇：" + r
		}
	}

	// 保留原 AI 审核逻辑
	safe, aiReason, aiErr := ai.CheckComment(content)
	if aiErr != nil {
		log.Printf("[AI] %s审核失败: %v", kind, aiErr)
		return true, ""
	}
	if !safe {
		return false, aiReason
	}
	return true, ""
}
