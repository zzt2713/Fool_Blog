package handler

import (
	"testing"
	"time"
)

func TestViewLimiterAllow(t *testing.T) {
	vl := newViewLimiter()

	if !vl.Allow(1, "user:2") {
		t.Fatal("first view should count")
	}
	if vl.Allow(1, "user:2") {
		t.Fatal("second view within window should not count")
	}
	// 不同文章、不同访客互不影响
	if !vl.Allow(2, "user:2") {
		t.Fatal("different article should count")
	}
	if !vl.Allow(1, "ip:1.2.3.4") {
		t.Fatal("different visitor should count")
	}
}

func TestViewLimiterWindowExpiry(t *testing.T) {
	vl := newViewLimiter()
	vl.window = 10 * time.Millisecond

	if !vl.Allow(1, "ip:9.9.9.9") {
		t.Fatal("first view should count")
	}
	time.Sleep(15 * time.Millisecond)
	if !vl.Allow(1, "ip:9.9.9.9") {
		t.Fatal("view after window should count again")
	}
}

func TestViewLimiterGC(t *testing.T) {
	vl := newViewLimiter()
	vl.window = time.Millisecond
	vl.sweepAt = 0 // 每次调用都清理

	vl.Allow(1, "ip:8.8.8.8")
	time.Sleep(3 * time.Millisecond)
	vl.Allow(2, "ip:8.8.8.8") // 触发 gc

	vl.mu.Lock()
	defer vl.mu.Unlock()
	if len(vl.seen) != 1 {
		t.Fatalf("expected 1 entry after gc, got %d", len(vl.seen))
	}
}
