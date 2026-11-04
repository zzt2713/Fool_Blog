package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type loginAttempt struct {
	count       int
	firstAt     time.Time
	lockedUntil time.Time
}

type ipSendRecord struct {
	count   int
	resetAt time.Time
}

type globalSendRecord struct {
	count   int
	resetAt time.Time
}

type dailyEmailRecord struct {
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
			if time.Now().Before(attempt.lockedUntil) {
				remaining := int(time.Until(attempt.lockedUntil).Seconds())
				c.HTML(http.StatusTooManyRequests, "login", gin.H{
					"Title": "登录",
					"Error": "登录尝试过多，请 " + formatSeconds(remaining) + " 后再试",
				})
				c.Abort()
				return
			}
			if time.Since(attempt.firstAt) > windowDuration {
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
	if time.Since(attempt.firstAt) > windowDuration {
		loginAttempts.Store(ip, &loginAttempt{count: 1, firstAt: time.Now()})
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
		if now.Before(rec.resetAt) {
			if rec.count >= ipMaxPerWindow {
				return int(rec.resetAt.Sub(now).Seconds()) + 1
			}
		}
	}

	// 3. 全局频率
	gVal, _ := globalSend.Load("global")
	if gVal != nil {
		gRec := gVal.(*globalSendRecord)
		if now.Before(gRec.resetAt) && gRec.count >= globalMaxPerWindow {
			return int(gRec.resetAt.Sub(now).Seconds()) + 1
		}
	}

	// 4. 每天每邮箱上限
	today := now.Format("2006-01-02")
	dVal, _ := emailDaily.Load(email)
	if dVal != nil {
		dRec := dVal.(*dailyEmailRecord)
		if dRec.date == today && dRec.count >= emailDailyMax {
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
		if now.After(rec.resetAt) {
			rec.count = 1
			rec.resetAt = now.Add(ipWindowDuration)
		} else {
			rec.count++
		}
	}

	// 全局计数
	gVal, _ := globalSend.Load("global")
	if gVal == nil {
		globalSend.Store("global", &globalSendRecord{count: 1, resetAt: now.Add(globalWindowDuration)})
	} else {
		gRec := gVal.(*globalSendRecord)
		if now.After(gRec.resetAt) {
			gRec.count = 1
			gRec.resetAt = now.Add(globalWindowDuration)
		} else {
			gRec.count++
		}
	}

	// 每天每邮箱计数
	today := now.Format("2006-01-02")
	dVal, _ := emailDaily.Load(email)
	if dVal == nil {
		emailDaily.Store(email, &dailyEmailRecord{date: today, count: 1})
	} else {
		dRec := dVal.(*dailyEmailRecord)
		if dRec.date != today {
			dRec.date = today
			dRec.count = 1
		} else {
			dRec.count++
		}
	}
}

// AI 点评接口：同一 IP 10 分钟内最多 10 次，防止遍历文章 ID 刷 AI 额度
type aiRequestRecord struct {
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
		if now.After(rec.resetAt) {
			rec.count = 1
			rec.resetAt = now.Add(10 * time.Minute)
		} else if rec.count >= 10 {
			c.JSON(http.StatusTooManyRequests, gin.H{"code": 429, "msg": "请求过于频繁，请稍后再试"})
			c.Abort()
			return
		} else {
			rec.count++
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
