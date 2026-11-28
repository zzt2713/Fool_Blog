package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

// 访问信标（第二层过滤）：
//   中间件只负责「读统计」，不再直接记录访客；
//   真正的计数由前端 JS 信标触发（/api/visit），只有跑了 JS 的浏览器才会发。
//
// 防伪造：
//   每次页面渲染时生成一次性 nonce，绑定到访客 IP，10 分钟内有效；
//   信标提交 nonce，服务端校验「存在 + IP 匹配 + 未过期」后消费掉。
//   这样别人直接 POST /api/visit 没有有效 nonce，刷不了数。

const (
	visitNonceTTL      = 10 * time.Minute
	visitNonceSweep    = 5 * time.Minute
	visitNonceMaxCount = 20000 // 超过就强制清理，防内存膨胀
)

type visitNonceStore struct {
	mu     sync.Mutex
	items  map[string]nonceEntry
	lastGC time.Time
}

type nonceEntry struct {
	ip      string
	expires time.Time
}

var visitNonces = &visitNonceStore{
	items:  make(map[string]nonceEntry),
	lastGC: time.Now(),
}

// NewVisitNonce 为当前访客签发一次性 nonce。
func NewVisitNonce(ip string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	n := hex.EncodeToString(b)

	visitNonces.mu.Lock()
	defer visitNonces.mu.Unlock()
	visitNonces.gcLocked(time.Now())
	if len(visitNonces.items) >= visitNonceMaxCount {
		// 极端情况下直接清空，宁可丢几个计数也不让内存涨
		visitNonces.items = make(map[string]nonceEntry)
	}
	visitNonces.items[n] = nonceEntry{ip: ip, expires: time.Now().Add(visitNonceTTL)}
	return n
}

// ConsumeVisitNonce 校验并消费 nonce。成功返回 true。
func ConsumeVisitNonce(nonce, ip string) bool {
	if nonce == "" {
		return false
	}
	visitNonces.mu.Lock()
	defer visitNonces.mu.Unlock()

	e, ok := visitNonces.items[nonce]
	if !ok {
		return false
	}
	// 一次性：无论校验结果如何都删掉，避免被复用重放
	delete(visitNonces.items, nonce)

	if time.Now().After(e.expires) {
		return false
	}
	return strings.EqualFold(e.ip, ip)
}

func (s *visitNonceStore) gcLocked(now time.Time) {
	if now.Sub(s.lastGC) < visitNonceSweep {
		return
	}
	for k, e := range s.items {
		if now.After(e.expires) {
			delete(s.items, k)
		}
	}
	s.lastGC = now
}
