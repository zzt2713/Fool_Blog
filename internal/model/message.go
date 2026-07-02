package model

import "time"

const (
	MessageStatusNormal = 0
	MessageStatusHidden = 1
)

type Message struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index" json:"user_id"`
	User      *User     `gorm:"foreignKey:UserID" json:"user,omitempty"`
	Nickname  string    `gorm:"size:64" json:"nickname"`
	Content   string    `gorm:"type:text;not null" json:"content"`
	Status    int       `gorm:"default:0;index" json:"status"`
	IP        string    `gorm:"size:64" json:"ip"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Message) TableName() string { return "messages" }