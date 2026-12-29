package middleware

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// 这些结构体用 sync.Map 存指针。sync.Map 只保护 map 本身，
// 取出来的指针字段若直接 ++ / 赋值，多个 goroutine 会并发读写同一块内存
// （数据竞争，限流计数会丢，限流被绕过）。因此每个结构体自带互斥锁，
// 所有字段读写都必须在锁内进行。
type loginAttempt struct {
	mu          sync.Mutex
	count       int
	firstAt     time.Time
	lockedUntil time.Time
}

type ipSendRecord struct {
	mu      sync.Mutex
	count   int
	resetAt time.Time
}

type globalSendRecord struct {
	mu      sync.Mutex
	count   int
	resetAt time.Time
}

type dailyEmailRecord struct {
	mu    sync.Mutex
	date  string
	count int
}

var (
	loginAttempts  sync.Map
	maxAttempts    = 5
	windowDuration = 10 * time.Minute
	lockDuration   = 15 * time.Minute

	// 同一邮箱 5 分钟内只能发 1 次
	emailLastSend sync.Map // email -> time.Time
	emailCooldown = 5 * time.Minute

	// 同一 IP 5 分钟内只能发 2 次
	ipSendCounts     sync.Map // ip -> *ipSendRecord
	ipMaxPerWindow   = 2
	ipWindowDuration = 5 * time.Minute

	// 全局 5 分钟内最多发 10 封，防止批量轰炸
	globalSend           sync.Map // "global" -> *globalSendRecord
	globalMaxPerWindow   = 10
	globalWindowDuration = 5 * time.Minute

	// 每邮箱每日上限 10 封
	emailDaily    sync.Map // email -> *dailyEmailRecord
	emailDailyMax = 10
)

// loginLockRemaining 返回该 IP 的登录锁定状态；锁定中返回剩余秒数。
func loginLockRemaining(ip string) (int, bool) {
	val, ok := loginAttempts.Load(ip)
	if !ok {
		return 0, false
	}
	attempt := val.(*loginAttempt)
	attempt.mu.Lock()
	defer attempt.mu.Unlock()
	now := time.Now()
	if now.Before(attempt.lockedUntil) {
		return int(time.Until(attempt.lockedUntil).Seconds()), true
	}
	if now.Sub(attempt.firstAt) > windowDuration {
		// 原地重置，不能 Store 新对象：会覆盖掉并发请求刚记上的失败次数
		attempt.count = 0
		attempt.firstAt = now
		attempt.lockedUntil = time.Time{}
	}
	return 0, false
}

// LoginRateLimit 限制登录失败频率：10 分钟内失败 5 次，锁定 15 分钟
func LoginRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if remaining, locked := loginLockRemaining(c.ClientIP()); locked {
			if c.GetBool("ui_new") {
				c.Redirect(http.StatusFound, "/login_new?error=rate_limited")
				c.Abort()
				return
			}
			c.HTML(http.StatusTooManyRequests, "login", gin.H{
				"Title": "登录",
				"Error": "登录尝试过多，请 " + formatSeconds(remaining) + " 后再试",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

// APILoginRateLimit 与网页登录共用同一份失败计数，但按 JSON 返回
func APILoginRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if remaining, locked := loginLockRemaining(c.ClientIP()); locked {
			c.JSON(http.StatusTooManyRequests, gin.H{"code": 429, "msg": "登录尝试过多，请 " + formatSeconds(remaining) + " 后再试"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// RecordLoginFail 记录一次登录失败
func RecordLoginFail(ip string) {
	val, loaded := loginAttempts.LoadOrStore(ip, &loginAttempt{count: 1, firstAt: time.Now()})
	if !loaded {
		return
	}
	attempt := val.(*loginAttempt)
	attempt.mu.Lock()
	defer attempt.mu.Unlock()
	if time.Since(attempt.firstAt) > windowDuration {
		attempt.count = 1
		attempt.firstAt = time.Now()
		attempt.lockedUntil = time.Time{}
		return
	}
	attempt.count++
	if attempt.count >= maxAttempts {
		attempt.lockedUntil = time.Now().Add(lockDuration)
	}
}

// ClearLoginAttempts 登录成功后清除该 IP 的失败记录
func ClearLoginAttempts(ip string) {
	loginAttempts.Delete(ip)
}

// SendEmailRateLimit 三层限制：邮箱冷却 + IP 限制 + 全局限制 + 每日限制
// 返回 0 表示通过，>0 表示剩余等待秒数
func SendEmailRateLimit(email, ip string) int {
	// 1. 同一邮箱冷却
	val, ok := emailLastSend.Load(email)
	if ok {
		last := val.(time.Time)
		if time.Since(last) < emailCooldown {
			return int((emailCooldown - time.Since(last)).Seconds()) + 1
		}
	}

	// 2. 同一 IP 频率
	now := time.Now()
	ipVal, _ := ipSendCounts.Load(ip)
	if ipVal != nil {
		rec := ipVal.(*ipSendRecord)
		rec.mu.Lock()
		blocked := now.Before(rec.resetAt) && rec.count >= ipMaxPerWindow
		wait := int(rec.resetAt.Sub(now).Seconds()) + 1
		rec.mu.Unlock()
		if blocked {
			return wait
		}
	}

	// 3. 全局频率
	gVal, _ := globalSend.Load("global")
	if gVal != nil {
		gRec := gVal.(*globalSendRecord)
		gRec.mu.Lock()
		blocked := now.Before(gRec.resetAt) && gRec.count >= globalMaxPerWindow
		wait := int(gRec.resetAt.Sub(now).Seconds()) + 1
		gRec.mu.Unlock()
		if blocked {
			return wait
		}
	}

	// 4. 每天每邮箱上限
	today := now.Format("2006-01-02")
	dVal, _ := emailDaily.Load(email)
	if dVal != nil {
		dRec := dVal.(*dailyEmailRecord)
		dRec.mu.Lock()
		over := dRec.date == today && dRec.count >= emailDailyMax
		dRec.mu.Unlock()
		if over {
			return 3600 // 返回 1 小时，实际提示"今日已达上限"
		}
	}

	return 0
}

// emailSendMu 把「检查限流 + 记一次发送」合成原子操作。
// 原来是先 SendEmailRateLimit 检查、SMTP 发完再 RecordEmailSendWithLimit，
// 中间隔着一次 SMTP 往返（几百毫秒到数秒），并发请求能同时通过检查，
// 突破邮箱冷却/每日上限/全局上限。现在改为发送前先占位，失败也计入消耗。
var emailSendMu sync.Mutex

// ReserveEmailSend 原子地检查并占用一次邮件发送额度。
// 返回 0 表示占用成功；>0 表示需要等待的秒数。
func ReserveEmailSend(email, ip string) int {
	emailSendMu.Lock()
	defer emailSendMu.Unlock()
	if wait := SendEmailRateLimit(email, ip); wait > 0 {
		return wait
	}
	RecordEmailSendWithLimit(email, ip)
	return 0
}

// RecordEmailSendWithLimit 记录邮件发送（更新所有计数器）
func RecordEmailSendWithLimit(email, ip string) {
	now := time.Now()

	// 邮箱冷却
	emailLastSend.Store(email, now)

	// IP 计数
	ipVal, _ := ipSendCounts.Load(ip)
	if ipVal == nil {
		ipSendCounts.Store(ip, &ipSendRecord{count: 1, resetAt: now.Add(ipWindowDuration)})
	} else {
		rec := ipVal.(*ipSendRecord)
		rec.mu.Lock()
		if now.After(rec.resetAt) {
			rec.count = 1
			rec.resetAt = now.Add(ipWindowDuration)
		} else {
			rec.count++
		}
		rec.mu.Unlock()
	}

	// 全局计数
	gVal, _ := globalSend.Load("global")
	if gVal == nil {
		globalSend.Store("global", &globalSendRecord{count: 1, resetAt: now.Add(globalWindowDuration)})
	} else {
		gRec := gVal.(*globalSendRecord)
		gRec.mu.Lock()
		if now.After(gRec.resetAt) {
			gRec.count = 1
			gRec.resetAt = now.Add(globalWindowDuration)
		} else {
			gRec.count++
		}
		gRec.mu.Unlock()
	}

	// 每天每邮箱计数
	today := now.Format("2006-01-02")
	dVal, _ := emailDaily.Load(email)
	if dVal == nil {
		emailDaily.Store(email, &dailyEmailRecord{date: today, count: 1})
	} else {
		dRec := dVal.(*dailyEmailRecord)
		dRec.mu.Lock()
		if dRec.date != today {
			dRec.date = today
			dRec.count = 1
		} else {
			dRec.count++
		}
		dRec.mu.Unlock()
	}
}

// AI 点评接口：同一 IP 10 分钟内最多 10 次，防止遍历文章 ID 刷 AI 额度
type aiRequestRecord struct {
	mu      sync.Mutex
	count   int
	resetAt time.Time
}

var aiRequests sync.Map // ip -> *aiRequestRecord

func AIRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := c.ClientIP()
		now := time.Now()
		val, loaded := aiRequests.LoadOrStore(ip, &aiRequestRecord{count: 1, resetAt: now.Add(10 * time.Minute)})
		if !loaded {
			c.Next()
			return
		}
		rec := val.(*aiRequestRecord)
		rec.mu.Lock()
		blocked := false
		if now.After(rec.resetAt) {
			rec.count = 1
			rec.resetAt = now.Add(10 * time.Minute)
		} else if rec.count >= 10 {
			blocked = true
		} else {
			rec.count++
		}
		rec.mu.Unlock()
		if blocked {
			c.JSON(http.StatusTooManyRequests, gin.H{"code": 429, "msg": "请求过于频繁，请稍后再试"})
			c.Abort()
			return
		}
		c.Next()
	}
}

func formatSeconds(s int) string {
	if s < 60 {
		return "约 " + itoa(s) + " 秒"
	}
	m := s / 60
	return "约 " + itoa(m) + " 分钟"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

// 以下为旧函数保留，避免其他地方报编译错误

// CheckEmailCooldown 检查邮箱发送频率（由 SendEmailRateLimit 替代）
func CheckEmailCooldown(email string) int {
	return SendEmailRateLimit(email, "")
}

// RecordEmailSend 记录一次邮箱发送（由 RecordEmailSendWithLimit 替代）
func RecordEmailSend(email string) {
	emailLastSend.Store(email, time.Now())
}

// CheckIPCooldown 检查 IP 发送验证码频率（由 SendEmailRateLimit 替代）
func CheckIPCooldown(ip string) int {
	return 0
}

// RecordIPSend 记录一次 IP 发送请求（由 RecordEmailSendWithLimit 替代）
func RecordIPSend(ip string) {}

// ---------- 通用频率限制 ----------
// 上传、评论、留言这类写接口原来完全不限流：登录用户能反复上传撑爆磁盘，
// 或秒发上百条评论（每条还要过一次 AI 审核，白烧外部额度）。
// 这里用一个按 key 计数的滑动窗口做统一限流，key 优先用登录用户 ID（同一账号换 IP 也拦得住），
// 未登录时退回 IP。

type simpleRateRecord struct {
	mu      sync.Mutex
	count   int
	resetAt time.Time
}

type simpleRateLimiter struct {
	records sync.Map // key -> *simpleRateRecord
	limit   int
	window  time.Duration
}

func newSimpleRateLimiter(limit int, window time.Duration) *simpleRateLimiter {
	return &simpleRateLimiter{limit: limit, window: window}
}

// Allow 返回是否放行；被拒时同时返回还需等待的秒数。
func (l *simpleRateLimiter) Allow(key string) (bool, int) {
	now := time.Now()
	val, loaded := l.records.LoadOrStore(key, &simpleRateRecord{count: 1, resetAt: now.Add(l.window)})
	if !loaded {
		return true, 0
	}
	rec := val.(*simpleRateRecord)
	rec.mu.Lock()
	if now.After(rec.resetAt) {
		rec.count = 1
		rec.resetAt = now.Add(l.window)
		rec.mu.Unlock()
		return true, 0
	}
	rec.count++
	over := rec.count > l.limit
	left := int(rec.resetAt.Sub(now).Seconds()) + 1
	rec.mu.Unlock()
	if over {
		return false, left
	}
	return true, 0
}

// rateKey 登录用户按 ID、未登录按 IP，避免同一账号换 IP 绕过限制。
func rateKey(c *gin.Context) string {
	if u := CurrentUser(c); u != nil {
		return "u:" + itoa(int(u.ID))
	}
	return "ip:" + c.ClientIP()
}

// 各写接口的额度：数值是「窗口内允许的次数」。
var (
	uploadLimiter        = newSimpleRateLimiter(10, time.Minute) // 上传：10 次/分钟
	commentLimiter       = newSimpleRateLimiter(5, time.Minute)  // 评论：5 条/分钟
	guestbookLimiter     = newSimpleRateLimiter(3, time.Minute)  // 留言：3 条/分钟
	passwordResetLimiter = newSimpleRateLimiter(10, 15*time.Minute)
	forgotLimiter        = newSimpleRateLimiter(10, 15*time.Minute) // 忘记密码：每 IP 15 分钟最多 10 次
)

// AllowPasswordReset 限制同一 IP + 邮箱组合的密码重置提交次数，避免暴力尝试验证码。
func AllowPasswordReset(ip, email string) (bool, int) {
	return passwordResetLimiter.Allow("reset:" + ip + ":" + email)
}

// AllowForgotAttempt 限制忘记密码提交频率（按 IP），用于不匹配分支的兜底限流。
func AllowForgotAttempt(ip string) (bool, int) {
	return forgotLimiter.Allow("forgot:" + ip)
}

// UploadRateLimit 上传接口限流（需登录，按用户 ID）
func UploadRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if ok, wait := uploadLimiter.Allow(rateKey(c)); !ok {
			c.JSON(http.StatusTooManyRequests, gin.H{"code": 429, "msg": "上传过于频繁，请 " + formatSeconds(wait) + "后再试"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// CommentRateLimit 评论限流
func CommentRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if ok, wait := commentLimiter.Allow(rateKey(c)); !ok {
			// 评论接口两种调用方：AJAX 要 JSON，表单提交要跳转提示页
			if c.GetHeader("Accept") == "application/json" || c.GetHeader("X-Requested-With") == "XMLHttpRequest" {
				c.JSON(http.StatusTooManyRequests, gin.H{"code": 429, "msg": "评论过于频繁，请 " + formatSeconds(wait) + "后再试"})
			} else {
				c.Redirect(http.StatusFound, "/article/"+c.Param("id")+"?comment_error=rate")
			}
			c.Abort()
			return
		}
		c.Next()
	}
}

// GuestbookRateLimit 留言板限流
func GuestbookRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if ok, _ := guestbookLimiter.Allow(rateKey(c)); !ok {
			gbPath := "/guestbook"
			if c.GetBool("ui_new") {
				gbPath = "/guestbook_new"
			}
			c.Redirect(http.StatusFound, gbPath+"?error=rate")
			c.Abort()
			return
		}
		c.Next()
	}
}

// RegisterRateLimit 注册提交限流：同一 IP 每小时最多 10 次。
// 发验证码已有三层限流，注册本身没有：批量尝试不同邮箱/用户名时可以
// 反复打这套接口（每次要一个有效验证码，成本高但并非不可行），补一道低成本挡板。
var registerLimiter = newSimpleRateLimiter(10, time.Hour)

func RegisterRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if ok, wait := registerLimiter.Allow("reg:" + c.ClientIP()); !ok {
			msg := "操作过于频繁，请 " + formatSeconds(wait) + "后再试"
			if strings.HasPrefix(c.Request.URL.Path, "/api/") {
				c.JSON(http.StatusTooManyRequests, gin.H{"code": 429, "msg": msg})
			} else {
				regPath := "/register"
				if c.GetBool("ui_new") {
					regPath = "/register_new"
				}
				c.Redirect(http.StatusFound, regPath+"?error="+url.QueryEscape(msg))
			}
			c.Abort()
			return
		}
		c.Next()
	}
}
