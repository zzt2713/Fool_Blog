package handler

import (
	"sync"
	"time"
)

// viewLimiter 限制「同一访客对同一篇文章」的浏览计数频率。
//
// 背景：文章详情页每次 GET 都会 view_count+1，刷新一次涨一次；
// 另外 /api/article/:id/read 也在 +1，导致打开一篇文章直接 +2。
// 这里用「访客标识 + 文章 ID」做 key，在窗口期内只允许计数一次。
//
// 访客标识的取法：
//   - 已登录：user:<ID>，跨设备换 IP 也算同一人
//   - 未登录：ip:<IP>，依赖 nginx 还原后的真实 IP
//
// 存储用进程内 map，条目超过 sweepThreshold 或距上次清理超过 sweepEvery
// 时清一遍过期项。单机部署足够；将来多实例需要换成 Redis。
type viewLimiter struct {
	mu      sync.Mutex
	seen    map[string]time.Time
	window  time.Duration
	lastGC  time.Time
	sweepAt time.Duration
}

const (
	// viewWindow 同一访客对同一文章的计数间隔
	viewWindow = 5 * time.Minute
	// viewSweepEvery 过期项清理间隔
	viewSweepEvery = 10 * time.Minute
)

func newViewLimiter() *viewLimiter {
	return &viewLimiter{
		seen:    make(map[string]time.Time),
		window:  viewWindow,
		lastGC:  time.Now(),
		sweepAt: viewSweepEvery,
	}
}

// Allow 判断这次浏览是否应该计数。返回 true 表示「窗口期内第一次」。
func (v *viewLimiter) Allow(articleID uint, visitor string) bool {
	key := visitor + "|" + itoa(articleID)
	now := time.Now()

	v.mu.Lock()
	defer v.mu.Unlock()

	v.gcLocked(now)

	if exp, ok := v.seen[key]; ok && now.Before(exp) {
		return false
	}
	v.seen[key] = now.Add(v.window)
	return true
}

// gcLocked 定期清理过期条目；调用方必须已持锁。
func (v *viewLimiter) gcLocked(now time.Time) {
	if now.Sub(v.lastGC) < v.sweepAt {
		return
	}
	for k, exp := range v.seen {
		if now.After(exp) {
			delete(v.seen, k)
		}
	}
	v.lastGC = now
}

// itoa 避免为了转一个 uint 引入 strconv。
func itoa(n uint) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
