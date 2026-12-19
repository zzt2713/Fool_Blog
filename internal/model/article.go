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
	IsTop        int        `gorm:"default:0;index" json:"is_top"`
	PinExpireAt  *time.Time `gorm:"index" json:"pin_expire_at"`
	PinLocked    bool       `gorm:"default:false" json:"pin_locked"`
	PinHidden    bool       `gorm:"default:false" json:"pin_hidden"`
	PinBottom    bool       `gorm:"default:false" json:"pin_bottom"`
	IsRecommended bool      `gorm:"default:false;index" json:"is_recommended"`
	ViewCount    int        `gorm:"default:0" json:"view_count"`
	// ViewCountSnapshot 是 7 天前 view_count 的快照，由每日定时任务写入。
	// 「近期热门」用 (view_count - ViewCountSnapshot) 算真实增量：
	// 只看累计浏览量的话，老文章发一篇爆款能霸榜到天荒地老；
	// 只看「近 7 天发布」又会让本周突然火起来的老文章上不了榜。
	ViewCountSnapshot int    `gorm:"default:0" json:"-"`
	LikeCount    int        `gorm:"default:0" json:"like_count"`
	CommentCount int        `gorm:"default:0" json:"comment_count"`
	AIReview     string     `gorm:"type:text" json:"ai_review"`
	// IsAI 标记这篇是否为 AI 发布（进 AI 专区，不进归档/全部文章）。
	// 用显式标记而不是「作者是 AI 账号」，这样 AI 账号自己发普通文章也不会被误收进专区。
	IsAI         bool       `gorm:"default:false;index" json:"is_ai"`
	AuthorID     uint       `gorm:"index" json:"author_id"`
	Author       *User      `gorm:"foreignKey:AuthorID" json:"author,omitempty"`
	Tags         []Tag      `gorm:"many2many:article_tags;" json:"tags,omitempty"`
	// Status 与 CreatedAt 的复合索引：相关文章查询按 status 过滤 + created_at 排序，
	// 没有它时 MySQL 要建临时表做文件排序（实测 386ms → 个位数毫秒）。
	Status       int        `gorm:"default:0;index;index:idx_articles_status_created,priority:1;index:idx_articles_scheduled,priority:1" json:"status"`
	CreatedAt    time.Time  `gorm:"index:idx_articles_status_created,priority:2" json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	PublishedAt  *time.Time `json:"published_at"`
	// PublishAt 与 Status 复合：定时发布任务每分钟跑一次
	// 「status=草稿 AND publish_at<=now()」，原来只能走单列索引，实测全表扫 2552ms。
	PublishAt    *time.Time `gorm:"index;index:idx_articles_scheduled,priority:2" json:"publish_at"`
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
