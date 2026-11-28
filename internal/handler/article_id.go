package handler

import (
	"crypto/rand"
	"encoding/binary"
	"log"
	"strings"

	"gorm.io/gorm"

	"fool_blog_go/internal/model"
)

// 文章 ID 随机化
//
// 新文章的 ID 不再按 73、74、75… 顺序递增，改为随机分配，
// 访客从 URL /article/382719402 看不出站点一共发了多少篇。
//
// 约束：
//   - 范围 [1 亿, 9.99 亿]，上限低于 2^31-1（21.47 亿），
//     兼容任何用有符号 int32 解析 ID 的客户端
//   - 旧文章（1–76 等）保持不变
//   - 撞号就重试；连续失败则退回自增，保证文章一定发得出去
const (
	articleIDMin     = 100_000_000
	articleIDMax     = 999_999_999
	articleIDRetries = 8
)

func createArticleWithRandomID(db *gorm.DB, article *model.Article) error {
	for i := 0; i < articleIDRetries; i++ {
		id, err := randomArticleID(db)
		if err != nil {
			log.Printf("[article] 生成随机 ID 失败: %v", err)
			break
		}
		article.ID = id
		err = db.Create(article).Error
		if err == nil {
			return nil
		}
		if !isDuplicateKey(err) {
			return err
		}
		log.Printf("[article] 随机 ID %d 撞号，重试", id)
	}
	article.ID = 0
	log.Printf("[article] 随机 ID 连续失败，退回自增")
	return db.Create(article).Error
}

// randomArticleID 生成一个未被占用的 ID。
func randomArticleID(db *gorm.DB) (uint, error) {
	return pickFreeArticleID(func(id uint) (bool, error) {
		var count int64
		err := db.Unscoped().Model(&model.Article{}).
			Where("id = ?", id).Count(&count).Error
		return count > 0, err
	})
}

// pickFreeArticleID 反复抽随机 ID 直到 exists 返回 false。
// 抽出「是否被占用」这个依赖，方便单元测试不依赖数据库。
func pickFreeArticleID(exists func(uint) (bool, error)) (uint, error) {
	var b [8]byte
	span := uint64(articleIDMax-articleIDMin) + 1
	for i := 0; i < articleIDRetries; i++ {
		if _, err := rand.Read(b[:]); err != nil {
			return 0, err
		}
		id := uint(articleIDMin + uint64(binary.BigEndian.Uint64(b[:]))%span)

		taken, err := exists(id)
		if err != nil {
			return 0, err
		}
		if !taken {
			return id, nil
		}
	}
	return 0, errNoFreeID
}

var errNoFreeID = errStr("no free article id")

type errStr string

func (e errStr) Error() string { return string(e) }

// isDuplicateKey 粗略判断唯一键冲突（各驱动错误串不同，按关键字匹配）。
func isDuplicateKey(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "Duplicate entry") ||
		strings.Contains(s, "UNIQUE constraint failed") ||
		strings.Contains(s, "duplicate key")
}
