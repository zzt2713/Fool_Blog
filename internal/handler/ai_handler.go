package handler

import (
	"log"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/ai"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
)

// 同一篇文章的 AI 点评生成在进程内合并：并发请求只调用一次外部 AI，
// 其余请求等结果，避免并发刷同一文章消耗多份额度。
type aiReviewCall struct {
	done   chan struct{}
	review string
	err    error
}

var (
	aiReviewMu    sync.Mutex
	aiReviewCalls = map[uint]*aiReviewCall{}
)

// generateAIReview 调用外部 AI 生成点评并保存；同一文章同时只会发起一次调用。
func (h *Handler) generateAIReview(article *model.Article) (string, error) {
	aiReviewMu.Lock()
	if call, ok := aiReviewCalls[article.ID]; ok {
		aiReviewMu.Unlock()
		<-call.done
		return call.review, call.err
	}
	call := &aiReviewCall{done: make(chan struct{})}
	aiReviewCalls[article.ID] = call
	aiReviewMu.Unlock()

	review, err := ai.Review(article.Title, article.ContentMD)
	if err == nil {
		// 条件更新：只在 ai_review 仍为空时写入，避免并发覆盖已有点评
		res := h.DB.Model(&model.Article{}).
			Where("id = ? AND (ai_review = '' OR ai_review IS NULL)", article.ID).
			UpdateColumn("ai_review", review)
		if res.Error != nil {
			err = res.Error
		} else if res.RowsAffected == 0 {
			// 已被其他请求写入，读回现有内容
			var fresh model.Article
			if e := h.DB.Select("ai_review").First(&fresh, article.ID).Error; e == nil && fresh.AIReview != "" {
				review = fresh.AIReview
			}
		}
	}
	call.review, call.err = review, err
	aiReviewMu.Lock()
	delete(aiReviewCalls, article.ID)
	aiReviewMu.Unlock()
	close(call.done)
	return review, err
}

// AIReview generates (or returns cached) AI review for an article.
func (h *Handler) AIReview() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var article model.Article
		if err := h.DB.Where("id = ? AND status = ?", id, model.ArticleStatusPublished).First(&article).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "文章不存在"})
			return
		}

		review := article.AIReview
		if review == "" {
			var err error
			review, err = h.generateAIReview(&article)
			if err != nil {
				log.Printf("[AI] 生成/保存点评失败 article=%d: %v", article.ID, err)
				c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "AI 点评生成失败"})
				return
			}
			log.Printf("[AI] 文章点评已保存 article=%d", article.ID)
		}
		rendered, err := service.RenderAIReview(review)
		if err != nil {
			log.Printf("[AI] 渲染点评失败 article=%d: %v", article.ID, err)
			c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "AI 点评渲染失败"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"review": review, "rendered": rendered}})
	}
}
