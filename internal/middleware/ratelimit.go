package middleware

import (
	"net/http"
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
	loginAttempts sync.Map
	maxAttempts   = 5
	windowDuration = 10 * time.Minute
	lockDuration   = 15 * time.Minute

	// 同一邮箱 5 分钟内只能发 1 次
	emailLastSend sync.Map // email -> time.Time
	emailCooldown = 5 * time.Minute

	// 同一 IP 5 分钟内只能发 2 次
	ipSendCounts sync.Map // ip -> *ipSendRecord
	ipMaxPerWindow = 2
	ipWindowDuration = 5 * time.Minute

	// 全局 5 分钟内最多发 10 封，防止批量轰炸
	globalSend sync.Map // "global" -> *globalSendRecord
	globalMaxPerWindow = 10
	globalWindowDuration = 5 * time.Minute

	// 每邮箱每日上限 10 封
	emailDaily sync.Map // email -> *dailyEmailRecord
	emailDailyMax = 10
)

// LoginRateLimit 限制登录失败频率：10 分钟内失败 5 次，锁定 15 分钟
func LoginRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := c.ClientIP()
		val, ok := loginAttempts.Load(ip)
		if ok {
			attempt := val.(*loginAttempt)
			attempt.mu.Lock()
			locked := time.Now().Before(attempt.lockedUntil)
			remaining := int(time.Until(attempt.lockedUntil).Seconds())
			expired := time.Since(attempt.firstAt) > windowDuration
			attempt.mu.Unlock()

			if locked {
				c.HTML(http.StatusTooManyRequests, "login", gin.H{
					"Title": "登录",
					"Error": "登录尝试过多，请 " + formatSeconds(remaining) + " 后再试",
				})
				c.Abort()
				return
			}
			if expired {
				loginAttempts.Store(ip, &loginAttempt{count: 0, firstAt: time.Now()})
			}
		}
		c.Next()
	}
}

// RecordLoginFail 记录一次登录失败
func RecordLoginFail(ip string) {
	val, ok := loginAttempts.Load(ip)
	if !ok {
		loginAttempts.Store(ip, &loginAttempt{count: 1, firstAt: time.Now()})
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
		val, ok := aiRequests.Load(ip)
		if !ok {
			aiRequests.Store(ip, &aiRequestRecord{count: 1, resetAt: now.Add(10 * time.Minute)})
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
