package model

import "time"

const (
	CommentStatusNormal = 0
	CommentStatusHidden = 1
)

type Comment struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	ArticleID uint      `gorm:"index" json:"article_id"`
	Article   *Article  `gorm:"foreignKey:ArticleID" json:"article,omitempty"`
	UserID    uint      `gorm:"index" json:"user_id"`
	User      *User     `gorm:"foreignKey:UserID" json:"user,omitempty"`
	ParentID  uint      `gorm:"default:0;index" json:"parent_id"`
	Parent    *Comment  `gorm:"foreignKey:ParentID" json:"parent,omitempty"`
	Content   string    `gorm:"type:text;not null" json:"content"`
	Status    int       `gorm:"default:0;index" json:"status"`
	LikeCount int       `gorm:"default:0;index" json:"like_count"`
	IP        string    `gorm:"size:64" json:"ip"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Comment) TableName() string { return "comments" }

type CommentLike struct {
	ID        uint `gorm:"primaryKey"`
	CommentID uint `gorm:"index;uniqueIndex:idx_comment_user"`
	UserID    uint `gorm:"index;uniqueIndex:idx_comment_user"`
}

func (CommentLike) TableName() string { return "comment_likes" }

type CommentReport struct {
	ID        uint      `gorm:"primaryKey"`
	CommentID uint      `gorm:"index"`
	Comment   *Comment  `gorm:"foreignKey:CommentID"`
	UserID    uint      `gorm:"index"`
	Reason    string    `gorm:"size:255"`
	Status    int       `gorm:"default:0;index"` // 0=pending, 1=handled
	CreatedAt time.Time `gorm:"autoCreateTime"`
}

func (CommentReport) TableName() string { return "comment_reports" }
