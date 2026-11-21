package middleware

import (
	"log"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

// 请求指标：由 RequestLogger 累加，供后台系统监控读取。
// 用原子操作，避免给每个请求加锁。
var (
	TotalRequests   uint64 // 进程启动以来累计请求数
	ActiveRequests  int64  // 当前正在处理的请求数
	Requests4xx     uint64
	Requests5xx     uint64
	TotalDurationNs uint64 // 累计响应耗时（纳秒），用于算平均
)

// RequestMetricsSnapshot 返回指标快照。
type RequestMetricsSnapshot struct {
	TotalRequests   uint64
	ActiveRequests  int64
	Requests4xx     uint64
	Requests5xx     uint64
	AvgDurationMs   float64
}

// SnapshotMetrics 读取当前指标快照。
func SnapshotMetrics() RequestMetricsSnapshot {
	total := atomic.LoadUint64(&TotalRequests)
	dur := atomic.LoadUint64(&TotalDurationNs)
	avgMs := 0.0
	if total > 0 {
		avgMs = float64(dur) / float64(total) / 1e6
	}
	return RequestMetricsSnapshot{
		TotalRequests:  total,
		ActiveRequests: atomic.LoadInt64(&ActiveRequests),
		Requests4xx:    atomic.LoadUint64(&Requests4xx),
		Requests5xx:    atomic.LoadUint64(&Requests5xx),
		AvgDurationMs:  avgMs,
	}
}

func RequestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		atomic.AddInt64(&ActiveRequests, 1)
		atomic.AddUint64(&TotalRequests, 1)

		c.Next()

		atomic.AddInt64(&ActiveRequests, -1)
		elapsed := time.Since(start)
		atomic.AddUint64(&TotalDurationNs, uint64(elapsed.Nanoseconds()))

		status := c.Writer.Status()
		if status >= 500 {
			atomic.AddUint64(&Requests5xx, 1)
		} else if status >= 400 {
			atomic.AddUint64(&Requests4xx, 1)
		}

		log.Printf("[%s] %s %d %s", c.Request.Method, c.Request.URL.Path, status, elapsed)
	}
}
