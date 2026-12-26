package handler

import (
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// 相册分组用的日期判定：
//  1. 子目录 YYYY/MM（新上传的图按年月落盘，最可靠）
//  2. 文件名里的 image-YYYYMMDDHHMMSS（Typora 截图命名）
//  3. 文件 mtime（早期平铺在根目录的 UUID 图只能靠它）
var (
	albumDirDateRe  = regexp.MustCompile(`^(\d{4})/(\d{2})/`)
	albumFileDateRe = regexp.MustCompile(`image-(\d{4})(\d{2})(\d{2})`)
)

// 缩略图：首次用到时生成并落盘，之后直接读缓存。
// 缓存目录与文章图目录同级（uploads/album_thumbs），不会被 scanAlbum 当成相册内容。
const (
	albumThumbDir = "album_thumbs"
	// 两档宽度：相册网格在手机上约 180px、桌面上约 260px 一列（6 列瀑布流），
	// 320 足够 2x 屏；640 给平板/窄屏桌面。原来固定 480，手机端白下载一倍多。
	albumThumbWidth = 480 // 默认档（未指定 w 时沿用旧的 480，保证老缓存有效）
	albumThumbQ     = 82

	// 解码前的尺寸/像素上限，防止超大图片在生成缩略图时耗尽内存。
	albumThumbDecodeMaxDimension = 12000
	albumThumbDecodeMaxPixels    = 50_000_000
	albumThumbGIFMaxFrames       = 500
	albumThumbGIFMaxTotalPixels  = 80_000_000
)

// 同时解码的图片数量上限：服务器 2 核、内存不宽裕，并发太高会顶到 OOM
var albumThumbSem = make(chan struct{}, 2)

// startTime 进程启动时间，用于后台展示运行时长。
var startTime = time.Now()

// 首次访问相册时后台把整目录缩略图预热一遍，避免首屏 85 张图同时解码
var albumWarmOnce sync.Once

type albumImage struct {
	Src     string // 原图地址（灯箱用）
	Thumb   string // 缩略图地址（网格用）
	Name    string
	Date    string    // YYYY-MM-DD
	ModTime time.Time // 上传时间（文件 mtime），同一天内按它排真实顺序
	W, H    int       // 原图宽高，写进 img 属性防止瀑布流加载时跳动
}

type albumMonth struct {
	Month  int
	Anchor string
	Images []albumImage
}

type albumYear struct {
	Year   int
	Months []albumMonth
	Count  int
}

// 相册扫描结果缓存：scanAlbum 要 WalkDir 整个 uploads/article 目录，
// 文件越多越慢（173 个文件时约 30~80ms）。目录内容 5 分钟内基本不变，
// 缓存后重复访问几乎是 0 开销。新上传的图最多 5 分钟后出现。
var (
	albumCacheMu    sync.Mutex
	albumCacheYears []albumYear
	albumCacheTotal int
	albumCacheAt    time.Time
)

const albumCacheTTL = 5 * time.Minute

// Album 相册页：扫描文章图片目录，按年月分组渲染。
// 只做新版模板，旧版导航链接 /album 也落到同一页面。
func (h *Handler) Album() gin.HandlerFunc {
	dir := h.Cfg.Upload.ArticleDir
	return func(c *gin.Context) {
		albumWarmOnce.Do(func() { go warmAlbumThumbs(dir) })

		albumCacheMu.Lock()
		var years []albumYear
		var total int
		if time.Since(albumCacheAt) < albumCacheTTL && albumCacheYears != nil {
			years, total = albumCacheYears, albumCacheTotal
		} else {
			years, total = scanAlbum(dir)
			albumCacheYears, albumCacheTotal, albumCacheAt = years, total, time.Now()
		}
		albumCacheMu.Unlock()
		monthCount := 0
		for _, y := range years {
			monthCount += len(y.Months)
		}
		renderFront(c, "album", h.viewData(c, gin.H{
			"Title":      "相册",
			"Years":      years,
			"Total":      total,
			"MonthCount": monthCount,
			"YearCount":  len(years),
		}))
	}
}

// AlbumThumb 返回缩略图。key 是原图相对路径的 base64url 编码（可逆，无需查表）。
// 缓存缺失时现场生成；生成失败则退回原图，保证相册不出现破图。
func (h *Handler) AlbumThumb() gin.HandlerFunc {
	dir := h.Cfg.Upload.ArticleDir
	root := albumThumbRoot(dir)
	return func(c *gin.Context) {
		key := c.Param("key")
		raw, err := base64.RawURLEncoding.DecodeString(key)
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		rel := string(raw)
		src, err := resolveAlbumSource(dir, rel)
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		// 宽度档位：只接受白名单值，避免被构造出任意尺寸的缓存文件。
		// 未带 w 时用默认 480（兼容已有缓存与旧链接）。
		width := albumThumbWidth
		if ws := c.Query("w"); ws != "" {
			if n, err := strconv.Atoi(ws); err == nil && isAlbumThumbWidthAllowed(n) {
				width = n
			}
		}
		// 缓存文件名带上宽度，不同档位互不覆盖
		cacheName := albumThumbKey(rel)
		if width != albumThumbWidth {
			cacheName = fmt.Sprintf("%s-w%d", cacheName, width)
		}
		thumb := filepath.Join(root, cacheName+".jpg")
		if info, err := os.Stat(thumb); err != nil || !info.Mode().IsRegular() {
			if err := buildAlbumThumb(src, thumb, width); err != nil {
				c.Status(http.StatusNotFound)
				return
			}
		}
		c.Header("Cache-Control", "public, max-age=604800")
		c.File(thumb)
	}
}

func albumThumbRoot(articleDir string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(articleDir)), albumThumbDir)
}

func albumThumbKey(rel string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(rel))
}

func isAlbumThumbWidthAllowed(n int) bool {
	switch n {
	case 320, albumThumbWidth, 640:
		return true
	}
	return false
}

// resolveAlbumSource 校验相册图片相对路径并返回真实文件路径。
// 拒绝绝对路径、盘符、反斜杠、空路径段和任何目录穿越；
// 再用 EvalSymlinks 确认符号链接没有逃逸出相册目录。
func resolveAlbumSource(dir, raw string) (string, error) {
	if raw == "" || strings.ContainsRune(raw, '\x00') || strings.Contains(raw, "\\") || strings.Contains(raw, ":") {
		return "", errors.New("invalid album path")
	}
	if strings.HasPrefix(raw, "/") {
		return "", errors.New("invalid album path")
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", errors.New("invalid album path")
		}
	}
	baseAbs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	srcAbs, err := filepath.Abs(filepath.Join(baseAbs, filepath.FromSlash(raw)))
	if err != nil {
		return "", err
	}
	if !isWithinDir(baseAbs, srcAbs) {
		return "", errors.New("invalid album path")
	}
	realBase, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		return "", err
	}
	realSrc, err := filepath.EvalSymlinks(srcAbs)
	if err != nil {
		return "", err
	}
	if !isWithinDir(realBase, realSrc) {
		return "", errors.New("invalid album path")
	}
	info, err := os.Stat(realSrc)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	return realSrc, nil
}

func isWithinDir(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// buildAlbumThumb 把原图等比缩到指定宽度，编码成 JPEG。
// 先写临时文件再 rename，避免预热协程和实时请求同时写同一个文件。
func buildAlbumThumb(src, dst string, width int) error {
	albumThumbSem <- struct{}{}
	defer func() { <-albumThumbSem }()

	if info, err := os.Stat(dst); err == nil {
		if info.Mode().IsRegular() {
			return nil
		}
		return errors.New("缩略图缓存路径不是常规文件")
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()

	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > albumThumbDecodeMaxDimension || cfg.Height > albumThumbDecodeMaxDimension ||
		int64(cfg.Width)*int64(cfg.Height) > albumThumbDecodeMaxPixels {
		return errors.New("图片尺寸超出限制")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	var img image.Image
	if format == "gif" {
		g, err := gif.DecodeAll(f)
		if err != nil {
			return err
		}
		if len(g.Image) == 0 || len(g.Image) > albumThumbGIFMaxFrames {
			return errors.New("GIF 帧数超出限制")
		}
		var total int64
		for _, frame := range g.Image {
			b := frame.Bounds()
			total += int64(b.Dx()) * int64(b.Dy())
			if total > albumThumbGIFMaxTotalPixels {
				return errors.New("GIF 像素超出限制")
			}
		}
		img = g.Image[0]
	} else {
		img, _, err = image.Decode(f)
		if err != nil {
			return err
		}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 ||
		w > albumThumbDecodeMaxDimension || h > albumThumbDecodeMaxDimension ||
		int64(w)*int64(h) > albumThumbDecodeMaxPixels {
		return errors.New("图片尺寸超出限制")
	}
	tw := width
	if w < tw {
		tw = w
	}
	th := h * tw / w
	if th < 1 {
		th = 1
	}
	small := image.NewRGBA(image.Rect(0, 0, tw, th))
	// 先铺白底：带透明通道的 PNG 直接转 JPEG 会把透明区压成黑色
	draw.Draw(small, small.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(small, small.Bounds(), img, b, draw.Over, nil)

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), "tmp-*.jpg")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := jpeg.Encode(tmp, small, &jpeg.Options{Quality: albumThumbQ}); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		os.Remove(tmpName)
		if info, statErr := os.Stat(dst); statErr == nil && info.Mode().IsRegular() {
			return nil
		}
		return err
	}
	return nil
}

func warmAlbumThumbs(dir string) {
	root := albumThumbRoot(dir)
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !isAlbumImageExt(strings.ToLower(filepath.Ext(d.Name()))) {
			return nil
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return nil
		}
		// 预热只生成默认档；其他档位首次被请求时按需生成
		dst := filepath.Join(root, albumThumbKey(filepath.ToSlash(rel))+".jpg")
		_ = buildAlbumThumb(p, dst, albumThumbWidth)
		return nil
	})
}

// albumImageSize 只读图片头拿宽高，用于给 img 预留位置
func albumImageSize(p string) (int, int) {
	f, err := os.Open(p)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func scanAlbum(dir string) ([]albumYear, int) {
	var images []albumImage
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if !isAlbumImageExt(ext) {
			return nil
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)

		// 目录只给年月（YYYY/MM），具体到日要靠文件名或 mtime。
		// 不能把日硬编码成 -01：上传图是 UUID 命名、不带日期，
		// 那样同月所有图片都会显示成同一天（曾出现整月都显示 2026-11-01）。
		date := ""
		var modTime time.Time
		var dirYear, dirMonth string
		if m := albumDirDateRe.FindStringSubmatch(rel); m != nil {
			dirYear, dirMonth = m[1], m[2]
		}
		if info, ierr := d.Info(); ierr == nil {
			modTime = info.ModTime()
		}
		if m := albumFileDateRe.FindStringSubmatch(d.Name()); m != nil {
			date = m[1] + "-" + m[2] + "-" + m[3]
		} else if !modTime.IsZero() {
			// mtime 与目录年月冲突时以文件为准（文件可能后来被重新处理过），
			// 但目录存在且年月一致时直接用，避免跨时区/复制导致的偏移。
			if dirYear != "" && modTime.Format("2006") != dirYear {
				date = dirYear + "-" + dirMonth + "-01"
			} else {
				date = modTime.Format("2006-01-02")
			}
		} else if dirYear != "" {
			date = dirYear + "-" + dirMonth + "-01"
		} else {
			date = time.Now().Format("2006-01-02")
		}

		w, h := albumImageSize(p)
		images = append(images, albumImage{
			Src:     "/" + filepath.ToSlash(filepath.Join(dir, rel)),
			Thumb:   "/album_thumb/" + albumThumbKey(rel),
			Name:    d.Name(),
			Date:    date,
			ModTime: modTime,
			W:       w,
			H:       h,
		})
		return nil
	})

	// 日期新的在前；同一天内按上传时间（文件 mtime）倒序，最近传的排在前面。
	// 原来用文件名倒序，但上传图是 UUID 命名，字母顺序和上传先后无关，看起来是乱的。
	// mtime 相同（批量导入等）时退回文件名，保证多次访问顺序稳定。
	sort.Slice(images, func(i, j int) bool {
		if images[i].Date != images[j].Date {
			return images[i].Date > images[j].Date
		}
		if !images[i].ModTime.Equal(images[j].ModTime) {
			return images[i].ModTime.After(images[j].ModTime)
		}
		return images[i].Name > images[j].Name
	})

	var years []albumYear
	yearIdx := map[string]int{}
	monthIdx := map[string]int{}
	for _, img := range images {
		y := img.Date[:4]
		mo := img.Date[5:7]
		mi, _ := strconv.Atoi(mo)

		yi, ok := yearIdx[y]
		if !ok {
			yi = len(years)
			yearIdx[y] = yi
			yn, _ := strconv.Atoi(y)
			years = append(years, albumYear{Year: yn})
		}
		key := y + "/" + mo
		mj, ok := monthIdx[key]
		if !ok {
			mj = len(years[yi].Months)
			monthIdx[key] = mj
			years[yi].Months = append(years[yi].Months, albumMonth{
				Month:  mi,
				Anchor: "m-" + y + "-" + mo,
			})
		}
		years[yi].Months[mj].Images = append(years[yi].Months[mj].Images, img)
		years[yi].Count++
	}

	// 月份、年份都按倒序排（WalkDir 已按文件名，这里显式再排一次保证年月有序）
	for i := range years {
		sort.Slice(years[i].Months, func(a, b int) bool {
			return years[i].Months[a].Month > years[i].Months[b].Month
		})
	}
	sort.Slice(years, func(i, j int) bool { return years[i].Year > years[j].Year })

	return years, len(images)
}

func isAlbumImageExt(ext string) bool {
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp":
		return true
	}
	return false
}
