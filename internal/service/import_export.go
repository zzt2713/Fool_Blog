package service

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const (
	importImageMaxDimension = 12000
	importImageMaxPixels    = 50_000_000
	importGIFMaxFrames      = 500
	importGIFMaxTotalPixels = 80_000_000
)

// ImportResult 描述 Markdown 导入的结果。
type ImportResult struct {
	Title   string
	Content string
	Notes   []string
}

// ImportMarkdown 读取上传的 markdown 文件，处理本地图片，返回新的正文内容。
//   - srcPath: 上传文件在磁盘上的临时位置
//   - filename: 原文件名（用于推断标题）
//   - articleImgDir: 文章图片存放目录（如 uploads/article）
//   - maxImageBytes: 单张本地图片允许的最大字节数
func ImportMarkdown(srcPath, filename, articleImgDir string, maxImageBytes int64) (*ImportResult, error) {
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, err
	}
	baseDir, err := filepath.Abs(filepath.Dir(srcPath))
	if err != nil {
		return nil, err
	}
	if maxImageBytes <= 0 {
		maxImageBytes = 5 << 20
	}
	content := string(raw)
	title := titleFromMarkdown(content)
	if title == "" {
		title = strings.TrimSuffix(filename, filepath.Ext(filename))
	}

	notes := []string{}
	imgRe := regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)
	content = imgRe.ReplaceAllStringFunc(content, func(match string) string {
		m := imgRe.FindStringSubmatch(match)
		if len(m) < 3 {
			return match
		}
		alt, link := m[1], strings.TrimSpace(m[2])
		if strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
			return match
		}
		localPath, err := resolveImportImagePath(baseDir, link)
		if err != nil {
			notes = append(notes, "图片不存在: "+link)
			return match
		}
		data, ext, err := readImportImage(localPath, maxImageBytes)
		if err != nil {
			notes = append(notes, "图片复制失败: "+link)
			return match
		}
		// 与上传一致：按年月落子目录（YYYY/MM），相册页靠路径判定日期
		target := filepath.Join(articleImgDir, time.Now().Format("2006/01"))
		if err := os.MkdirAll(target, 0o755); err != nil {
			notes = append(notes, "无法创建图片目录: "+err.Error())
			return match
		}
		newName := uuid.NewString() + ext
		dst := filepath.Join(target, newName)
		if err := writeImportFile(dst, data); err != nil {
			notes = append(notes, "图片复制失败: "+link)
			return match
		}
		newURL := "/" + filepath.ToSlash(dst)
		return fmt.Sprintf("![%s](%s)", alt, newURL)
	})

	return &ImportResult{Title: title, Content: content, Notes: notes}, nil
}

func titleFromMarkdown(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return ""
}

// resolveImportImagePath 只允许读取导入 Markdown 所在目录内的常规文件。
func resolveImportImagePath(baseDir, link string) (string, error) {
	if link == "" || strings.ContainsAny(link, "\\\x00") || strings.Contains(link, "://") {
		return "", errors.New("invalid image path")
	}
	if strings.HasPrefix(link, "/") || filepath.IsAbs(link) || filepath.VolumeName(link) != "" {
		return "", errors.New("absolute image path")
	}
	clean := filepath.Clean(filepath.FromSlash(link))
	if clean == "." || clean == ".." ||
		strings.HasPrefix(clean, ".."+string(os.PathSeparator)) ||
		filepath.IsAbs(clean) || filepath.VolumeName(clean) != "" {
		return "", errors.New("image path escapes import directory")
	}
	baseAbs, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	targetAbs, err := filepath.Abs(filepath.Join(baseAbs, clean))
	if err != nil || !withinImportDir(baseAbs, targetAbs) {
		return "", errors.New("image path escapes import directory")
	}
	realBase, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		return "", err
	}
	realTarget, err := filepath.EvalSymlinks(targetAbs)
	if err != nil || !withinImportDir(realBase, realTarget) {
		return "", errors.New("image path escapes import directory")
	}
	info, err := os.Stat(realTarget)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	return realTarget, nil
}

func withinImportDir(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func readImportImage(path string, maxBytes int64) ([]byte, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 || int64(len(data)) > maxBytes {
		return nil, "", errors.New("image too large or empty")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > importImageMaxDimension || cfg.Height > importImageMaxDimension ||
		int64(cfg.Width)*int64(cfg.Height) > importImageMaxPixels {
		return nil, "", errors.New("invalid image")
	}
	var ext string
	switch format {
	case "jpeg":
		ext = ".jpg"
	case "png":
		ext = ".png"
	case "gif":
		img, err := gif.DecodeAll(bytes.NewReader(data))
		if err != nil || len(img.Image) == 0 || len(img.Image) > importGIFMaxFrames {
			return nil, "", errors.New("invalid gif")
		}
		var total int64
		for _, frame := range img.Image {
			b := frame.Bounds()
			total += int64(b.Dx()) * int64(b.Dy())
			if total > importGIFMaxTotalPixels {
				return nil, "", errors.New("gif too large")
			}
		}
		ext = ".gif"
	case "webp":
		ext = ".webp"
	case "bmp":
		ext = ".bmp"
	default:
		return nil, "", errors.New("unsupported image format")
	}
	if format != "gif" {
		if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
			return nil, "", errors.New("invalid image data")
		}
	}
	return data, ext, nil
}

func writeImportFile(dst string, data []byte) error {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := out.Write(data); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}

// ExportSingle 把单篇文章写出 .md 文件，返回磁盘绝对路径与建议文件名。
func ExportSingle(title, content, exportDir string) (string, string, error) {
	if err := os.MkdirAll(exportDir, 0o755); err != nil {
		return "", "", err
	}
	clean := safeFilename(title)
	name := fmt.Sprintf("%s-%s.md", clean, time.Now().Format("20060102"))
	abs := filepath.Join(exportDir, name)
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		return "", "", err
	}
	return abs, name, nil
}

// WriteExportZip 将多篇 markdown 文件打包为 zip，写到 http.ResponseWriter。
func WriteExportZip(w http.ResponseWriter, items []struct{ Title, Content string }) error {
	zw := zip.NewWriter(w)
	closed := false
	defer func() {
		if !closed {
			_ = zw.Close()
		}
	}()
	for _, it := range items {
		name := safeFilename(it.Title) + ".md"
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := f.Write([]byte(it.Content)); err != nil {
			return err
		}
	}
	err := zw.Close()
	closed = true
	return err
}

var unsafeFileRe = regexp.MustCompile(`[\\/:*?"<>|]`)

func safeFilename(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		s = "untitled"
	}
	s = unsafeFileRe.ReplaceAllString(s, "_")
	if len(s) > 80 {
		runes := []rune(s)
		if len(runes) > 80 {
			s = string(runes[:80])
		}
	}
	return s
}
