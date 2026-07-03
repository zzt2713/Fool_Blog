package model

type LevelConfig struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	Level       int    `gorm:"uniqueIndex;not null" json:"level"`
	Title       string `gorm:"size:64;not null" json:"title"`
	ExpThreshold int   `gorm:"not null" json:"exp_threshold"`
}

func (LevelConfig) TableName() string { return "level_configs" }
