package util

import (
	"bytes"
	"errors"
	"image"
	"image/gif"
	"io"
	"log"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gen2brain/webp"
	"github.com/google/uuid"
	"golang.org/x/image/draw"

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
	// 缩略图长边上限。首页 Hero 卡片最大约 500px 宽，800 覆盖 2x 屏且体积很小。
	imageThumbEdge = 800
	// WebP 有损质量：q80 在照片上与 q90 肉眼无差，体积只有其一半。
	imageWebpQuality = 80
	imageWebpMethod  = 4
	// 解码前的尺寸/像素上限，防止超大图片在解码时耗尽内存。
	imageMaxDimension = 12000
	imageMaxPixels    = 50_000_000
	// GIF 帧数与累计像素上限，防止超多帧动图放大内存。
	gifMaxFrames      = 500
	gifMaxTotalPixels = 80_000_000
)

// SaveUploadedImage 保存上传的图片。
// 除 GIF（转码会丢动画）外，一律等比缩到长边 1600 后编码为 WebP 落盘，
// 原图另存到 uploads/origin/<分类>/YYYY/MM 留底，不影响相册扫描目录。
// withThumb 为 true 时额外生成 <name>_thumb.webp（长边 800），供列表/Hero 使用。
func SaveUploadedImage(file *multipart.FileHeader, dir string, maxBytes int64, withThumb bool) (string, error) {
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

	data, err := readLimited(src, maxBytes)
	if err != nil {
		return "", err
	}

	// GIF 保持原样：转成静态 WebP 会把动图变成一张图
	if ext == ".gif" {
		// 只看扩展名挡不住伪装文件：校验 GIF 头、可解码、尺寸与帧数上限
		if err := validateGIF(data); err != nil {
			return "", errors.New("图片文件无效")
		}
		return saveBytes(data, target, name+ext)
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !validImageDimensions(cfg.Width, cfg.Height) {
		return "", errors.New("图片文件无效或已损坏")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		// 解不开说明文件损坏或根本不是图片，不能把任意字节写进公开的 uploads 目录
		return "", errors.New("图片文件无效或已损坏")
	}

	// 原图留底放 uploads/origin 下，与相册扫描的 uploads/article 隔离
	origin := filepath.Join(filepath.Dir(dir), "origin", filepath.Base(dir), filepath.FromSlash(sub))
	if err := os.MkdirAll(origin, 0o755); err != nil {
		return "", err
	}
	originPath := filepath.Join(origin, name+ext)
	if err := os.WriteFile(originPath, data, 0o644); err != nil {
		return "", err
	}

	url, err := encodeWebp(resizeLongEdge(img, imageMaxEdge), target, name+".webp")
	if err != nil {
		// 编码失败退回原图，保证图能传上去
		url, err = saveBytes(data, target, name+ext)
		if err != nil {
			_ = os.Remove(originPath)
			return "", err
		}
	}
	// 缩略图失败不影响主图：前端 thumbURL 会落到不存在的路径，
	// 由模板的 onerror 兜底，这里只记日志不阻断上传。
	if withThumb {
		if _, terr := encodeWebp(resizeLongEdge(img, imageThumbEdge), target, name+"_thumb.webp"); terr != nil {
			log.Printf("[upload] 缩略图生成失败 %s: %v", name, terr)
		}
	}
	return url, nil
}

// readLimited 读取至多 maxBytes 字节；超过上限直接报错（多读 1 字节用于判断超限）。
func readLimited(src io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(src, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("文件过大")
	}
	return data, nil
}

func validImageDimensions(w, h int) bool {
	if w <= 0 || h <= 0 || w > imageMaxDimension || h > imageMaxDimension {
		return false
	}
	return int64(w)*int64(h) <= imageMaxPixels
}

func validateGIF(data []byte) error {
	if !bytes.HasPrefix(data, []byte("GIF87a")) && !bytes.HasPrefix(data, []byte("GIF89a")) {
		return errors.New("invalid gif header")
	}
	cfg, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil || !validImageDimensions(cfg.Width, cfg.Height) {
		return errors.New("invalid gif")
	}
	img, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil || len(img.Image) == 0 || len(img.Image) > gifMaxFrames {
		return errors.New("invalid gif")
	}
	var total int64
	for _, frame := range img.Image {
		b := frame.Bounds()
		total += int64(b.Dx()) * int64(b.Dy())
		if total > gifMaxTotalPixels {
			return errors.New("gif too large")
		}
	}
	return nil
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

func saveBytes(data []byte, dir, name string) (string, error) {
	dst := filepath.Join(dir, name)
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		_ = os.Remove(dst)
		return "", err
	}
	return "/" + filepath.ToSlash(dst), nil
}

func EnsureDir(p string) error {
	return os.MkdirAll(p, 0o755)
}
