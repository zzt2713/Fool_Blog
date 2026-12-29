package handler

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"fool_blog_go/internal/model"
)

type countingLogger struct {
	logger.Interface
	n *int
}

func (l countingLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	*l.n++
	if l.Interface != nil {
		l.Interface.Trace(ctx, begin, fc, err)
	}
}

func TestLoadNeighborArticlesKeepsFractionalDisplayTime(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:neighbors?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Article{}); err != nil {
		t.Fatal(err)
	}

	base := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	articles := []model.Article{
		{ID: 11, Title: "earlier-fraction", Status: model.ArticleStatusPublished, DisplayTime: base.Add(100 * time.Millisecond)},
		{ID: 12, Title: "current", Status: model.ArticleStatusPublished, DisplayTime: base.Add(500 * time.Millisecond)},
		{ID: 13, Title: "later-fraction", Status: model.ArticleStatusPublished, DisplayTime: base.Add(900 * time.Millisecond)},
		{ID: 14, Title: "ai-neighbor", Status: model.ArticleStatusPublished, IsAI: true, DisplayTime: base.Add(700 * time.Millisecond)},
		{ID: 15, Title: "draft-neighbor", Status: model.ArticleStatusDraft, DisplayTime: base.Add(600 * time.Millisecond)},
	}
	for i := range articles {
		if err := db.Create(&articles[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	var current model.Article
	if err := db.First(&current, 12).Error; err != nil {
		t.Fatal(err)
	}

	queries := 0
	h := &Handler{DB: db.Session(&gorm.Session{Logger: countingLogger{Interface: logger.Default.LogMode(logger.Silent), n: &queries}})}
	prev, next := h.loadNeighborArticles(&current)
	if queries != 1 {
		t.Fatalf("neighbor lookup used %d queries, want 1", queries)
	}
	if prev == nil || prev.ID != 11 {
		t.Fatalf("prev = %#v, want article 11 within the same second", prev)
	}
	if next == nil || next.ID != 13 {
		t.Fatalf("next = %#v, want article 13 within the same second", next)
	}
}

func TestLoadNeighborArticlesHonorsAIPool(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:neighbors-ai?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Article{}); err != nil {
		t.Fatal(err)
	}

	base := time.Date(2026, 12, 29, 11, 0, 0, 0, time.UTC)
	articles := []model.Article{
		{ID: 21, Title: "ai-prev", Status: model.ArticleStatusPublished, IsAI: true, DisplayTime: base.Add(100 * time.Millisecond)},
		{ID: 22, Title: "ai-current", Status: model.ArticleStatusPublished, IsAI: true, DisplayTime: base.Add(500 * time.Millisecond)},
		{ID: 23, Title: "human-between", Status: model.ArticleStatusPublished, DisplayTime: base.Add(700 * time.Millisecond)},
		{ID: 24, Title: "ai-next", Status: model.ArticleStatusPublished, IsAI: true, DisplayTime: base.Add(900 * time.Millisecond)},
	}
	for i := range articles {
		if err := db.Create(&articles[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	h := &Handler{DB: db}
	prev, next := h.loadNeighborArticles(&articles[1])
	if prev == nil || prev.ID != 21 {
		t.Fatalf("ai prev = %#v, want article 21", prev)
	}
	if next == nil || next.ID != 24 {
		t.Fatalf("ai next = %#v, want article 24", next)
	}
}
