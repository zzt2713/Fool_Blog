package database

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"fool_blog_go/internal/config"
	"fool_blog_go/internal/model"
)

var DB *gorm.DB

func Init(cfg *config.Config) (*gorm.DB, error) {
	var db *gorm.DB
	var err error

	switch cfg.Database.Driver {
	case "mysql":
		dsn := cfg.Database.DSN
		if dsn == "" && cfg.Database.Host != "" {
			dsn = fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local",
				cfg.Database.User, cfg.Database.Password, cfg.Database.Host, cfg.Database.Port, cfg.Database.Name)
		}
		db, err = gorm.Open(mysql.Open(dsn), &gorm.Config{
			Logger:                                   logger.Default.LogMode(logger.Warn),
			DisableForeignKeyConstraintWhenMigrating: true,
		})
	default:
		if err := os.MkdirAll(filepath.Dir(cfg.Database.Path), 0o755); err != nil {
			return nil, err
		}
		db, err = gorm.Open(sqlite.Open(cfg.Database.Path), &gorm.Config{
			Logger: logger.Default.LogMode(logger.Warn),
		})
	}
	if err != nil {
		return nil, err
	}

	// 连接池配置
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	// 压测显示并发 50 时池子会打满（峰值 81），排队拖慢响应。
	// 提到 80/30：80 仍低于 MySQL max_connections=151，留足余量给其他客户端；
	// 空闲保持 30 个，避免突发流量时频繁建连（每次建连要 TCP+认证，约 1~3ms）。
	sqlDB.SetMaxOpenConns(80)
	sqlDB.SetMaxIdleConns(30)
	sqlDB.SetConnMaxLifetime(5 * time.Minute)
	sqlDB.SetConnMaxIdleTime(2 * time.Minute)

	if err := db.AutoMigrate(
		&model.User{},
		&model.Article{},
		&model.Tag{},
		&model.Comment{},
		&model.SiteSetting{},
		&model.OperationLog{},
		&model.ArticleLike{},
		&model.CommentLike{},
		&model.CommentReport{},
		&model.VisitorStats{},
		&model.VisitorLog{},
		&model.Subscription{},
		&model.Message{},
		&model.LevelConfig{},
		&model.ExpLog{},
		&model.AchievementClaim{},
		&model.Favorite{},
		&model.Notification{},
		&model.ReadRecord{},
		&model.ReleaseNote{},
	); err != nil {
		return nil, err
	}

	// article_tags 是 GORM 按 many2many 自动建的中间表，模型里没有对应结构体，
	// 没法用 tag 标注索引。相关文章查询「tag_id IN (...) + ORDER BY created_at」
	// 缺索引时实测 386ms，这里显式补一个复合索引。
	// MySQL 的 CREATE INDEX 不支持 IF NOT EXISTS，先查 information_schema 再决定。
	if !db.Migrator().HasIndex("article_tags", "idx_at_tag") {
		if err := db.Exec(`CREATE INDEX idx_at_tag ON article_tags (tag_id, article_id)`).Error; err != nil {
			log.Printf("[迁移] 创建 article_tags 复合索引失败: %v", err)
		}
	}

	// 高频查询的复合索引：单列索引（user_id、article_id 等）在「按用户/文章过滤 + 按时间/状态过滤」
	// 时只能用到第一列，剩下的条件还要回表逐行判断。以下索引补上组合列，缺哪个建哪个。
	ensureIndex := func(table, name, cols string) {
		if db.Migrator().HasIndex(table, name) {
			return
		}
		if err := db.Exec(fmt.Sprintf("CREATE INDEX %s ON %s (%s)", name, table, cols)).Error; err != nil {
			log.Printf("[迁移] 创建 %s 索引 %s 失败: %v", table, name, err)
		}
	}
	// 经验日志：每日上限判断（user_id + source + created_at）与「今天给这篇文章发过没」（source + article_id + created_at）
	ensureIndex("exp_logs", "idx_explogs_user_source_created", "user_id, source, created_at")
	ensureIndex("exp_logs", "idx_explogs_source_article_created", "source, article_id, created_at")
	// 评论列表：文章详情页按 article_id + status 过滤并按 created_at 排序
	ensureIndex("comments", "idx_comments_article_status_created", "article_id, status, created_at")
	// 通知：未读数统计（user_id + is_read）与通知列表（user_id + created_at 排序）
	ensureIndex("notifications", "idx_notifications_user_read", "user_id, is_read")
	ensureIndex("notifications", "idx_notifications_user_created", "user_id, created_at")
	// 阅读历史：按用户去重取每篇文章最新一条
	ensureIndex("read_records", "idx_read_records_user_article", "user_id, article_id")

	DB = db
	if err := ensureDefaults(db, cfg); err != nil {
		return nil, err
	}
	return db, nil
}

func ensureDefaults(db *gorm.DB, cfg *config.Config) error {
	var count int64
	if err := db.Model(&model.User{}).Where("role = ?", model.RoleAdmin).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		hash, err := bcrypt.GenerateFromPassword([]byte(cfg.Admin.DefaultPassword), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		admin := &model.User{
			Username:     cfg.Admin.DefaultUsername,
			PasswordHash: string(hash),
			Nickname:     "管理员",
			Role:         model.RoleAdmin,
			Status:       model.UserStatusActive,
			CreatedAt:    time.Now(),
			UpdatedAt:    time.Now(),
		}
		if err := db.Create(admin).Error; err != nil {
			return err
		}
		log.Printf("[init] 已创建默认管理员: %s", cfg.Admin.DefaultUsername)
	}

	var settingCount int64
	if err := db.Model(&model.SiteSetting{}).Count(&settingCount).Error; err != nil {
		return err
	}
	if settingCount == 0 {
		now := time.Now()
		s := &model.SiteSetting{
			SiteName:        cfg.App.Name,
			SiteSubtitle:    "记录、思考、分享",
			Announcement:    "欢迎来到 Fool Blog。",
			AuthorIntro:     "一个热爱编码的开发者。",
			WallpaperAPI:    cfg.Wallpaper.API,
			CustomWallpaper: cfg.Wallpaper.CustomURL,
			EnableWallpaper: cfg.Wallpaper.Enabled,
			SiteCreatedAt:   &now,
		}
		if err := db.Create(s).Error; err != nil {
			return err
		}
	} else {
		// 补偿：老记录没有 site_created_at，用 created_at 兜底
		var s model.SiteSetting
		db.First(&s)
		if s.SiteCreatedAt == nil {
			db.Model(&s).Update("site_created_at", s.CreatedAt)
		}
	}

	// 初始化等级称号配置（确保至少 6 条）
	var levelCount int64
	db.Model(&model.LevelConfig{}).Count(&levelCount)
	if levelCount == 0 {
		defaults := []model.LevelConfig{
			{Level: 1, Title: "初来乍到", ExpThreshold: 0},
			{Level: 2, Title: "略有小成", ExpThreshold: 100},
			{Level: 3, Title: "渐入佳境", ExpThreshold: 500},
			{Level: 4, Title: "炉火纯青", ExpThreshold: 1000},
			{Level: 5, Title: "登峰造极", ExpThreshold: 2000},
			{Level: 6, Title: "一代宗师", ExpThreshold: 5000},
		}
		for _, lc := range defaults {
			db.Create(&lc)
		}
	}
	model.LoadLevelThresholds(db)

	// 一次性回填：is_ai 字段是后加的，历史 AI 文章（作者 = 配置的 AI 账号）需要补标记。
	// 只在「还没有任何 is_ai 文章」时执行，避免把此后 AI 账号发的普通文章也标成 AI。
	var siteAI model.SiteSetting
	if err := db.Select("ai_author_id").First(&siteAI).Error; err == nil && siteAI.AIAuthorID != nil {
		var aiCount int64
		db.Model(&model.Article{}).Where("is_ai = ?", true).Count(&aiCount)
		if aiCount == 0 {
			db.Model(&model.Article{}).
				Where("author_id = ? AND is_ai = ?", *siteAI.AIAuthorID, false).
				Update("is_ai", true)
		}
	}

	return nil
}
