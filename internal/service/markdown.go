package service

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/webp"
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

// customHeadingIDs 实现 goldmark 的 parser.IDs 接口，替换默认的锚点生成逻辑。
// 默认实现（goldmark 内置）有两个问题：
//  1. 中文标题会被剥成空串，全部塌缩为 heading / heading-1 / heading-2 …，
//     目录锚点失去语义，且跨文章不稳定；
//  2. 「## Comments」这类标题会生成 id="comments"，与页面固有的 #comments、
//     #ai-review 等元素撞车，使 getElementById 取到正文标题，评论与 AI 点评的 JS 失效。
//
// 本实现：保留中日韩文字生成可读锚点、统一加 h- 前缀、并主动避开页面保留 id。
type customHeadingIDs struct {
	used map[string]bool
}

const headingIDPrefix = "h-"

// reservedHeadingIDs：模板里已占用的 id，正文锚点必须避开（否则同 id 重复）
var reservedHeadingIDs = map[string]bool{
	"comments": true, "ai-review": true, "article-toc": true,
	"toc-toggle-btn": true, "mobile-toc-dropdown": true,
	"like-count": true, "fav-btn": true, "sub-btn": true,
	"qr-modal": true, "emoji-picker": true, "float-actions": true,
	"btn-top": true, "progress-bar": true, "site-days": true,
	"hero-typed": true, "menuToggle": true, "colorPickerToggle": true,
	"wpUpload": true, "wpRefresh": true, "darkToggle": true,
}

func newCustomHeadingIDs() *customHeadingIDs {
	return &customHeadingIDs{used: map[string]bool{}}
}

// slugifyHeading 由标题原文生成锚点片段，保留中日韩文字与字母数字。
func slugifyHeading(text string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range text {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
			prevDash = false
		case r == ' ' || r == '-' || r == '_' || r == '/' || r == '.' ||
			r == '、' || r == '，' || r == ',':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
		// 其余标点（含全角）直接丢弃
	}
	return strings.Trim(b.String(), "-")
}

func (c *customHeadingIDs) Generate(value []byte, kind ast.NodeKind) []byte {
	base := headingIDPrefix + slugifyHeading(string(value))
	if base == headingIDPrefix {
		base = headingIDPrefix + "section"
	}
	if reservedHeadingIDs[strings.TrimPrefix(base, headingIDPrefix)] {
		base += "-sec"
	}
	id := base
	for i := 2; c.used[id]; i++ {
		id = base + "-" + strconv.Itoa(i)
	}
	c.used[id] = true
	return []byte(id)
}

// Put 登记模板显式指定的 id（标题后跟 {#custom-id} 语法时用到）
func (c *customHeadingIDs) Put(value []byte) {
	c.used[string(value)] = true
}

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
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
			parser.WithHeadingAttribute(),
		),
	)
}

// RenderAIReview 把 AI 点评渲染成 HTML。
// 模型有时会把「核心主题 / 写作亮点 / 改进建议」三块挤在一行里（老提示词甚至
// 明确要求「不能换行」），渲染后只有一个 <p>，页面上就看不到分段。
// 这里在交给 Markdown 之前，把「**xxx**：」开头的模块拆成独立段落，
// 保证无论模型怎么输出，最终都是三段。
// mdSafe 是给 AI 生成内容用的渲染器：不开 html.WithUnsafe()。
// AI 点评来自 LLM 输出，内容不经过人工审核就会上页面；
// 用带 Unsafe 的渲染器意味着提示词注入能让模型输出的 <script>/<img onerror>
// 原样进入页面，形成存储型 XSS。这里把所有原始 HTML 转义成文本，只保留 Markdown 语法。
var mdSafe = goldmark.New(
	goldmark.WithExtensions(
		extension.GFM,
		extension.Table,
		extension.Strikethrough,
		extension.Linkify,
	),
	goldmark.WithParserOptions(parser.WithAutoHeadingID()),
)

// RenderAIReview 把 AI 点评渲染成 HTML。
// 注意：这里刻意不用 RenderMarkdown —— 那个开了 raw HTML 直通。
func RenderAIReview(src string) (string, error) {
	var buf bytes.Buffer
	if err := mdSafe.Convert([]byte(splitAIReviewSections(src)), &buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// splitAIReviewSections 在每个「**标题**：」前插入空行（首个除外）。
// 已经在行首/段首的保持不变，避免重复插入空行。
func splitAIReviewSections(src string) string {
	re := regexp.MustCompile(`\*\*[^*\n]{2,12}\*\*[：:]`)
	locs := re.FindAllStringIndex(src, -1)
	if len(locs) <= 1 {
		return src
	}
	var b strings.Builder
	last := 0
	for i, loc := range locs {
		if i == 0 {
			continue
		}
		start := loc[0]
		// 前面已经是空行（\n\n 或段首）则跳过
		prefix := src[last:start]
		b.WriteString(prefix)
		trimmed := strings.TrimRight(prefix, " \t")
		if !strings.HasSuffix(trimmed, "\n\n") {
			if strings.HasSuffix(trimmed, "\n") {
				b.WriteString("\n")
			} else {
				b.WriteString("\n\n")
			}
		}
		last = start
	}
	b.WriteString(src[last:])
	return b.String()
}

func RenderMarkdown(src string) (string, error) {
	var buf bytes.Buffer
	// 每次渲染都用新的 id 集合，保证同一篇文章内锚点唯一，
	// 且不会因跨请求复用而把编号一直往后累加。
	ctx := parser.NewContext(parser.WithIDs(newCustomHeadingIDs()))
	if err := md.Convert([]byte(src), &buf, parser.WithContext(ctx)); err != nil {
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

	// 正文图片补懒加载与固有宽高，避免整页图片同时下载、加载后跳版
	html = addImageAttrs(html)

	return html, nil
}

// 匹配渲染结果里的 <img ...>，只处理还没有 loading 属性的（避免重复注入）
var imgTagRe = regexp.MustCompile(`<img\b[^>]*>`)

// 已在 <img> 上的 loading 属性
var loadingAttrRe = regexp.MustCompile(`\bloading\s*=`)

func addImageAttrs(renderedHTML string) string {
	return imgTagRe.ReplaceAllStringFunc(renderedHTML, func(tag string) string {
		if loadingAttrRe.MatchString(tag) {
			return tag
		}
		var sb strings.Builder
		// 在 <img 后面插入属性，保留原有 src/alt 顺序
		sb.WriteString(`<img loading="lazy" decoding="async"`)
		rest := tag[len("<img"):]

		// 有 src 才值得读宽高；读出来按固有比例写 width/height，
		// CSS 的 max-width:100%;height:auto 仍会让它等比缩放到容器内。
		if src := imgSrcRe.FindStringSubmatch(tag); src != nil && src[1] != "" {
			if w, h := imageIntrinsicSize(src[1]); w > 0 && h > 0 {
				sb.WriteString(` width="`)
				sb.WriteString(strconv.Itoa(w))
				sb.WriteString(`" height="`)
				sb.WriteString(strconv.Itoa(h))
				sb.WriteString(`"`)
			}
		}
		sb.WriteString(rest)
		return sb.String()
	})
}

var imgSrcRe = regexp.MustCompile(`\bsrc\s*=\s*"([^"]*)"`)

// imageSizeCache 缓存 URL → 宽高，渲染同一篇文章时不必反复读同一个文件
var imageSizeCache sync.Map

// imageIntrinsicSize 读本地图片头拿固有宽高。外部链接、读取失败都返回 0,0，
// 此时只加 loading/decoding 不写尺寸（宁可少写，不写错的宽高比）。
func imageIntrinsicSize(src string) (int, int) {
	if !strings.HasPrefix(src, "/uploads/") {
		return 0, 0
	}
	if v, ok := imageSizeCache.Load(src); ok {
		s := v.([2]int)
		return s[0], s[1]
	}
	w, h := 0, 0
	if path, ok := localUploadPath(src); ok {
		if f, err := os.Open(path); err == nil {
			if cfg, _, err := image.DecodeConfig(f); err == nil &&
				cfg.Width > 0 && cfg.Height > 0 &&
				cfg.Width <= 20000 && cfg.Height <= 20000 {
				w, h = cfg.Width, cfg.Height
			}
			f.Close()
		}
	}
	imageSizeCache.Store(src, [2]int{w, h})
	return w, h
}

// localUploadPath 把 /uploads/... 转成严格限制在 uploads 根目录内的本地路径。
// 拒绝绝对路径、反斜杠、NUL、.. 以及符号链接逃逸。
func localUploadPath(src string) (string, bool) {
	raw := strings.SplitN(src, "?", 2)[0]
	rel := strings.TrimPrefix(raw, "/uploads/")
	if rel == "" || strings.ContainsAny(rel, "\\\x00") {
		return "", false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
	}
	root, err := filepath.Abs("uploads")
	if err != nil {
		return "", false
	}
	full, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil || !withinDir(root, full) {
		return "", false
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	realFull, err := filepath.EvalSymlinks(full)
	if err != nil || !withinDir(realRoot, realFull) {
		return "", false
	}
	return realFull, true
}

func withinDir(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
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
