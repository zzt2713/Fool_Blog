package main

import (
	"html/template"
	"log"
	"net/http"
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

// newArticleWindow 判定「新文章」的时间窗口，模板里用 isNew 展示 NEW 角标。
const newArticleWindow = 72 * time.Hour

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
	// 只信任本机 nginx。gin 默认信任任意代理，客户端只要自带一个 X-Forwarded-For
	// 就能伪造 ClientIP，把登录限制、AI 点评限流、发信限流和访客去重全部绕过去。
	_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1"})
	r.Use(gin.Recovery(),
		// 图片/字体/视频本身已经是压缩格式，再过一遍 gzip 只会变大（webp 实测反而多十几字节）并白烧 CPU
		gzip.Gzip(gzip.DefaultCompression, gzip.WithExcludedExtensions([]string{
			".png", ".gif", ".jpeg", ".jpg", ".webp", ".avif", ".ico", ".svg",
			".woff", ".woff2", ".ttf", ".otf", ".mp4", ".webm", ".mp3",
			".zip", ".gz", ".apk", ".pdf",
		})),
		middleware.RequestLogger())

	// 静态资源的路由与缓存头必须注册在 LoadCurrentUser / TrackVisitor 之前：
	// gin 在注册路由时就固定了它的中间件链，后 Use 的中间件不会套到已注册的路由上。
	// 放在后面的话，每个 CSS/图片请求都会查一次当前用户和访客统计（实测 5 条 SQL）。
	r.Use(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/static/") || strings.HasPrefix(c.Request.URL.Path, "/uploads/") {
			c.Header("Cache-Control", "public, max-age=86400")
		}
		c.Next()
	})
	r.Static("/static", "static")
	r.Static("/uploads", "uploads")
	// 独立静态站点（学校作业等），走 /homework 独立前缀，不命中 /static 的缓存策略
	r.Static("/homework", "static/homework")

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
		// navCtx 为导航模板注入链接后缀："" 走旧版页面，"_new" 走新版页面。
		// 保留原页面上下文，使 nav-body 仍可取到 .Site / .CurrentUser 等字段。
		"navCtx": func(data any, suffix string) map[string]any {
			out := map[string]any{"Suffix": suffix}
			if m, ok := data.(map[string]any); ok {
				for k, v := range m {
					out[k] = v
				}
			} else if h, ok := data.(gin.H); ok {
				for k, v := range h {
					out[k] = v
				}
			}
			return out
		},
		"formatTime": func(t time.Time) string { return t.Format("2006-01-02 15:04") },
		"formatInputTime": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return ""
			}
			return t.Format("2006-01-02T15:04")
		},
		"formatDateOnly": func(t time.Time) string { return t.Format("01-02") },
		// isNew 判断文章是否为「最近 N 天内发布」，供模板展示 NEW 角标。
		// 以 PublishedAt 为准（草稿写多久都不影响）；未发布/时间为空时返回 false。
		"isNew": func(t *time.Time) bool {
			if t == nil || t.IsZero() {
				return false
			}
			return time.Since(*t) <= newArticleWindow
		},
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
		"mul": func(a, b int) int { return a * b },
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
		// tagIcon 按标签名挑一枚 Font Awesome 图标。
		// Tag 模型没有图标字段，这里用名字哈希做稳定映射：
		// 同一个标签名每次都得到同一枚图标，不会刷新就变。
		// 先匹配常见技术关键词，命中就用语义图标；否则走哈希兜底。
		"tagIcon": func(name string) string {
			n := strings.ToLower(name)
			// 关键词 → 图标（按顺序匹配，先到先得）。
			// 注意：短词（如 ui、db、js）容易误伤，这里只用足够长的词，
			// 并把更具体的词排在前面（linux 要在 ui 之前）。
			keywords := []struct {
				keys []string
				icon string
			}{
				// 语言 / 运行时（放在最前，避免 "go" 误伤 "django" 之类）
				{[]string{"python", "py"}, "fa-python"},
				{[]string{"golang", "go语言", "go"}, "fa-code"},
				{[]string{"javascript", "typescript", "vue", "react", "node"}, "fa-paint-brush"},
				{[]string{"c++", "cpp", "c#", "c语言"}, "fa-code"},
				{[]string{"java", "kotlin", "swift"}, "fa-coffee"},
				{[]string{"rust", "zig"}, "fa-cogs"},
				// 工具 / 平台
				{[]string{"git", "github", "gitee", "版本控制"}, "fa-code-fork"},
				{[]string{"linux", "shell", "bash", "终端", "命令"}, "fa-terminal"},
				{[]string{"docker", "k8s", "kubernetes", "容器"}, "fa-cubes"},
				{[]string{"mysql", "sql", "数据库", "redis", "mongodb"}, "fa-database"},
				{[]string{"ai", "gpt", "claude", "codex", "llm", "人工智能", "大模型"}, "fa-magic"},
				{[]string{"claude code", "cursor", "copilot", "编程助手"}, "fa-magic"},
				// 领域
				{[]string{"前端", "css", "html", "web", "网页"}, "fa-paint-brush"},
				{[]string{"网络安全", "安全", "渗透", "ctf", "加密"}, "fa-shield"},
				{[]string{"算法", "数据结构", "leetcode", "刷题"}, "fa-cube"},
				{[]string{"调试", "debug", "bug", "报错"}, "fa-bug"},
				{[]string{"部署", "运维", "nginx", "服务器"}, "fa-server"},
				{[]string{"性能", "优化", "调优"}, "fa-tachometer"},
				{[]string{"测试", "单元测试", "test"}, "fa-check-square-o"},
				// 生活 / 内容
				{[]string{"读书", "阅读", "书评", "笔记"}, "fa-book"},
				{[]string{"学习", "教程", "入门"}, "fa-graduation-cap"},
				{[]string{"期末", "考试", "复习", "课程"}, "fa-graduation-cap"},
				{[]string{"摄影", "光影", "照片", "相机"}, "fa-camera"},
				{[]string{"设计", "视觉", "排版", "ui"}, "fa-magic"},
				{[]string{"公告", "通知", "声明"}, "fa-bullhorn"},
				{[]string{"工具", "效率", "软件"}, "fa-cogs"},
				{[]string{"咖啡", "茶", "美食"}, "fa-coffee"},
				{[]string{"音乐", "歌单"}, "fa-music"},
				{[]string{"游戏", "game"}, "fa-gamepad"},
				{[]string{"旅行", "游记"}, "fa-plane"},
				{[]string{"思考", "哲学", "杂谈"}, "fa-lightbulb-o"},
				{[]string{"日常", "日记", "随想", "生活"}, "fa-pencil"},
				{[]string{"随笔"}, "fa-pencil"},
			}
			for _, kw := range keywords {
				for _, k := range kw.keys {
					if strings.Contains(n, k) {
						return kw.icon
					}
				}
			}
			// 兜底：按名字哈希取一枚中性图标，保证同名同图标
			fallback := []string{
				"fa-tag", "fa-bookmark-o", "fa-file-text-o", "fa-folder-o",
				"fa-hashtag", "fa-star-o", "fa-circle-o", "fa-square-o",
			}
			var sum int
			for _, r := range name {
				sum = sum*31 + int(r)
			}
			if sum < 0 {
				sum = -sum
			}
			return fallback[sum%len(fallback)]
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
			case "login":
				return "登录"
			case "comment":
				return "发表评论"
			case "guestbook":
				return "留言"
			case "article":
				return "发布文章"
			case "like_received":
				return "评论被点赞"
			case "checkin":
				return "签到打卡"
			case "comment_received":
				return "文章被评论"
			case "article_liked":
				return "文章被点赞"
			case "register":
				return "注册账号"
			case "read_article":
				return "阅读文章"
			case "article_shared":
				return "分享文章"
			case "article_shared_author":
				return "文章被分享"
			case "checkin_streak_3":
				return "连续签到 3 天"
			case "checkin_streak_7":
				return "连续签到 7 天"
			case "checkin_streak_14":
				return "连续签到 14 天"
			case "checkin_streak_30":
				return "连续签到 30 天"
			case "profile_avatar":
				return "设置头像"
			case "profile_nickname":
				return "设置昵称"
			case "profile_bio":
				return "填写个人简介"
			case "favorite_article":
				return "收藏文章"
			case "favorite_author":
				return "文章被收藏"
			case "admin_grant":
				return "官方赠送经验"
			case "visitor":
				return "每日访问"
			default:
				return s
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

	h := handler.New(db, cfg)
	r.NoRoute(h.NotFound())

	// 前台
	r.GET("/", h.Index())
	r.GET("/home", h.HomeV2())
	r.GET("/article/:slug", h.ArticleDetail())
	r.GET("/search", h.Search())
	r.GET("/tags", h.TagList())
	r.GET("/tag/:id", h.TagDetail())
	r.GET("/archive", h.Archive())
	r.GET("/album", h.Album())
	r.GET("/album_thumb/:key", h.AlbumThumb())
	r.GET("/rss", h.RSS())
	r.GET("/sitemap.xml", h.Sitemap())
	r.GET("/robots.txt", h.Robots())
	r.GET("/api/wallpaper", h.WallpaperProxy())
	r.GET("/about", h.About())
	r.GET("/guestbook", h.Guestbook())
	r.GET("/user/:id", h.UserProfile())
	r.GET("/user/:id/contributions", h.ContributionCalendar())
	r.POST("/guestbook", middleware.AuthRequired(), h.Guestbook())

	// 新版页面（与旧版并存：同 handler，按路由后缀渲染 *_new 模板）
	r.GET("/archive_new", h.Archive())
	r.GET("/album_new", h.Album())
	r.GET("/tags_new", h.TagList())
	r.GET("/tag_new/:id", h.TagDetail())
	r.GET("/search_new", h.Search())
	r.GET("/about_new", h.About())
	r.GET("/guestbook_new", h.Guestbook())
	r.POST("/guestbook_new", middleware.AuthRequired(), h.Guestbook())
	r.GET("/user_new/:id", h.UserProfile())
	r.GET("/user_new/:id/contributions", h.ContributionCalendar())
	r.GET("/article_new/:slug", h.ArticleDetail())
	r.GET("/me_new", h.ProfilePage())
	r.POST("/me_new", h.ProfileUpdate())
	r.GET("/me/notifications_new", h.NotificationsPage())
	r.POST("/article/:id/like", h.LikeArticle())
	r.POST("/article/:id/favorite", middleware.AuthRequired(), h.FavoriteArticle())
	r.POST("/article/:id/comment", middleware.AuthRequired(), h.PostComment())
	r.POST("/comment/:comment_id/like", middleware.AuthRequired(), h.LikeComment())
	r.POST("/comment/:comment_id/report", middleware.AuthRequired(), h.ReportComment())
	r.GET("/api/ai-review/:id", middleware.AIRateLimit(), h.AIReview())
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
	r.GET("/login_new", h.LoginPage())
	r.POST("/login_new", middleware.LoginRateLimit(), h.LoginSubmit())
	r.GET("/register_new", h.RegisterPage())
	r.POST("/register_new", h.RegisterSubmit())

	// 忘记密码
	r.GET("/forgot", h.ForgotPage())
	r.POST("/forgot", h.ForgotSubmit())
	r.GET("/forgot_new", h.ForgotPage())
	r.POST("/forgot_new", h.ForgotSubmit())
	r.GET("/reset", h.ResetPage())
	r.POST("/reset", h.ResetSubmit())
	r.GET("/reset_new", h.ResetPage())
	r.POST("/reset_new", h.ResetSubmit())

	// QQ OAuth
	r.GET("/auth/qq", h.QQLogin())
	r.GET("/auth/qq/callback", h.QQCallback())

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
		me.GET("/contributions", h.ContributionCalendar())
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
		admin.GET("/articles/:id/restore", h.AdminArticleRestore())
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
	admin.GET("/fetch-image", h.AdminFetchImage())
	}

	// API（Android App）
	api := r.Group("/api")
	{
		api.POST("/login", h.APILogin())
		api.POST("/qq-login", h.APIQQLogin())
		api.POST("/register", h.APIRegister())
		api.GET("/version", h.APIVersion())
		api.GET("/articles", h.APIArticles())
		api.GET("/archive/articles", h.ArchiveArticles())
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
					"display_time": now,
				})
				go h.PublishHooks(&due[i])
			}
		}
	}()

	// 回收站文章 30 天后彻底清理（启动时执行一次，之后每天一次）
	go func() {
		purgeTrash := func() {
			deadline := time.Now().AddDate(0, 0, -30)
			trashCond := "deleted_at IS NOT NULL AND deleted_at < ?"
			db.Exec("DELETE FROM article_tags WHERE article_id IN (SELECT id FROM articles WHERE "+trashCond+")", deadline)
			db.Exec("DELETE FROM article_likes WHERE article_id IN (SELECT id FROM articles WHERE "+trashCond+")", deadline)
			db.Exec("DELETE FROM favorites WHERE article_id IN (SELECT id FROM articles WHERE "+trashCond+")", deadline)
			db.Exec("DELETE FROM read_records WHERE article_id IN (SELECT id FROM articles WHERE "+trashCond+")", deadline)
			db.Exec("DELETE FROM notifications WHERE article_id IN (SELECT id FROM articles WHERE "+trashCond+")", deadline)
			db.Exec("DELETE FROM comment_likes WHERE comment_id IN (SELECT id FROM comments WHERE article_id IN (SELECT id FROM articles WHERE "+trashCond+"))", deadline)
			db.Exec("DELETE FROM comment_reports WHERE comment_id IN (SELECT id FROM comments WHERE article_id IN (SELECT id FROM articles WHERE "+trashCond+"))", deadline)
			db.Exec("DELETE FROM comments WHERE article_id IN (SELECT id FROM articles WHERE "+trashCond+")", deadline)
			db.Exec("DELETE FROM articles WHERE "+trashCond, deadline)
		}
		for {
			purgeTrash()
			time.Sleep(24 * time.Hour)
		}
	}()

	// 日志归档：操作日志保留 90 天，经验流水保留 2 年（贡献热力图依赖近一年数据，等级按 user.exp 计算不受影响）
	go func() {
		archiveLogs := func() {
			now := time.Now()
			db.Exec("DELETE FROM operation_logs WHERE created_at < ?", now.AddDate(0, 0, -90))
			db.Exec("DELETE FROM exp_logs WHERE created_at < ?", now.AddDate(0, 0, -730))
		}
		for {
			archiveLogs()
			time.Sleep(24 * time.Hour)
		}
	}()

	log.Printf("[Fool Blog] 监听 %s", cfg.App.Addr)
	if err := http.ListenAndServe(cfg.App.Addr, headAsGet{h: r}); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
	_ = db
}

func loadTemplates(r *gin.Engine) {
	patterns := []string{
		"templates/*.html",
		"templates/*.xml",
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

type headAsGet struct{ h http.Handler }

func (w headAsGet) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodHead {
		r = r.Clone(r.Context())
		r.Method = http.MethodGet
	}
	w.h.ServeHTTP(rw, r)
}