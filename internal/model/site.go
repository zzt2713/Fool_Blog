package model

import "time"

type SiteSetting struct {
	ID                    uint       `gorm:"primaryKey" json:"id"`
	SiteName              string     `gorm:"size:128" json:"site_name"`
	SiteSubtitle          string     `gorm:"size:255" json:"site_subtitle"`
	WelcomeText           string     `gorm:"size:255" json:"welcome_text"`
	FooterText            string     `gorm:"size:255" json:"footer_text"`
	FooterExtra           string     `gorm:"type:text" json:"footer_extra"`
	Announcement          string     `gorm:"type:text" json:"announcement"`
	AnnouncementArticleID *uint      `gorm:"index" json:"announcement_article_id"`
	AboutArticleID        *uint      `gorm:"index" json:"about_article_id"`
	PrivacyArticleID      *uint      `gorm:"index" json:"privacy_article_id"`
	TermsArticleID        *uint      `gorm:"index" json:"terms_article_id"`
	AuthorID              *uint      `gorm:"index" json:"author_id"`
	AuthorIntro           string     `gorm:"type:text" json:"author_intro"`
	// AIAuthorID 指向 AI 作者账号；其发布的文章从归档/全部文章/首页主列表排除，
	// 只在首页 AI 专区和 /ai 列表页展示。为空表示未配置，不做任何排除。
	AIAuthorID            *uint      `gorm:"index" json:"ai_author_id"`
	WallpaperAPI          string     `gorm:"size:255" json:"wallpaper_api"`
	CustomWallpaper       string     `gorm:"size:255" json:"custom_wallpaper"`
	EnableWallpaper       bool       `json:"enable_wallpaper"`
	DefaultCover          string     `gorm:"size:255" json:"default_cover"`
	// 站点默认外观：新访客首次访问时用的背景色与主题色（用户可在前台自行覆盖）
	DefaultBgColor      string `gorm:"size:16" json:"default_bg_color"`
	DefaultPrimaryColor string `gorm:"size:16" json:"default_primary_color"`
	// 敏感词快速过滤（uapis profanitycheck）：开启后评论与留言先过词库检测，再走原有 AI 审核
	ProfanityEnabled bool   `gorm:"default:true" json:"profanity_enabled"`
	ProfanityAPIKey  string `gorm:"size:128" json:"profanity_api_key"`
	ICPInfo               string     `gorm:"size:255" json:"icp_info"`
	SecurityRecordInfo    string     `gorm:"size:255" json:"security_record_info"`
	GitHubURL             string     `gorm:"size:255" json:"github_url"`
	BilibiliURL           string     `gorm:"size:255" json:"bilibili_url"`
	CSDNURL               string     `gorm:"size:255" json:"csdn_url"`
	SiteCreatedAt         *time.Time `gorm:"column:site_created_at" json:"site_created_at"`
	// LastSnapshotAt 是浏览量快照（view_count_snapshot）最后一次刷新的时间。
	// 「近 7 天热门」靠 (view_count - snapshot) 算增量，快照刷新周期必须是 7 天；
	// 存时间戳是为了让定时任务能判断「距上次是否已满 7 天」，
	// 而不是每次重启都无条件刷新——那会把所有文章的增量清零。
	LastSnapshotAt        *time.Time `json:"last_snapshot_at"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

func (SiteSetting) TableName() string { return "site_settings" }
