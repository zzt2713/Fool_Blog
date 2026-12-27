package middleware

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"fool_blog_go/internal/model"

	"fool_blog_go/internal/service"
)

// VisitorStatsData 传递给模板的访问统计
type VisitorStatsData struct {
	TodayCount int64
	TotalCount int64
}

// botKeywords 用来识别「老实」的爬虫：它们在 UA 里会自报家门。
// 只做字符串子串匹配，覆盖常见搜索引擎、命令行工具和自动化框架。
// 注意别加太宽泛的词（比如单独的 "search"），会误伤真实浏览器。
var botKeywords = []string{
	"bot", "spider", "crawler", "slurp", "curl", "wget",
	"python-requests", "go-http-client", "java/", "okhttp", "axios",
	"headless", "phantomjs", "puppeteer", "playwright", "selenium",
	"scrapy", "httpclient", "libwww", "lwp-", "apache-httpclient",
	"baiduspider", "sogou", "exabot", "facebot", "ia_archiver",
	"duckduckbot", "yandexbot", "applebot", "bingbot", "googlebot",
	"semrush", "ahrefs", "mj12bot", "dotbot", "petalbot", "bytespider",
	"uptimerobot", "pingdom", "statuscake", "gtmetrix",
	"meta-webindexer", "hatchfeed", "externalagent", "googleother", "facebookexternalhit",
}

// IsBot 按 UA 判断是否为爬虫/自动化工具。
// UA 为空也当作机器人：真实浏览器一定会带 UA。
func IsBot(ua string) bool {
	if strings.TrimSpace(ua) == "" {
		return true
	}
	ua = strings.ToLower(ua)
	for _, k := range botKeywords {
		if strings.Contains(ua, k) {
			return true
		}
	}
	return false
}

// clientIP 取访客真实 IP。
// 不能直接信任 CF-Connecting-IP：nginx 没有覆盖这个请求头，客户端伪造的值会原样透传。
// nginx 已按 Cloudflare realip 还原 $remote_addr 并通过 X-Forwarded-For 传给后端，
// Gin 只信任本机代理，所以 c.ClientIP() 拿到的就是可信的真实 IP。
func clientIP(c *gin.Context) string {
	return c.ClientIP()
}

// nonPageExts 是静态资源后缀：请求这些说明不是「打开了一个页面」，
// 不该计入访客。放在这里而不是排除整个路径，是因为 /uploads/xxx.html
// 这类也不该算。
var nonPageExts = []string{
	".css", ".js", ".mjs", ".map", ".json", ".xml", ".txt", ".ico",
	".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".svg", ".bmp",
	".woff", ".woff2", ".ttf", ".otf", ".eot",
	".mp4", ".webm", ".mp3", ".wav", ".ogg", ".m4a",
	".pdf", ".zip", ".gz", ".apk", ".dmg", ".exe",
}

// probePaths 是扫描器/漏洞探测的典型路径前缀。
// 这些请求会被 nginx 转成 301/404，但中间件在路由前执行，拿不到状态码，
// 只能按路径识别。命中就跳过计数。
var probePaths = []string{
	"/.git", "/.env", "/.svn", "/.hg", "/.aws", "/.ssh", "/.docker",
	"/wp-admin", "/wp-login", "/wp-content", "/xmlrpc.php",
	"/phpmyadmin", "/adminer", "/config.json", "/config.php",
	"/key.json", "/keyfile.json", "/firebase", "/credentials",
	"/vendor/", "/actuator", "/.well-known/poppy", "/cgi-bin",
	"/boaform", "/solr/", "/hudson", "/jenkins",
}

// hasNonPageExt 判断路径后缀是不是静态资源（css/js/图片/字体等）
func hasNonPageExt(path string) bool {
	// 去掉查询串后再判断后缀
	if i := strings.LastIndex(path, "."); i >= 0 {
		ext := path[i:]
		if j := strings.IndexAny(ext, "/?"); j >= 0 {
			ext = ext[:j]
		}
		for _, e := range nonPageExts {
			if ext == e {
				return true
			}
		}
	}
	return false
}

// isProbePath 判断是否是扫描器/漏洞探测的典型路径
func isProbePath(path string) bool {
	for _, p := range probePaths {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// shouldCountVisit 判断这次请求是否算一次「页面访问」。
// 只统计真正的页面打开：GET + 非静态资源 + 非探测路径 + Accept 含 text/html。
// 这样扫描器（打 /.git/config、/.env）和资源请求都不会污染访客统计。
func shouldCountVisit(c *gin.Context) bool {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		return false
	}
	path := strings.ToLower(c.Request.URL.Path)

	if isProbePath(path) || hasNonPageExt(path) {
		return false
	}

	// 浏览器打开页面会带 Accept: text/html。脚本/爬虫常带 */* 或不带。
	if accept := c.GetHeader("Accept"); accept != "" &&
		!strings.Contains(accept, "text/html") && !strings.Contains(accept, "*/*") {
		return false
	}

	return true
}

// needsVisitorStats 判断这次请求会不会渲染前台页面（页脚/首页要显示访客数字）。
// API、后台、静态资源、探测路径都不渲染前台模板，没必要为了两个数字去查 visitor_stats。
func needsVisitorStats(c *gin.Context) bool {
	path := strings.ToLower(c.Request.URL.Path)
	if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/admin") {
		return false
	}
	return !isProbePath(path) && !hasNonPageExt(path)
}

// TrackVisitor 中间件：
//  1. 给页面请求下发一次性 nonce（前端信标要用）
//  2. 读取访客统计放进 context（页脚展示）
//
// 注意：这里【不再】直接记录访客。计数由前端 JS 信标（POST /api/visit）触发，
// 只有真正跑了 JS 的浏览器才会发，UA 伪装的简单爬虫进不来。
func TrackVisitor(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 只有「像页面」的请求才需要 nonce；静态资源、爬虫都不发。
		if !IsBot(c.GetHeader("User-Agent")) && shouldCountVisit(c) &&
			c.Request.Method == http.MethodGet {
			c.Set("visitNonce", NewVisitNonce(clientIP(c)))
		}

		// 只有会渲染前台模板的请求才需要读访客数字（页脚、首页作者卡）。
		if needsVisitorStats(c) {
			c.Set("visitorStats", VisitorStatsData{
				TodayCount: currentTodayCount(db),
				TotalCount: currentTotalCount(db),
			})
		}

		c.Next()
	}
}

// RecordVisit 在信标校验通过后真正记录一次访客。
// 独立成函数，方便在 /api/visit 处理器里调用。
func RecordVisit(db *gorm.DB, ip string) {
	today := time.Now().Format("2006-01-02")

	// 靠 (date, ip) 唯一索引去重：并发下多个信标同时到，只有一个插入成功。
	res := db.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&model.VisitorLog{Date: today, IP: ip, CreatedAt: time.Now()})
	if res.Error != nil || res.RowsAffected == 0 {
		return
	}

	var stats model.VisitorStats
	if db.Where("date = ?", today).First(&stats).Error != nil {
		db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.VisitorStats{
			Date:       today,
			TodayCount: 1,
			TotalCount: currentTotalCount(db) + 1,
			UpdatedAt:  time.Now(),
		})
	} else {
		// total_count 必须用 SQL 原子自增：currentTotalCount 带 60s 缓存，
		// 用它 +1 会让同一缓存窗口内的多个新访客写入同一个值，总数少算。
		db.Model(&model.VisitorStats{}).Where("date = ?", today).
			Updates(map[string]interface{}{
				"today_count": gorm.Expr("today_count + 1"),
				"total_count": gorm.Expr("total_count + 1"),
				"updated_at":  time.Now(),
			})
	}
	// 统计更新完再让当日缓存失效，避免并发请求在更新前又把旧值缓存回来
	invalidateTodayCount()

	// 每日唯一访客给所有管理员加 1 经验
	var admins []model.User
	db.Where("role >= ?", model.RoleAdmin).Find(&admins)
	for _, admin := range admins {
		go service.GrantExp(db, admin.ID, 1, "visitor")
	}
}

// VisitNonce 从 context 取本次下发的一次性 nonce（模板里输出给前端）。
func VisitNonce(c *gin.Context) string {
	if v, ok := c.Get("visitNonce"); ok {
		if s, ok2 := v.(string); ok2 {
			return s
		}
	}
	return ""
}

// 访问总量缓存：MAX(total_count) 需要扫全表（表按天增长），
// 而它在每个页面请求的中间件里都会跑一次，实测单次 225ms。
// 总量一天最多变一次，缓存 60 秒完全够用，也不影响页脚数字的观感。
var (
	totalCountCache     int64
	totalCountCacheTime time.Time
	totalCountMu        sync.Mutex
)

const totalCountTTL = 60 * time.Second

// 今日访问数缓存：原来每个页面请求都要查一次 visitor_stats，
// 缓存 15 秒 + 记录新访客时主动失效，数字基本实时又不至于每请求一条 SQL。
var (
	todayCountCache     int64
	todayCountCacheDate string
	todayCountCacheTime time.Time
	todayCountMu        sync.Mutex
)

const todayCountTTL = 15 * time.Second

func currentTodayCount(db *gorm.DB) int64 {
	today := time.Now().Format("2006-01-02")
	todayCountMu.Lock()
	defer todayCountMu.Unlock()

	if todayCountCacheDate == today && time.Since(todayCountCacheTime) < todayCountTTL {
		return todayCountCache
	}
	var stats model.VisitorStats
	if err := db.Where("date = ?", today).First(&stats).Error; err != nil {
		stats = model.VisitorStats{Date: today}
	}
	todayCountCache = stats.TodayCount
	todayCountCacheDate = today
	todayCountCacheTime = time.Now()
	return todayCountCache
}

func invalidateTodayCount() {
	todayCountMu.Lock()
	todayCountCacheTime = time.Time{}
	todayCountMu.Unlock()
}

func currentTotalCount(db *gorm.DB) int64 {
	totalCountMu.Lock()
	defer totalCountMu.Unlock()

	if time.Since(totalCountCacheTime) < totalCountTTL {
		return totalCountCache
	}
	var maxTotal struct{ V int64 }
	db.Raw("SELECT COALESCE(MAX(total_count), 0) AS v FROM visitor_stats").Scan(&maxTotal)
	totalCountCache = maxTotal.V
	totalCountCacheTime = time.Now()
	return totalCountCache
}

// GetVisitorStats 从 context 取访问统计
func GetVisitorStats(c *gin.Context) VisitorStatsData {
	if v, ok := c.Get("visitorStats"); ok {
		return v.(VisitorStatsData)
	}
	return VisitorStatsData{}
}
