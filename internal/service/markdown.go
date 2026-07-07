package service

import (
	"bytes"
	"regexp"
	"strings"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

// FixImageURLs 将文章中的绝对图片链接转换为相对路径
// 避免 HTTPS 页面加载 HTTP 资源导致混合内容问题
func FixImageURLs(content string) string {
	// 匹配 http:// 或 https:// 开头的图片链接，转换为相对路径
	re := regexp.MustCompile(`(https?://[^"'\s>]+\.(?:png|jpg|jpeg|gif|webp|svg|bmp))`)
	return re.ReplaceAllStringFunc(content, func(url string) string {
		// 提取 /uploads/ 之后的部分
		idx := strings.Index(url, "/uploads/")
		if idx >= 0 {
			return url[idx:]
		}
		return url
	})
}

var md goldmark.Markdown
var fencedLangRe = regexp.MustCompile(`(?m)^` + "```" + `(\w+)`)

func init() {
	md = goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			extension.Footnote,
			extension.TaskList,
			extension.Table,
			extension.Strikethrough,
			extension.Linkify,
			highlighting.NewHighlighting(
				highlighting.WithStyle("github"),
				highlighting.WithFormatOptions(
					chromahtml.WithClasses(true),
					chromahtml.WithLineNumbers(false),
				),
			),
		),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)
}

func RenderMarkdown(src string) (string, error) {
	var buf bytes.Buffer
	if err := md.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	html := buf.String()

	langs := fencedLangRe.FindAllStringSubmatch(src, -1)
	if len(langs) > 0 {
		var sb strings.Builder
		remaining := html
		for _, m := range langs {
			idx := strings.Index(remaining, "<pre")
			if idx < 0 {
				break
			}
			sb.WriteString(remaining[:idx])
			sb.WriteString(`<pre data-lang="`)
			sb.WriteString(m[1])
			sb.WriteString(`"`)
			remaining = remaining[idx+len("<pre"):]
		}
		sb.WriteString(remaining)
		html = sb.String()
	}

	// 自动修复图片链接，避免 HTTPS 混合内容问题
	html = FixImageURLs(html)

	return html, nil
}

type TOCItem struct {
	Level int
	Title string
	ID    string
}

// 从渲染后的 HTML 中抓 H1-H4 标题及其真实锚点 ID。
var htmlHeadingRe = regexp.MustCompile(`(?is)<h([1-4])\s+id="([^"]+)"[^>]*>(.*?)</h[1-4]>`)
var tagStripRe = regexp.MustCompile(`<[^>]+>`)

func ExtractTOC(renderedHTML string) []TOCItem {
	var toc []TOCItem
	for _, m := range htmlHeadingRe.FindAllStringSubmatch(renderedHTML, -1) {
		level := int(m[1][0] - '0')
		id := m[2]
		title := strings.TrimSpace(tagStripRe.ReplaceAllString(m[3], ""))
		if title == "" {
			continue
		}
		toc = append(toc, TOCItem{Level: level, Title: title, ID: id})
	}
	return toc
}

// MakeSummary 从 Markdown 中取摘要。
var headingMDRe = regexp.MustCompile(`(?im)^#{1,6}\s+.*$`)

func MakeSummary(src string, max int) string {
	s := headingMDRe.ReplaceAllString(src, "")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}
