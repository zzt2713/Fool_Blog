// 一次性工具：把 uploads/cover 下的大图批量压缩转 WebP，并生成缩略图。
// 用法：go run ./tools/imgopt -dir uploads/cover -max 1600 -q 80 -thumb 800
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/gen2brain/webp"
	"golang.org/x/image/draw"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

func main() {
	dir := flag.String("dir", "uploads/cover", "待处理目录")
	maxEdge := flag.Int("max", 1600, "长边最大像素")
	quality := flag.Int("q", 80, "WebP 质量")
	thumbEdge := flag.Int("thumb", 0, "同时生成缩略图的长边像素（0=不生成）")
	thumbOnly := flag.Bool("thumbonly", false, "只补缩略图，不动原图（跳过已有 _thumb 的）")
	dry := flag.Bool("dry", false, "只统计不写入")
	flag.Parse()

	var totalBefore, totalAfter int64
	var converted, skipped, failed int

	err := filepath.Walk(*dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
			return nil
		}
		before := info.Size()

		// 缩略图文件本身不处理
		if strings.Contains(filepath.Base(path), "_thumb") {
			return nil
		}

		// thumbonly 模式：只补缺失的缩略图，原图一概不动
		if *thumbOnly {
			if *thumbEdge <= 0 {
				return nil
			}
			thumbPath := strings.TrimSuffix(path, ext) + "_thumb.webp"
			if _, err := os.Stat(thumbPath); err == nil {
				skipped++
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				failed++
				return nil
			}
			img, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				fmt.Printf("  [跳过] 无法解码: %s\n", path)
				failed++
				return nil
			}
			var tbuf bytes.Buffer
			if err := webp.Encode(&tbuf, resizeLongEdge(img, *thumbEdge), webp.Options{Quality: *quality, Method: 4}); err != nil {
				fmt.Printf("  [失败] 缩略图编码: %s (%v)\n", path, err)
				failed++
				return nil
			}
			fmt.Printf("  [补缩略图] %-52s -> %6.1fKB\n", filepath.Base(path), float64(tbuf.Len())/1024)
			converted++
			if *dry {
				return nil
			}
			if err := os.WriteFile(thumbPath, tbuf.Bytes(), 0o644); err != nil {
				fmt.Printf("  [失败] 写入: %s (%v)\n", thumbPath, err)
				failed++
			}
			return nil
		}

		// 已经足够小的跳过
		if before < 150*1024 && ext == ".webp" {
			skipped++
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			failed++
			return nil
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			fmt.Printf("  [跳过] 无法解码: %s\n", path)
			failed++
			return nil
		}

		img = resizeLongEdge(img, *maxEdge)

		var buf bytes.Buffer
		if err := webp.Encode(&buf, img, webp.Options{Quality: *quality, Method: 4}); err != nil {
			fmt.Printf("  [失败] 编码: %s (%v)\n", path, err)
			failed++
			return nil
		}
		after := int64(buf.Len())

		// 压缩后反而变大 → 保持原样
		if after >= before {
			skipped++
			totalBefore += before
			totalAfter += before
			return nil
		}

		newPath := strings.TrimSuffix(path, ext) + ".webp"
		totalBefore += before
		totalAfter += after
		converted++
		fmt.Printf("  %-58s %8.1fKB -> %7.1fKB  (%d%%)\n",
			filepath.Base(path), float64(before)/1024, float64(after)/1024,
			int(float64(after)/float64(before)*100))

		if *dry {
			return nil
		}
		if err := os.WriteFile(newPath, buf.Bytes(), 0o644); err != nil {
			fmt.Printf("  [失败] 写入: %s\n", newPath)
			failed++
			return nil
		}
		// 原文件不是 webp 且转换成功 → 删除原图（同目录同名 .webp 已存在）
		if newPath != path {
			if err := os.Remove(path); err != nil {
				fmt.Printf("  [警告] 删除原图失败: %s\n", path)
			}
		}

		// 生成缩略图：同名 + _thumb.webp
		if *thumbEdge > 0 {
			timg := resizeLongEdge(img, *thumbEdge)
			var tbuf bytes.Buffer
			if err := webp.Encode(&tbuf, timg, webp.Options{Quality: *quality, Method: 4}); err == nil {
				thumbPath := strings.TrimSuffix(newPath, ".webp") + "_thumb.webp"
				if err := os.WriteFile(thumbPath, tbuf.Bytes(), 0o644); err != nil {
					fmt.Printf("  [警告] 缩略图写入失败: %s\n", thumbPath)
				}
			}
		}
		return nil
	})
	if err != nil {
		fmt.Println("遍历失败:", err)
		os.Exit(1)
	}

	fmt.Printf("\n转换 %d 张, 跳过 %d, 失败 %d\n", converted, skipped, failed)
	fmt.Printf("体积 %.2fMB -> %.2fMB (节省 %.0f%%)\n",
		float64(totalBefore)/1024/1024, float64(totalAfter)/1024/1024,
		(1-float64(totalAfter)/float64(totalBefore))*100)
	if *dry {
		fmt.Println("（dry-run，未写入任何文件）")
	}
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
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}
