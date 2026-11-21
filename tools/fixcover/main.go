// 一次性工具：把数据库里指向已转 WebP 的封面路径批量更新。
// 用法：go run ./tools/fixcover -dir uploads/cover -dry
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Config struct {
	Database struct {
		Driver   string `yaml:"driver"`
		Host     string `yaml:"host"`
		Port     string `yaml:"port"`
		Name     string `yaml:"name"`
		User     string `yaml:"user"`
		Password string `yaml:"password"`
	} `yaml:"database"`
}

type Article struct {
	ID    uint
	Cover string
}

func (Article) TableName() string { return "articles" }

func main() {
	cfgPath := flag.String("config", "config.yaml", "配置文件")
	dry := flag.Bool("dry", false, "只统计不写入")
	flag.Parse()

	raw, err := os.ReadFile(*cfgPath)
	if err != nil {
		fmt.Println("读配置失败:", err)
		os.Exit(1)
	}
	var c Config
	if err := yaml.Unmarshal(raw, &c); err != nil {
		fmt.Println("解析配置失败:", err)
		os.Exit(1)
	}

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local",
		c.Database.User, c.Database.Password, c.Database.Host, c.Database.Port, c.Database.Name)
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		fmt.Println("连接数据库失败:", err)
		os.Exit(1)
	}

	var arts []Article
	if err := db.Find(&arts).Error; err != nil {
		fmt.Println("查询失败:", err)
		os.Exit(1)
	}

	updated := 0
	for _, a := range arts {
		if a.Cover == "" || !strings.HasPrefix(a.Cover, "/uploads/") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(a.Cover))
		if ext == ".webp" {
			continue
		}
		newPath := strings.TrimSuffix(a.Cover, filepath.Ext(a.Cover)) + ".webp"
		// 磁盘上确实存在才改，避免把没转成功的图指向空路径
		if _, err := os.Stat(strings.TrimPrefix(newPath, "/")); err != nil {
			fmt.Printf("  [跳过] 文件不存在: %s\n", newPath)
			continue
		}
		fmt.Printf("  id=%-4d %s -> %s\n", a.ID, a.Cover, newPath)
		updated++
		if !*dry {
			if err := db.Model(&Article{}).Where("id = ?", a.ID).Update("cover", newPath).Error; err != nil {
				fmt.Printf("  [失败] 更新 id=%d: %v\n", a.ID, err)
			}
		}
	}

	// 站点默认封面
	var site struct {
		ID           uint
		DefaultCover string
	}
	db.Table("site_settings").Select("id, default_cover").Scan(&site)
	if site.DefaultCover != "" && strings.HasPrefix(site.DefaultCover, "/uploads/") && filepath.Ext(site.DefaultCover) != ".webp" {
		newPath := strings.TrimSuffix(site.DefaultCover, filepath.Ext(site.DefaultCover)) + ".webp"
		if _, err := os.Stat(strings.TrimPrefix(newPath, "/")); err == nil {
			fmt.Printf("  [默认封面] %s -> %s\n", site.DefaultCover, newPath)
			updated++
			if !*dry {
				db.Table("site_settings").Where("id = ?", site.ID).Update("default_cover", newPath)
			}
		}
	}

	fmt.Printf("\n共更新 %d 条\n", updated)
	if *dry {
		fmt.Println("（dry-run，未写入）")
	}
}
