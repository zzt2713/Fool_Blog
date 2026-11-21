//go:build !windows

package handler

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// systemMetrics 从 /proc 读出服务器实时指标（Linux）。
type systemMetrics struct {
	LoadAvg1  float64
	LoadAvg5  float64
	LoadAvg15 float64
	MemTotal  uint64 // 字节
	MemAvail  uint64 // 字节
	MemUsed   uint64 // 字节
	CPUCount  int
}

// readSystemMetrics 失败时返回零值，不影响页面渲染。
func readSystemMetrics() systemMetrics {
	m := systemMetrics{CPUCount: cpuCount()}
	m.readLoad()
	m.readMem()
	return m
}

func cpuCount() int {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "processor") {
			n++
		}
	}
	return n
}

func (m *systemMetrics) readLoad() {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return
	}
	parts := strings.Fields(string(b))
	if len(parts) < 3 {
		return
	}
	m.LoadAvg1, _ = strconv.ParseFloat(parts[0], 64)
	m.LoadAvg5, _ = strconv.ParseFloat(parts[1], 64)
	m.LoadAvg15, _ = strconv.ParseFloat(parts[2], 64)
}

func (m *systemMetrics) readMem() {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return
	}
	var total, avail uint64
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		line := sc.Text()
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, _ := strconv.ParseUint(fields[1], 10, 64)
		val *= 1024 // kB -> B
		switch fields[0] {
		case "MemTotal:":
			total = val
		case "MemAvailable:":
			avail = val
		}
	}
	m.MemTotal = total
	m.MemAvail = avail
	if total > avail {
		m.MemUsed = total - avail
	}
}
