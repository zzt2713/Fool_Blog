package main

import (
	"html/template"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gin-contrib/gzip"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/config"
	"fool_blog_go/internal/database"
	"fool_blog_go/internal/handler"
	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
)

func main() {
	cfg, err := config.Load("config.yaml")
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	db, err := database.Init(cfg)
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	model.LoadLevelThresholds(db)

	r := gin.New()
	r.Use(gin.Recovery(), gzip.Gzip(gzip.DefaultCompression), middleware.RequestLogger())

	// Session
	store := cookie.NewStore([]byte(cfg.Security.SessionKey))
	store.Options(sessions.Options{Path: "/", MaxAge: 7 * 24 * 3600, HttpOnly: true})
	r.Use(sessions.Sessions("foolblog", store))
	r.Use(middleware.LoadCurrentUser(db))
	r.Use(middleware.TrackVisitor(db))

	r.SetFuncMap(template.FuncMap{
		"safehtml":   func(s string) template.HTML { return template.HTML(s) },
		"safeurl":    func(s string) template.URL { return template.URL(s) },
		"hasPrefix":  func(s, prefix string) bool { return strings.HasPrefix(s, prefix) },
		"formatTime": func(t time.Time) string { return t.Format("2006-01-02 15:04") },
		"formatInputTime": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return ""
			}
			return t.Format("2006-01-02T15:04")
		},
		"formatDateOnly": func(t time.Time) string { return t.Format("01-02") },
		"add":            func(a, b int) int { return a + b },
		"sub":            func(a, b int) int { return a - b },
		"mul":            func(a, b int) int { return a * b },
		"pageTotal": func(total int64, pageSize int) int {
			if pageSize <= 0 {
				return 1
			}
			p := int((total + int64(pageSize) - 1) / int64(pageSize))
			if p < 1 {
				p = 1
			}
			return p
		},
		// pageItems 返回要显示的页码列表，0 代表省略号占位
		"pageItems": func(page int, total int64, pageSize, window int) []int {
			last := 1
			if pageSize > 0 {
				last = int((total + int64(pageSize) - 1) / int64(pageSize))
			}
			if last < 1 {
				last = 1
			}
			if page < 1 {
				page = 1
			}
			if page > last {
				page = last
			}
			set := map[int]bool{1: true, last: true, page: true}
			for i := 1; i <= window; i++ {
				if page-i >= 1 {
					set[page-i] = true
				}
				if page+i <= last {
					set[page+i] = true
				}
			}
			keys := make([]int, 0, len(set))
			for k := range set {
				keys = append(keys, k)
			}
			sort.Ints(keys)
			out := make([]int, 0, len(keys)+2)
			prev := 0
			for _, k := range keys {
				if prev != 0 && k-prev > 1 {
					out = append(out, 0)
				}
				out = append(out, k)
				prev = k
			}
			return out
		},
		"firstChar": func(s string) string {
			if s == "" {
				return "?"
			}
			runes := []rune(s)
			return string(runes[0])
		},
		"levelTitle": func(level int) string {
				var lc model.LevelConfig
				if err := database.DB.Where("level = ?", level).First(&lc).Error; err == nil {
					return lc.Title
				}
				return ""
			},
			"expSourceDesc": func(s string) string {
				switch s {
				case "login": return "登录"
				case "comment": return "发表评论"
				case "guestbook": return "留言"
				case "article": return "发布文章"
				case "like_received": return "评论被点赞"
				case "checkin": return "签到打卡"
				case "comment_received": return "文章被评论"
				case "article_liked": return "文章被点赞"
				case "register": return "注册账号"
				case "read_article": return "阅读文章"
				case "article_shared": return "分享文章"
				case "article_shared_author": return "文章被分享"
				case "checkin_streak_3": return "连续签到 3 天"
				case "checkin_streak_7": return "连续签到 7 天"
				case "checkin_streak_14": return "连续签到 14 天"
				case "checkin_streak_30": return "连续签到 30 天"
				case "profile_avatar": return "设置头像"
				case "profile_nickname": return "设置昵称"
				case "profile_bio": return "填写个人简介"
				case "favorite_article": return "收藏文章"
									case "favorite_author": return "文章被收藏"
					case "admin_grant": return "官方赠送经验"
					case "visitor": return "每日访问"
					default: return s
				}
			},
			"wordCount": func(s string) int {
			count := 0
			inWord := false
			for _, r := range s {
				if unicode.Is(unicode.Han, r) {
					count++
					inWord = false
				} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
					if !inWord {
						count++
						inWord = true
					}
				} else {
					inWord = false
				}
			}
			return count
		},
		"readTime": func(words int) string {
			if words <= 0 {
				return ""
			}
			min := (words + 199) / 200
			if min < 1 {
				min = 1
			}
			return "预计 " + strconv.Itoa(min) + " 分钟"
		},
		"siteUptime": func(seconds int) string {
			if seconds <= 0 {
				return "不到 1 天"
			}
			days := seconds / 86400
			hours := (seconds % 86400) / 3600
			if days > 0 {
				return strconv.Itoa(days) + " 天 " + strconv.Itoa(hours) + " 小时"
			}
			if hours > 0 {
				mins := (seconds % 3600) / 60
				return strconv.Itoa(hours) + " 小时 " + strconv.Itoa(mins) + " 分钟"
			}
			return strconv.Itoa(seconds) + " 秒"
		},
	})
	loadTemplates(r)

	r.Static("/static", "static")
	r.Static("/uploads", "uploads")

	h := handler.New(db, cfg)
	r.NoRoute(h.NotFound())

	// 前台
	r.GET("/", h.Index())
	r.GET("/article/:slug", h.ArticleDetail())
	r.GET("/search", h.Search())
	r.GET("/tags", h.TagList())
	r.GET("/tag/:id", h.TagDetail())
	r.GET("/archive", h.Archive())
	r.GET("/about", h.About())
	r.GET("/guestbook", h.Guestbook())
		r.GET("/user/:id", h.UserProfile())
	r.POST("/guestbook", middleware.AuthRequired(), h.Guestbook())
	r.POST("/article/:id/like", h.LikeArticle())
		r.POST("/article/:id/favorite", middleware.AuthRequired(), h.FavoriteArticle())
	r.POST("/article/:id/comment", middleware.AuthRequired(), h.PostComment())
	r.POST("/comment/:comment_id/like", middleware.AuthRequired(), h.LikeComment())
	r.POST("/comment/:comment_id/report", middleware.AuthRequired(), h.ReportComment())
	r.GET("/api/ai-review/:id", h.AIReview())
	r.POST("/subscribe", middleware.AuthRequired(), h.Subscribe())
	r.POST("/unsubscribe", middleware.AuthRequired(), h.Unsubscribe())
		r.POST("/article/:id/read", middleware.AuthRequired(), h.ReadArticle())
		r.POST("/article/:id/share", middleware.AuthRequired(), h.ShareArticle())

	// 登录注册
	r.GET("/login", h.LoginPage())
	r.POST("/login", middleware.LoginRateLimit(), h.LoginSubmit())
	r.GET("/register", h.RegisterPage())
	r.POST("/register", h.RegisterSubmit())
	r.POST("/register/send-code", h.SendVerifyCode())
	r.POST("/logout", h.Logout())

	// 忘记密码
	r.GET("/forgot", h.ForgotPage())
	r.POST("/forgot", h.ForgotSubmit())
	r.GET("/reset", h.ResetPage())
	r.POST("/reset", h.ResetSubmit())

	// 个人中心
	me := r.Group("/me", middleware.AuthRequired())
	{
		me.GET("", h.ProfilePage())
		me.POST("", h.ProfileUpdate())
		me.POST("/avatar", h.UploadAvatar())
		me.POST("/avatar/random", h.RandomAvatar())
		me.POST("/avatar/frame", h.SetAvatarFrame())
		me.GET("/avatar/frames", h.ListAvatarFrames())
		me.GET("/checkin/calendar", h.CheckInCalendar())
		me.POST("/checkin", h.CheckIn())
		me.GET("/notifications", h.NotificationsPage())
	}

	// 后台
	admin := r.Group("/admin", middleware.AdminRequired())
	{
		admin.GET("", h.Dashboard())
		admin.GET("/api/visitor-stats", h.VisitorStatsAPI())

		admin.GET("/articles", h.AdminArticles())
		admin.GET("/articles/new", h.AdminArticleNew())
		admin.POST("/articles", h.AdminArticleCreate())
		admin.GET("/articles/:id/edit", h.AdminArticleEdit())
		admin.POST("/articles/:id", h.AdminArticleUpdate())
		admin.POST("/articles/:id/delete", h.AdminArticleDelete())
		admin.POST("/articles/:id/notify", h.AdminArticleNotify())
		admin.POST("/articles/:id/pin", h.AdminArticlePin())
		admin.POST("/articles/import", h.AdminArticleImport())
		admin.GET("/articles/:id/export", h.AdminArticleExport())
		admin.POST("/articles/export/zip", h.AdminArticleExportZip())
		admin.GET("/articles/:id/preview", h.AdminArticlePreview())

		admin.GET("/tags", h.AdminTags())
		admin.POST("/tags", h.AdminTagCreate())
		admin.POST("/tags/:id", h.AdminTagUpdate())
		admin.POST("/tags/:id/delete", h.AdminTagDelete())

		admin.GET("/comments", h.AdminComments())
		admin.POST("/comments/:id/delete", h.AdminCommentDelete())

		admin.GET("/messages", h.AdminMessages())
		admin.POST("/messages/:id/delete", h.AdminMessageDelete())

		admin.GET("/subscriptions", h.AdminSubscriptions())
		admin.POST("/subscriptions/:id/delete", h.AdminSubscriptionDelete())

		admin.GET("/reports", h.AdminReports())
		admin.POST("/reports/:id/handle", h.AdminReportHandle())

		admin.GET("/users", h.AdminUsers())
		admin.POST("/users/:id/role", h.AdminUserRole())
		admin.POST("/users/:id/status", h.AdminUserStatus())
		admin.POST("/users/:id/delete", h.AdminUserDelete())
		admin.POST("/users/:id/reset-password", h.AdminResetPassword())
		admin.POST("/users/:id/grant-exp", h.AdminGrantExp())
		admin.POST("/users/:id/notify", h.AdminNotifyUser())

		admin.GET("/site", h.AdminSite())
		admin.POST("/site", h.AdminSiteUpdate())

		admin.GET("/logs", h.AdminLogs())

		admin.GET("/levels", h.AdminLevels())
		admin.POST("/levels", h.AdminLevels())

		admin.POST("/upload/article", h.UploadArticleImage())
		admin.POST("/upload/cover", h.UploadCover())
	}

	// API（Android App）
	api := r.Group("/api")
	{
		api.POST("/login", h.APILogin())
		api.POST("/register", h.APIRegister())
		api.GET("/version", h.APIVersion())
		api.GET("/articles", h.APIArticles())
		api.GET("/articles/:slug", h.APIArticleDetail())
		api.GET("/articles/:slug/comments", h.APIArticleComments())
		api.GET("/tags", h.APITags())
		api.GET("/tags/:id", h.APITagArticles())
		api.GET("/guestbook", h.APIGuestbook())
		api.POST("/guestbook", middleware.AuthRequired(), h.APIGuestbook())
		api.GET("/me", middleware.AuthRequired(), h.APIMe())
		api.POST("/logout", h.APILogout())
		api.POST("/checkin", middleware.AuthRequired(), h.APICheckIn())
		api.POST("/article/:id/like", h.APIArticleLike())
		api.POST("/article/:id/favorite", middleware.AuthRequired(), h.APIArticleFavorite())
		api.POST("/article/:id/comment", middleware.AuthRequired(), h.APIArticleComment())
		api.POST("/user/update", middleware.AuthRequired(), h.APIUserUpdate())
		api.POST("/comment/:comment_id/like", middleware.AuthRequired(), h.APICommentLike())
		api.GET("/user/:id/favorites", h.APIUserFavorites())
		api.GET("/user/:id/comments", h.APIUserComments())
		api.GET("/user/:id/profile", h.APIUserProfile())
		api.GET("/user/:id/articles", h.APIUserArticles())
		api.GET("/updates", h.APIUpdates())
		api.GET("/notifications", middleware.AuthRequired(), h.APINotifications())
		api.GET("/notifications/unread-count", middleware.AuthRequired(), h.APIUnreadCount())
		api.POST("/notifications/read", middleware.AuthRequired(), h.APIMarkNotificationsRead())
		api.GET("/articles/search", h.APISearchArticles())
		api.GET("/articles/:slug/related", h.APIRelatedArticles())
		api.POST("/article/:id/read", middleware.AuthRequired(), h.ReadArticle())
		api.POST("/article/:id/share", middleware.AuthRequired(), h.ShareArticle())
		api.GET("/me/checkin/calendar", middleware.AuthRequired(), h.APICheckinCalendar())
		api.GET("/me/read-history", middleware.AuthRequired(), h.APIReadHistory())
	}

	// 自动取消过期的置顶文章（每 10 分钟检查一次）
	go func() {
		for {
			time.Sleep(10 * time.Minute)
			db.Exec("UPDATE articles SET is_top = 0 WHERE is_top = 1 AND pin_expire_at IS NOT NULL AND pin_expire_at < ?", time.Now())
		}
	}()

	// 定时发布（每分钟检查到期文章）
	go func() {
		for {
			time.Sleep(1 * time.Minute)
			var due []model.Article
			db.Where("status = ? AND publish_at IS NOT NULL AND publish_at <= ?", model.ArticleStatusDraft, time.Now()).Find(&due)
			for i := range due {
				now := time.Now()
				db.Model(&due[i]).Updates(map[string]any{
					"status":       model.ArticleStatusPublished,
					"published_at": now,
					"publish_at":   nil,
				})
				go h.PublishHooks(&due[i])
			}
		}
	}()

	log.Printf("[Fool Blog] 监听 %s", cfg.App.Addr)
	if err := r.Run(cfg.App.Addr); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
	_ = db
}

func loadTemplates(r *gin.Engine) {
	patterns := []string{
		"templates/*.html",
		"templates/admin/*.html",
	}
	tmpl := template.New("").Funcs(r.FuncMap)
	for _, p := range patterns {
		files, err := filepath.Glob(p)
		if err != nil {
			log.Fatalf("模板扫描失败: %v", err)
		}
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				log.Fatalf("读取模板失败 %s: %v", f, err)
			}
			tmpl, err = tmpl.Parse(string(b))
			if err != nil {
				log.Fatalf("解析模板失败 %s: %v", f, err)
			}
		}
	}
	r.SetHTMLTemplate(tmpl)
}
