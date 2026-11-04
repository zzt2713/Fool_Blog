package util

import (
	"bytes"
	"errors"
	"image"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gen2brain/webp"
	"github.com/google/uuid"
	"golang.org/x/image/draw"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

var allowedImageExt = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".gif":  true,
	".webp": true,
	".bmp":  true,
}

const (
	// 上传图片长边上限。正文容器最宽约 850px，1600 足够覆盖 2x 屏。
	imageMaxEdge = 1600
	// WebP 有损质量：q80 在照片上与 q90 肉眼无差，体积只有其一半。
	imageWebpQuality = 80
	imageWebpMethod  = 4
)

// SaveUploadedImage 保存上传的图片。
// 除 GIF（转码会丢动画）外，一律等比缩到长边 1600 后编码为 WebP 落盘，
// 原图另存到 uploads/origin/<分类>/YYYY/MM 留底，不影响相册扫描目录。
func SaveUploadedImage(file *multipart.FileHeader, dir string, maxBytes int64) (string, error) {
	if file.Size > maxBytes {
		return "", errors.New("文件过大")
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	if !allowedImageExt[ext] {
		return "", errors.New("不支持的图片格式")
	}
	// 按上传年月落子目录（YYYY/MM），相册页靠这个路径判定日期；
	// 早期平铺在根目录的旧图仍由文件名时间戳 / mtime 兜底。
	sub := time.Now().Format("2006/01")
	target := filepath.Join(dir, filepath.FromSlash(sub))
	if err := os.MkdirAll(target, 0o755); err != nil {
		return "", err
	}
	name := uuid.NewString()

	src, err := file.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()

	// GIF 保持原样：转成静态 WebP 会把动图变成一张图
	if ext == ".gif" {
		return saveRaw(src, target, name+ext)
	}

	data, err := io.ReadAll(src)
	if err != nil {
		return "", err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		// 解不开的图（罕见格式/文件损坏）按原样落盘，不让上传失败
		return saveBytes(data, target, name+ext)
	}

	// 原图留底放 uploads/origin 下，与相册扫描的 uploads/article 隔离
	origin := filepath.Join(filepath.Dir(dir), "origin", filepath.Base(dir), filepath.FromSlash(sub))
	if err := os.MkdirAll(origin, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(origin, name+ext), data, 0o644); err != nil {
		return "", err
	}

	url, err := encodeWebp(resizeLongEdge(img, imageMaxEdge), target, name+".webp")
	if err != nil {
		// 编码失败退回原图，保证图能传上去
		return saveBytes(data, target, name+ext)
	}
	return url, nil
}

func resizeLongEdge(src image.Image, maxEdge int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxEdge && h <= maxEdge {
		return src
	}
	nw, nh := maxEdge, h*maxEdge/w
	if h > w {
		nh, nw = maxEdge, w*maxEdge/h
	}
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	// 用 draw.Src 而非 Over：带透明通道的图直接缩放会与黑底混合
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

func encodeWebp(img image.Image, dir, name string) (string, error) {
	dst := filepath.Join(dir, name)
	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	opt := webp.Options{Quality: imageWebpQuality, Method: imageWebpMethod}
	if err := webp.Encode(out, img, opt); err != nil {
		out.Close()
		os.Remove(dst)
		return "", err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return "", err
	}
	return "/" + filepath.ToSlash(dst), nil
}

func saveRaw(src io.Reader, dir, name string) (string, error) {
	dst := filepath.Join(dir, name)
	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	defer out.Close()
	if _, err := io.Copy(out, src); err != nil {
		return "", err
	}
	return "/" + filepath.ToSlash(dst), nil
}

func saveBytes(data []byte, dir, name string) (string, error) {
	dst := filepath.Join(dir, name)
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return "", err
	}
	return "/" + filepath.ToSlash(dst), nil
}

func EnsureDir(p string) error {
	return os.MkdirAll(p, 0o755)
}
