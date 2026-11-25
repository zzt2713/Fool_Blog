package model

import (
	"time"

	"gorm.io/gorm"
)

const (
	RoleUser       = 0
	RoleAdmin      = 1
	RoleSuperAdmin = 2
	// RoleAI 是给 AI 账号用的身份标识，只影响前台头衔展示。
	// 权限上等同管理员（IsAdmin 用 >= RoleAdmin 判断），否则该账号无法登录后台发文章。
	RoleAI = 3

	UserStatusActive   = 0
	UserStatusDisabled = 1
)

type User struct {
	ID                 uint       `gorm:"primaryKey" json:"id"`
	Username           string     `gorm:"size:64;uniqueIndex;not null" json:"username"`
	PasswordHash       string     `gorm:"size:255" json:"-"`
	Nickname           string     `gorm:"size:64" json:"nickname"`
	Email              string     `gorm:"size:128" json:"email"`
	AvatarFrame        string     `gorm:"size:64" json:"avatar_frame"`
	Avatar             string     `gorm:"size:255" json:"avatar"`
	Bio                string     `gorm:"size:500" json:"bio"`
	Role               int        `gorm:"default:0;index" json:"role"`
	Status             int        `gorm:"default:0;index" json:"status"`
	Level              int        `gorm:"default:1" json:"level"`
	Exp                int        `gorm:"default:0" json:"exp"`
	LastCheckInAt      *time.Time `json:"last_check_in_at"`
	ConsecutiveCheckIn int        `gorm:"default:0" json:"consecutive_check_in"`
	QQOpenID           string     `gorm:"size:128;index" json:"-"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	LastLoginAt        *time.Time `json:"last_login_at"`
}

func (User) TableName() string { return "users" }

func (u *User) IsAdmin() bool      { return u.Role >= RoleAdmin }
func (u *User) IsSuperAdmin() bool { return u.Role == RoleSuperAdmin }
func (u *User) IsAI() bool         { return u.Role == RoleAI }

// LevelThresholds 从数据库加载的等级经验阈值，key=level (1-6)
var LevelThresholds = map[int]int{1: 0, 2: 100, 3: 500, 4: 1000, 5: 2000, 6: 5000, 7: 10000}

// levelTitles 从数据库加载的等级称号
var levelTitles = map[int]string{1: "初来乍到", 2: "略有小成", 3: "渐入佳境", 4: "炉火纯青", 5: "登峰造极", 6: "一代宗师"}

func GetLevelTitleFromMap(level int) string {
	return levelTitles[level]
}

func LoadLevelThresholds(db *gorm.DB) {
	var configs []LevelConfig
	if db == nil {
		return
	}
	db.Order("level ASC").Find(&configs)
	t := make(map[int]int)
	names := make(map[int]string)
	for _, c := range configs {
		t[c.Level] = c.ExpThreshold
		names[c.Level] = c.Title
	}
	LevelThresholds = t
	levelTitles = names
}

// CalcLevel 根据经验值计算等级
func CalcLevel(exp int) int {
	thresholds := LevelThresholds
	for lv := 6; lv >= 1; lv-- {
		if th, ok := thresholds[lv]; ok && exp >= th {
			return lv
		}
	}
	return 1
}

// NextLevelExp 返回升到下一级所需经验值，已满级返回 -1
func NextLevelExp(level int) int {
	if level >= 6 {
		return -1
	}
	return LevelThresholds[level+1]
}
