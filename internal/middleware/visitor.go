package middleware

import (
	"strings"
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
}

// isBot 按 UA 判断是否为爬虫/自动化工具。
// UA 为空也当作机器人：真实浏览器一定会带 UA。
func isBot(ua string) bool {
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
// 站点在 Cloudflare 后面：CF-Connecting-IP 是 CF 写入的原始 IP，最准。
// nginx 侧也配了 real_ip 模块，正常情况下 c.ClientIP() 已经是真实 IP，
// 这里保留 CF 头读取作为兜底。
func clientIP(c *gin.Context) string {
	if ip := strings.TrimSpace(c.GetHeader("CF-Connecting-IP")); ip != "" {
		return ip
	}
	return c.ClientIP()
}

// TrackVisitor 中间件：按 IP+日期 去重统计访问量。
// 爬虫直接放行、不计数。
func TrackVisitor(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		if isBot(c.GetHeader("User-Agent")) {
			c.Next()
			return
		}
		ip := clientIP(c)
		today := time.Now().Format("2006-01-02")

		// 靠 (date, ip) 唯一索引去重：并发下两个请求同时首次到访，
		// 只有一个能插入成功（RowsAffected=1），另一个是 0，不会多算。
		res := db.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&model.VisitorLog{Date: today, IP: ip, CreatedAt: time.Now()})

		if res.Error == nil && res.RowsAffected > 0 {
			// 确实是今天第一次出现的新 IP → 累加统计
			var stats model.VisitorStats
			if db.Where("date = ?", today).First(&stats).Error != nil {
				db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.VisitorStats{
					Date:       today,
					TodayCount: 1,
					TotalCount: currentTotalCount(db) + 1,
					UpdatedAt:  time.Now(),
				})
			} else {
				db.Model(&model.VisitorStats{}).Where("date = ?", today).
					Updates(map[string]interface{}{
						"today_count": gorm.Expr("today_count + 1"),
						"total_count": currentTotalCount(db) + 1,
						"updated_at":  time.Now(),
					})
			}
			// 每日唯一访客给所有管理员加 1 经验
			var admins []model.User
			db.Where("role >= ?", model.RoleAdmin).Find(&admins)
			for _, admin := range admins {
				go service.GrantExp(db, admin.ID, 1, "visitor")
			}
		}

		// 读取统计放入 context
		var stats model.VisitorStats
		if err := db.Where("date = ?", today).First(&stats).Error; err != nil {
			stats = model.VisitorStats{Date: today, TodayCount: 0, TotalCount: 0}
		}
		c.Set("visitorStats", VisitorStatsData{
			TodayCount: stats.TodayCount,
			TotalCount: currentTotalCount(db),
		})

		c.Next()
	}
}

func currentTotalCount(db *gorm.DB) int64 {
	var maxTotal struct{ V int64 }
	db.Raw("SELECT COALESCE(MAX(total_count), 0) AS v FROM visitor_stats").Scan(&maxTotal)
	return maxTotal.V
}

// GetVisitorStats 从 context 取访问统计
func GetVisitorStats(c *gin.Context) VisitorStatsData {
	if v, ok := c.Get("visitorStats"); ok {
		return v.(VisitorStatsData)
	}
	return VisitorStatsData{}
}
