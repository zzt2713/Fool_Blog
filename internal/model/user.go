package model

import (
	"sync"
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
	GitHubID           string     `gorm:"column:github_id;size:64;index" json:"-"`
	SessionVersion     int        `gorm:"default:0" json:"-"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	LastLoginAt        *time.Time `json:"last_login_at"`
}

func (User) TableName() string { return "users" }

func (u *User) IsAdmin() bool      { return u.Role >= RoleAdmin }
func (u *User) IsSuperAdmin() bool { return u.Role == RoleSuperAdmin }
func (u *User) IsAI() bool         { return u.Role == RoleAI }

// LevelThresholds 从数据库加载的等级经验阈值，key=level。
// 实际生效的是 LoadLevelThresholds 从 level_configs 载入的值；
// 这里的默认值只用于数据库不可用时的兜底。层数不写死，加等级只需加配置。
var (
	levelMu         sync.RWMutex
	LevelThresholds = map[int]int{1: 0, 2: 100, 3: 500, 4: 1000, 5: 2000, 6: 5000, 7: 100000}
	// levelTitles 从数据库加载的等级称号（第 7 级称号留空，后台可填）
	levelTitles = map[int]string{1: "初来乍到", 2: "略有小成", 3: "渐入佳境", 4: "炉火纯青", 5: "登峰造极", 6: "一代宗师", 7: ""}
)

func GetLevelTitleFromMap(level int) string {
	levelMu.RLock()
	defer levelMu.RUnlock()
	return levelTitles[level]
}

func GetLevelThreshold(level int) int {
	levelMu.RLock()
	defer levelMu.RUnlock()
	return LevelThresholds[level]
}

func LoadLevelThresholds(db *gorm.DB) {
	var configs []LevelConfig
	if db == nil {
		return
	}
	if err := db.Order("level ASC").Find(&configs).Error; err != nil {
		return
	}
	t := make(map[int]int)
	names := make(map[int]string)
	for _, c := range configs {
		t[c.Level] = c.ExpThreshold
		names[c.Level] = c.Title
	}
	levelMu.Lock()
	LevelThresholds = t
	levelTitles = names
	levelMu.Unlock()
}

// CalcLevel 根据经验值计算等级。
// 上限从 LevelThresholds 动态取，不写死数字——加等级只需往配置表插一行。
func CalcLevel(exp int) int {
	levelMu.RLock()
	defer levelMu.RUnlock()
	maxLv := 1
	for lv := range LevelThresholds {
		if lv > maxLv {
			maxLv = lv
		}
	}
	for lv := maxLv; lv >= 1; lv-- {
		if th, ok := LevelThresholds[lv]; ok && exp >= th {
			return lv
		}
	}
	return 1
}

// NextLevelExp 返回升到下一级所需经验值，已满级（配置里没有更高一级）返回 -1
func NextLevelExp(level int) int {
	levelMu.RLock()
	defer levelMu.RUnlock()
	next, ok := LevelThresholds[level+1]
	if !ok {
		return -1
	}
	return next
}
