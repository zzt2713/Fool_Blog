package moderation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const profanityEndpoint = "https://uapis.cn/api/v1/text/profanitycheck"

// 单次检测长度上限（uapis 限制 256KB，评论场景 32KB 已绰绰有余）
const maxCheckBytes = 32 * 1024

var httpClient = &http.Client{Timeout: 6 * time.Second}

// CheckProfanity 调用 uapis 敏感词快速检测接口。
// 返回 safe=true 表示未命中敏感词；命中时 safe=false 并返回命中词列表。
// 网络超时或服务端非 200 错误时返回 err，由调用方决定降级策略。
func CheckProfanity(text, apiKey string) (safe bool, hitWords []string, err error) {
	text = strings.TrimSpace(text)
	if text == "" || strings.TrimSpace(apiKey) == "" {
		return true, nil, nil
	}
	if len(text) > maxCheckBytes {
		text = text[:maxCheckBytes]
	}

	payload, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return true, nil, err
	}

	req, err := http.NewRequest(http.MethodPost, profanityEndpoint, bytes.NewReader(payload))
	if err != nil {
		return true, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("User-Agent", "Fool-Blog-Moderation/1.0")

	resp, err := httpClient.Do(req)
	if err != nil {
		return true, nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return true, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return true, nil, fmt.Errorf("profanity api status %d: %s", resp.StatusCode, string(body[:min(len(body), 160)]))
	}

	var result struct {
		Status         string   `json:"status"`
		MaskedText     string   `json:"masked_text"`
		ForbiddenWords []string `json:"forbidden_words"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return true, nil, err
	}

	if strings.EqualFold(result.Status, "forbidden") {
		return false, result.ForbiddenWords, nil
	}
	return true, nil, nil
}


// FormatReason 生成给用户看的违规提示（敏感词部分打码显示）。
// 这里提供命中词的中文格式化摘要，避免把用户脏话原文直接暴露在报错提示里。
func FormatReason(hitWords []string) string {
	if len(hitWords) == 0 {
		return "包含不当词汇"
	}
	n := len(hitWords)
	if n > 2 {
		return fmt.Sprintf("包含 %d 处不当词汇（如「%s」「%s」等）", n, maskWord(hitWords[0]), maskWord(hitWords[1]))
	}
	parts := make([]string, 0, n)
	for _, w := range hitWords {
		parts = append(parts, "「"+maskWord(w)+"」")
	}
	return "包含敏感词 " + strings.Join(parts, "、")
}

// maskWord 对敏感词打码中间部分，既让用户知道哪里违规，又不在提示里完整展示脏字
func maskWord(w string) string {
	runes := []rune(w)
	if len(runes) <= 1 {
		return "*"
	}
	if len(runes) == 2 {
		return string(runes[0]) + "*"
	}
	return string(runes[0]) + strings.Repeat("*", len(runes)-2) + string(runes[len(runes)-1])
}
