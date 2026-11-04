package handler

import (
	"crypto/sha1"
	"encoding/hex"
	"sync"
)

// renderedCache 缓存文章正文的 Markdown 渲染结果。
//
// 详情页每次请求都要把整篇 Markdown 重新渲染一遍（大文章接近 20 万字符），
// 而渲染结果只取决于正文源文本，与请求本身无关，所以用正文的哈希做键即可：
// 正文一改哈希就变，缓存自动失效，不存在陈旧页面的风险。
type renderedCache struct {
	mu      sync.Mutex
	entries map[uint]renderedEntry
	bytes   int
}

type renderedEntry struct {
	hash string
	html string
}

// renderedCacheMaxBytes 缓存正文 HTML 的总字节上限，超过就整体丢弃重来。
// 文章正文普遍在几十 KB 量级，8MB 足够放下全站所有文章。
const renderedCacheMaxBytes = 8 << 20

func newRenderedCache() *renderedCache {
	return &renderedCache{entries: make(map[uint]renderedEntry)}
}

func hashContent(src string) string {
	sum := sha1.Sum([]byte(src))
	return hex.EncodeToString(sum[:])
}

// Get 取出该文章对应正文的渲染结果；正文已改动则未命中。
func (c *renderedCache) Get(id uint, src string) (string, bool) {
	h := hashContent(src)
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[id]
	if !ok || e.hash != h {
		return "", false
	}
	return e.html, true
}

// Set 写入渲染结果；同一篇旧版本占用的字节会一并扣掉。
func (c *renderedCache) Set(id uint, src, html string) {
	h := hashContent(src)
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.entries[id]; ok {
		c.bytes -= len(old.html)
	}
	if c.bytes+len(html) > renderedCacheMaxBytes {
		c.entries = make(map[uint]renderedEntry)
		c.bytes = 0
	}
	c.entries[id] = renderedEntry{hash: h, html: html}
	c.bytes += len(html)
}
