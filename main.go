package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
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

	// 关闭 gin 的调试输出：默认 debug 模式会给每条路由打 [GIN-debug] 日志，
	// 线上每分钟几百条，journal 一周就能涨到 GB 级，也影响路由匹配性能。
	gin.SetMode(gin.ReleaseMode)

	r := gin.New()
	// 只信任本机 nginx。gin 默认信任任意代理，客户端只要自带一个 X-Forwarded-For
	// 就能伪造 ClientIP，把登录限制、AI 点评限流、发信限流和访客去重全部绕过去。
	_ = r.SetTrustedProxies([]string{"127.0.0.1", "::1"})
	// 安全响应头放最外层：静态资源、API、页面全部要带
	r.Use(middleware.SecurityHeaders())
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

	// 请求体上限：普通接口 1MB；上传接口按配置的上传大小再留 1MB 给 multipart 边界和表单字段。
	// 放在静态路由之后注册，纯静态请求不会套这层包装。
	uploadBodyLimit := int64(cfg.Upload.MaxSizeMB)*1024*1024 + 1<<20
	r.Use(middleware.BodyLimit(1<<20, uploadBodyLimit))

	// Session
	store := cookie.NewStore([]byte(cfg.Security.SessionKey))
	store.Options(sessions.Options{
		Path:     "/",
		MaxAge:   7 * 24 * 3600,
		HttpOnly: true,
		Secure:   cfg.CookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})
	r.Use(sessions.Sessions("foolblog", store))
	// CSRF 防护：与 Cookie 的 SameSite=Lax 互补，校验跨站写请求的来源。
	// 白名单由配置的站点域名推导，避免硬编码。
	r.Use(middleware.CSRFGuard(csrfAllowedHosts(cfg)))
	// 语言解析要在渲染之前：viewData 里取 context 的 lang 生成 T 函数。
	r.Use(middleware.Lang())
	r.Use(middleware.LoadCurrentUser(db))
	r.Use(middleware.TrackVisitor(db))

	r.SetFuncMap(template.FuncMap{
		"safehtml": func(s string) template.HTML { return template.HTML(s) },
		"safeurl":  func(s string) template.URL { return template.URL(s) },
		// jsonStr 给 <script type="application/ld+json"> 里的字符串用：
		// 模板默认会把 " 转成 &#34;，在 JSON 里等于语法错误，这里改成 JSON 转义。
		// 返回值包成 template.JS 避免二次 HTML 转义。
		"jsonStr": func(s string) template.JS {
			b, err := json.Marshal(s)
			if err != nil {
				return template.JS(`""`)
			}
			// 防止内容里的 </script> 提前闭合脚本块
			out := strings.ReplaceAll(string(b), "</", "<\\/")
			return template.JS(out)
		},
		"hasPrefix": func(s, prefix string) bool { return strings.HasPrefix(s, prefix) },
		// thumbURL 把封面地址转成缩略图地址（同目录同名 + _thumb.webp）。
		// 非 /uploads 开头的（外链、默认封面）原样返回，避免拼出不存在的路径。
		"thumbURL": func(s string) string {
			if !strings.HasPrefix(s, "/uploads/") {
				return s
			}
			base := strings.TrimSuffix(s, filepath.Ext(s))
			return base + "_thumb.webp"
		},
		"formatTime": func(t time.Time) string { return t.Format("2006-01-02 15:04") },
		"formatInputTime": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return ""
			}
			return t.Format("2006-01-02T15:04")
		},
		"formatDateOnly": func(t time.Time) string { return t.Format("01-02") },
		// formatSize 把字节数转成人读的大小（1.2 MB / 340 KB）
		"formatSize": func(v any) string {
			// 接受任意整数类型：模板里 uint64（MemTotal 等）和 int64 都会传进来
			var n int64
			switch x := v.(type) {
			case int64:
				n = x
			case int:
				n = int64(x)
			case uint64:
				n = int64(x)
			case uint:
				n = int64(x)
			default:
				return "-"
			}
			const unit = 1024
			if n < unit {
				return fmt.Sprintf("%d B", n)
			}
			div, exp := int64(unit), 0
			for v := n / unit; v >= unit; v /= unit {
				div *= unit
				exp++
			}
			return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
		},
		// percent 算 a 占 b 的百分比（整数，用于宽度样式）
		"percent": func(a, b int64) int {
			if b <= 0 {
				return 0
			}
			p := int(float64(a) / float64(b) * 100)
			if p > 100 {
				p = 100
			}
			return p
		},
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
			case "like_given":
				return "点赞文章"
			case "comment_liked":
				return "评论被点赞"
			case "author_reply":
				return "回复评论"
			case "article_recommended":
				return "文章被推荐"
			case "article_pinned":
				return "文章被置顶"
			case "article_hot":
				return "文章上热门"
			case "ach_first_article":
				return "成就 · 首次发文"
			case "ach_articles_10":
				return "成就 · 累计 10 篇"
			case "ach_articles_50":
				return "成就 · 累计 50 篇"
			case "ach_articles_100":
				return "成就 · 累计 100 篇"
			case "ach_streak_7":
				return "成就 · 连续签到 7 天"
			case "ach_streak_30":
				return "成就 · 连续签到 30 天"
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
	r.GET("/home", func(c *gin.Context) { c.Redirect(http.StatusMovedPermanently, "/") })
	r.GET("/new_home", func(c *gin.Context) { c.Redirect(http.StatusMovedPermanently, "/") })
	r.GET("/article/:slug", h.ArticleDetail())
	r.GET("/search", h.Search())
	r.GET("/tags", h.TagList())
	r.GET("/tag/:id", h.TagDetail())
	r.GET("/archive", h.Archive())
	r.GET("/posts", h.Posts())
	r.GET("/ai", h.AIPosts())
	r.GET("/album", h.Album())
	r.GET("/album_thumb/:key", h.AlbumThumb())
	r.GET("/rss", h.RSS())
	r.GET("/sitemap.xml", h.Sitemap())
	r.GET("/robots.txt", h.Robots())
	r.GET("/api/wallpaper", h.WallpaperProxy())
	r.GET("/about", h.About())
	r.GET("/guestbook", h.Guestbook())
	// 样式清单：独立静态页，不走模板与 Markdown 渲染
	r.GET("/styles", func(c *gin.Context) { c.File("static/styles.html") })
	r.GET("/user/:id", h.UserProfile())
	r.GET("/user/:id/contributions", h.ContributionCalendar())
	r.POST("/guestbook", middleware.AuthRequired(), middleware.GuestbookRateLimit(), h.Guestbook())
	r.POST("/article/:id/like", h.LikeArticle())
	r.POST("/article/:id/favorite", middleware.AuthRequired(), h.FavoriteArticle())
	r.POST("/article/:id/comment", middleware.AuthRequired(), middleware.CommentRateLimit(), h.PostComment())
	r.POST("/comment/:comment_id/like", middleware.AuthRequired(), h.LikeComment())
	r.POST("/comment/:comment_id/report", middleware.AuthRequired(), h.ReportComment())
	r.GET("/api/ai-review/:id", middleware.AuthRequired(), middleware.AIRateLimit(), h.AIReview())
	// 切换语言：写 cookie 后回到来源页。GET 便于直接访问，POST 供 form 提交（走 CSRF 校验）
	r.GET("/api/language", h.SetLanguage())
	r.POST("/api/language", h.SetLanguage())
	r.POST("/subscribe", middleware.AuthRequired(), h.Subscribe())
	r.POST("/unsubscribe", middleware.AuthRequired(), h.Unsubscribe())
	r.POST("/article/:id/read", middleware.AuthRequired(), h.ReadArticle())
	r.POST("/article/:id/share", middleware.AuthRequired(), h.ShareArticle())

	// 新版前台平行路由（02 现代蓝调）：全部带 _new 后缀，不覆盖任何现有页面。
	// 通过 uiNewMarker 标记渲染 new_* 模板，数据查询与缓存完全复用原 Handler。
	uiNew := r.Group("", handler.UINewMiddleware())
	{
		uiNew.GET("/_new", h.Index())
		uiNew.GET("/new", h.Index())
		uiNew.GET("/home_new", h.Index())
		uiNew.GET("/article_new/:slug", h.ArticleDetail())
		uiNew.GET("/search_new", h.Search())
		uiNew.GET("/tags_new", h.TagList())
		uiNew.GET("/tag_new/:id", h.TagDetail())
		uiNew.GET("/archive_new", h.Archive())
		uiNew.GET("/posts_new", h.Posts())
		uiNew.GET("/ai_new", h.AIPosts())
		uiNew.GET("/album_new", h.Album())
		uiNew.GET("/about_new", h.About())
		uiNew.GET("/guestbook_new", h.Guestbook())
		uiNew.POST("/guestbook_new", middleware.AuthRequired(), middleware.GuestbookRateLimit(), h.Guestbook())
		uiNew.GET("/user_new/:id", h.UserProfile())
		uiNew.GET("/me_new", middleware.AuthRequired(), h.ProfilePage())
		uiNew.POST("/me_new", middleware.AuthRequired(), h.ProfileUpdate())
		uiNew.GET("/me_new/notifications", middleware.AuthRequired(), h.NotificationsPage())
		uiNew.GET("/login_new", h.LoginPage())
		uiNew.POST("/login_new", middleware.LoginRateLimit(), h.LoginSubmit())
		uiNew.GET("/register_new", h.RegisterPage())
		uiNew.POST("/register_new", middleware.RegisterRateLimit(), h.RegisterSubmit())
		uiNew.GET("/forgot_new", h.ForgotPage())
		uiNew.POST("/forgot_new", h.ForgotSubmit())
		uiNew.GET("/reset_new", h.ResetPage())
		uiNew.POST("/reset_new", h.ResetSubmit())
	}

	// 登录注册
	r.GET("/login", h.LoginPage())
	r.POST("/login", middleware.LoginRateLimit(), h.LoginSubmit())
	r.GET("/register", h.RegisterPage())
	r.POST("/register", middleware.RegisterRateLimit(), h.RegisterSubmit())
	r.POST("/register/send-code", h.SendVerifyCode())
	r.POST("/logout", h.Logout())

	// 忘记密码
	r.GET("/forgot", h.ForgotPage())
	r.POST("/forgot", h.ForgotSubmit())
	r.GET("/reset", h.ResetPage())
	r.POST("/reset", h.ResetSubmit())

	// QQ OAuth
	r.GET("/auth/qq", h.QQLogin())
	r.GET("/auth/qq/callback", h.QQCallback())
	r.GET("/auth/github", h.GitHubLogin())
	r.GET("/auth/github/callback", h.GitHubCallback())

	// 个人中心
	me := r.Group("/me", middleware.AuthRequired())
	{
		me.GET("", h.ProfilePage())
		me.POST("", h.ProfileUpdate())
		me.POST("/email/send-code", h.SendEmailChangeCode())
		me.POST("/avatar", middleware.UploadRateLimit(), h.UploadAvatar())
		me.POST("/avatar/random", middleware.UploadRateLimit(), h.RandomAvatar())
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
		admin.POST("/articles/:id/restore", h.AdminArticleRestore())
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
		admin.POST("/comments/:id/approve", h.AdminCommentApprove())
		admin.POST("/comments/batch", h.AdminCommentBatch())

		admin.GET("/messages", h.AdminMessages())
		admin.POST("/messages/:id/delete", h.AdminMessageDelete())
		admin.POST("/messages/batch", h.AdminMessageBatch())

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
		admin.GET("/users/:id", h.AdminUserDetail())

		admin.GET("/site", h.AdminSite())
		admin.POST("/site", h.AdminSiteUpdate())

		admin.GET("/logs", h.AdminLogs())

		// 相册 / 数据统计 / 系统信息
		admin.GET("/album", h.AdminAlbum())
		admin.POST("/album/delete", h.AdminAlbumDelete())
		admin.GET("/stats", h.AdminStats())
		admin.GET("/visitors", h.AdminVisitors())
		admin.GET("/system", h.AdminSystem())
		admin.GET("/monitor", h.AdminMonitor())

		admin.GET("/levels", h.AdminLevels())
		admin.POST("/levels", h.AdminLevels())

		// 更新公告（前台弹窗）
		admin.GET("/releases", h.AdminReleases())
		admin.POST("/releases", h.AdminReleaseCreate())
		admin.POST("/releases/:id", h.AdminReleaseUpdate())
		admin.POST("/releases/:id/delete", h.AdminReleaseDelete())

		admin.POST("/upload/article", h.UploadArticleImage())
		admin.POST("/upload/cover", h.UploadCover())
		admin.GET("/fetch-image", h.AdminFetchImage())
	}

	// API（Android App）
	api := r.Group("/api")
	{
		api.POST("/login", middleware.APILoginRateLimit(), h.APILogin())
		api.POST("/register", middleware.RegisterRateLimit(), h.APIRegister())
		api.GET("/version", h.APIVersion())
		api.GET("/articles", h.APIArticles())
		api.GET("/archive/articles", h.ArchiveArticles())
		api.GET("/articles/:slug", h.APIArticleDetail())
		api.GET("/articles/:slug/comments", h.APIArticleComments())
		api.GET("/tags", h.APITags())
		api.GET("/tags/:id", h.APITagArticles())
		api.GET("/guestbook", h.APIGuestbook())
		api.POST("/guestbook", middleware.AuthRequired(), middleware.GuestbookRateLimit(), h.APIGuestbook())
		api.GET("/me", middleware.AuthRequired(), h.APIMe())
		api.POST("/logout", h.APILogout())
		api.POST("/checkin", middleware.AuthRequired(), h.APICheckIn())
		api.POST("/article/:id/like", h.APIArticleLike())
		api.POST("/article/:id/favorite", middleware.AuthRequired(), h.APIArticleFavorite())
		api.POST("/article/:id/comment", middleware.AuthRequired(), middleware.CommentRateLimit(), h.APIArticleComment())
		api.POST("/user/update", middleware.AuthRequired(), h.APIUserUpdate())
		api.POST("/email/send-code", middleware.AuthRequired(), h.SendEmailChangeCode())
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
		api.POST("/visit", h.APIVisit())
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
			if err := db.Exec("UPDATE articles SET is_top = 0 WHERE is_top = 1 AND pin_expire_at IS NOT NULL AND pin_expire_at < ?", time.Now()).Error; err != nil {
				log.Printf("[定时任务] 取消过期置顶失败: %v", err)
			}
		}
	}()

	// 定时发布（每分钟检查到期文章）
	go func() {
		for {
			time.Sleep(1 * time.Minute)
			var due []model.Article
			if err := db.Where("status = ? AND publish_at IS NOT NULL AND publish_at <= ?", model.ArticleStatusDraft, time.Now()).Find(&due).Error; err != nil {
				log.Printf("[定时任务] 查询待发布文章失败: %v", err)
				continue
			}
			for i := range due {
				now := time.Now()
				if err := db.Model(&due[i]).Updates(map[string]any{
					"status":       model.ArticleStatusPublished,
					"published_at": now,
					"publish_at":   nil,
					"display_time": now,
				}).Error; err != nil {
					log.Printf("[定时任务] 发布文章 id=%d 失败: %v", due[i].ID, err)
					continue
				}
				go h.PublishHooks(&due[i])
			}
		}
	}()

	// 浏览量快照：「近 7 天热门」用 (view_count - view_count_snapshot) 算增量。
	// 刷新周期必须是 7 天——每天刷的话差值只剩最近 1 天的增量，口径就变了。
	//
	// 刷新时间记在 site_settings.last_snapshot_at。启动时只检查、不无条件刷新：
	// 否则每次部署重启都会把所有文章的增量清零，热门会一直空着。
	// 每小时检查一次，距上次满 7 天才真正执行。
	const snapshotInterval = 7 * 24 * time.Hour
	go func() {
		tryRefresh := func() {
			var s model.SiteSetting
			if err := db.First(&s).Error; err != nil {
				log.Printf("[定时任务] 读取快照时间失败: %v", err)
				return
			}
			now := time.Now()
			if s.LastSnapshotAt != nil && now.Sub(*s.LastSnapshotAt) < snapshotInterval {
				return // 还没到 7 天，跳过
			}
			if err := db.Exec("UPDATE articles SET view_count_snapshot = view_count WHERE status = ? AND deleted_at IS NULL",
				model.ArticleStatusPublished).Error; err != nil {
				log.Printf("[定时任务] 更新浏览量快照失败: %v", err)
				return
			}
			// 时间戳写入失败不影响已完成的快照更新，但会导致下次提前重刷，
			// 所以这里单独处理错误并打印。
			if err := db.Model(&model.SiteSetting{}).Where("id = ?", s.ID).
				Update("last_snapshot_at", now).Error; err != nil {
				log.Printf("[定时任务] 写入快照时间失败: %v", err)
			}
			log.Printf("[定时任务] 浏览量快照已更新，近 7 天热门从现在起重新累计")
		}
		tryRefresh()
		for {
			time.Sleep(1 * time.Hour)
			tryRefresh()
		}
	}()

	// 回收站文章 30 天后彻底清理（启动时执行一次，之后每天一次）
	go func() {
		purgeTrash := func() {
			deadline := time.Now().AddDate(0, 0, -30)
			trashCond := "deleted_at IS NOT NULL AND deleted_at < ?"
			stmts := []struct {
				name string
				sql  string
			}{
				{"article_tags", "DELETE FROM article_tags WHERE article_id IN (SELECT id FROM articles WHERE " + trashCond + ")"},
				{"article_likes", "DELETE FROM article_likes WHERE article_id IN (SELECT id FROM articles WHERE " + trashCond + ")"},
				{"favorites", "DELETE FROM favorites WHERE article_id IN (SELECT id FROM articles WHERE " + trashCond + ")"},
				{"read_records", "DELETE FROM read_records WHERE article_id IN (SELECT id FROM articles WHERE " + trashCond + ")"},
				{"notifications", "DELETE FROM notifications WHERE article_id IN (SELECT id FROM articles WHERE " + trashCond + ")"},
				{"comment_likes", "DELETE FROM comment_likes WHERE comment_id IN (SELECT id FROM comments WHERE article_id IN (SELECT id FROM articles WHERE " + trashCond + "))"},
				{"comment_reports", "DELETE FROM comment_reports WHERE comment_id IN (SELECT id FROM comments WHERE article_id IN (SELECT id FROM articles WHERE " + trashCond + "))"},
				{"comments", "DELETE FROM comments WHERE article_id IN (SELECT id FROM articles WHERE " + trashCond + ")"},
				{"articles", "DELETE FROM articles WHERE " + trashCond},
			}
			for _, s := range stmts {
				if err := db.Exec(s.sql, deadline).Error; err != nil {
					log.Printf("[定时任务] 清理回收站 %s 失败: %v", s.name, err)
				}
			}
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
			if err := db.Exec("DELETE FROM operation_logs WHERE created_at < ?", now.AddDate(0, 0, -90)).Error; err != nil {
				log.Printf("[定时任务] 归档操作日志失败: %v", err)
			}
			if err := db.Exec("DELETE FROM exp_logs WHERE created_at < ?", now.AddDate(0, 0, -730)).Error; err != nil {
				log.Printf("[定时任务] 归档经验流水失败: %v", err)
			}
		}
		for {
			archiveLogs()
			time.Sleep(24 * time.Hour)
		}
	}()

	srv := &http.Server{
		Addr:              cfg.App.Addr,
		Handler:           headAsGet{h: r},
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       120 * time.Second,
	}

	// 优雅关闭：收到 SIGTERM/SIGINT 后停止接收新请求，
	// 给正在处理的请求最多 20 秒完成，避免重启时砍断上传/AI 调用等长请求。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("[Fool Blog] 监听 %s", cfg.App.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("服务启动失败: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("[Fool Blog] 收到退出信号，正在关闭…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[Fool Blog] 关闭超时: %v", err)
	} else {
		log.Println("[Fool Blog] 已安全退出")
	}
	_ = db
}

// csrfAllowedHosts 从配置的站点域名推导 CSRF 白名单。
// 除了主域名本身，还允许带 www 前缀的形式，避免 www 与裸域互相跳转时被拦。
func csrfAllowedHosts(cfg *config.Config) []string {
	domain := strings.TrimSpace(cfg.App.Domain)
	if domain == "" {
		return nil
	}
	if !strings.Contains(domain, "://") {
		domain = "https://" + domain
	}
	u, err := url.Parse(domain)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	hosts := []string{host}
	if !strings.HasPrefix(host, "www.") {
		hosts = append(hosts, "www."+host)
	}
	return hosts
}

func loadTemplates(r *gin.Engine) {
	patterns := []string{
		"templates/*.html",
		"templates/*.xml",
		"templates/admin/*.html",
		"templates/new/*.html",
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
