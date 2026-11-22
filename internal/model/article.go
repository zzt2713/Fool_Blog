package model

import (
	"time"

	"gorm.io/gorm"
)

const (
	ArticleStatusDraft     = 0
	ArticleStatusPublished = 1

	ArticleNotTop = 0
	ArticleTop    = 1
)

type Article struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	Title        string     `gorm:"size:255;not null;index" json:"title"`
	Slug         string     `gorm:"size:255;index" json:"slug"`
	Summary      string     `gorm:"size:512" json:"summary"`
	ContentMD    string     `gorm:"type:longtext" json:"content_md"`
	ContentHTML  string     `gorm:"type:longtext" json:"content_html"`
	Cover        string     `gorm:"size:255" json:"cover"`
	CoverPos     string     `gorm:"size:32" json:"cover_pos"`
	Status       int        `gorm:"default:0;index" json:"status"`
	IsTop        int        `gorm:"default:0;index" json:"is_top"`
	PinExpireAt  *time.Time `gorm:"index" json:"pin_expire_at"`
	PinLocked    bool       `gorm:"default:false" json:"pin_locked"`
	PinHidden    bool       `gorm:"default:false" json:"pin_hidden"`
	PinBottom    bool       `gorm:"default:false" json:"pin_bottom"`
	IsRecommended bool      `gorm:"default:false;index" json:"is_recommended"`
	ViewCount    int        `gorm:"default:0" json:"view_count"`
	LikeCount    int        `gorm:"default:0" json:"like_count"`
	CommentCount int        `gorm:"default:0" json:"comment_count"`
	AIReview     string     `gorm:"type:text" json:"ai_review"`
	// IsAI 标记这篇是否为 AI 发布（进 AI 专区，不进归档/全部文章）。
	// 用显式标记而不是「作者是 AI 账号」，这样 AI 账号自己发普通文章也不会被误收进专区。
	IsAI         bool       `gorm:"default:false;index" json:"is_ai"`
	AuthorID     uint       `gorm:"index" json:"author_id"`
	Author       *User      `gorm:"foreignKey:AuthorID" json:"author,omitempty"`
	Tags         []Tag      `gorm:"many2many:article_tags;" json:"tags,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	PublishedAt  *time.Time `json:"published_at"`
	PublishAt    *time.Time `gorm:"index" json:"publish_at"`
	DisplayTime  time.Time  `gorm:"index;not null;default:'1970-01-01 00:00:00'" json:"display_time"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"deleted_at"`
}

func (Article) TableName() string { return "articles" }

type ArticleLike struct {
	ID        uint `gorm:"primaryKey"`
	ArticleID uint `gorm:"index;uniqueIndex:idx_article_user"`
	UserID    uint `gorm:"index;uniqueIndex:idx_article_user"`
}

func (ArticleLike) TableName() string { return "article_likes" }
