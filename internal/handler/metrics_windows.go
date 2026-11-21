//go:build windows

package handler

import "runtime"

// systemMetrics 在 Windows 上只填 CPU 核数，其余留零值。
// 生产环境跑 Linux，监控数据由 metrics_unix.go 提供。
type systemMetrics struct {
	LoadAvg1  float64
	LoadAvg5  float64
	LoadAvg15 float64
	MemTotal  uint64
	MemAvail  uint64
	MemUsed   uint64
	CPUCount  int
}

func readSystemMetrics() systemMetrics {
	return systemMetrics{CPUCount: runtime.NumCPU()}
}
