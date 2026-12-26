package service

import (
	"log"
	"sync"
	"time"

	"fool_blog_go/internal/model"

	"gorm.io/gorm"
)

// 经验奖励额度。集中在这里便于调整，不要再散落到各个 handler 里写魔法数字。
const (
	ExpLogin            = 3  // 每日登录
	ExpRegister         = 10 // 注册
	ExpPublish          = 30 // 发布文章
	ExpReadArticle      = 5  // 阅读一篇文章
	ExpComment          = 5  // 发表评论
	ExpCommentGot       = 10 // 自己的评论被回复
	ExpGuestbook        = 3  // 留言
	ExpLikeGiven        = 5  // 点赞别人的文章（发给作者）
	ExpAuthorReply      = 3  // 作者回复评论（鼓励作者回评）
	ExpCommentLiked     = 3  // 自己的评论被点赞（好评论也值得奖）
	ExpShare            = 10 // 分享文章
	ExpFavorited        = 8  // 收藏文章（发给收藏者）
	ExpFavoriteReceived = 8  // 文章被收藏（发给作者）
	ExpProfileEdit      = 5  // 完善资料（昵称/简介各一次）
	ExpCheckinBase      = 8  // 签到基础值（连续天数 × 2 + 8，上限 20）
	ExpCheckinMax       = 20 // 签到封顶

	// 文章获得标记时奖励作者
	ExpArticleRecommended = 30 // 被推荐
	ExpArticlePinned      = 20 // 被置顶
	ExpArticleHot         = 50 // 进入近 7 天热门榜
)

// 每日经验上限
const (
	DailyReadLimit             = 10 // 每日阅读经验最多 10 篇
	DailyCommentLimit          = 20 // 每日评论经验最多 20 条
	DailyLikeGivenLimit        = 5  // 每日前 5 次点赞给作者经验
	DailyFavoriteLimit         = 3  // 每日收藏经验最多 3 次（收藏者）
	DailyFavoriteReceivedLimit = 3  // 每日被收藏给作者经验最多 3 次
	DailyAuthorReplyLimit      = 5  // 每日作者回复评论给经验最多 5 条
	DailyCommentLikedLimit     = 5  // 每日评论被点赞给经验最多 5 次
	DailyShareLimit            = 5  // 每日分享者最多拿 5 次经验
	DailyShareReceivedLimit    = 10 // 每日文章被分享，作者最多拿 10 次经验
	HotExpDedupeDays           = 7  // 同一篇文章热门奖励的去重周期
)

// GrantExpChecked 给用户增加经验值、自动升级并记录经验日志。
// 所有写操作在同一事务内完成，失败会回滚并返回错误。
func GrantExpChecked(db *gorm.DB, userID uint, amount int, source string, articleID ...uint) error {
	if amount <= 0 {
		return nil
	}
	aid := uint(0)
	if len(articleID) > 0 {
		aid = articleID[0]
	}
	// 原来是「读出来 → 内存加 → 写回」，并发时后写覆盖先写会丢经验。
	// 改成一条 SQL 原子自增 exp，再在事务里按新值算等级。
	var leveledUp bool
	var username string
	var newLevel, newExp int
	err := db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.User{}).Where("id = ?", userID).
			UpdateColumn("exp", gorm.Expr("exp + ?", amount))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		var u model.User
		if err := tx.Select("id", "username", "exp", "level").First(&u, userID).Error; err != nil {
			return err
		}
		newLevel = model.CalcLevel(u.Exp)
		if newLevel > u.Level {
			if err := tx.Model(&model.User{}).Where("id = ?", userID).
				UpdateColumn("level", newLevel).Error; err != nil {
				return err
			}
			leveledUp = true
			username = u.Username
			newExp = u.Exp
		}
		return tx.Create(&model.ExpLog{
			UserID:    userID,
			Amount:    amount,
			Source:    source,
			ArticleID: aid,
			CreatedAt: time.Now(),
		}).Error
	})
	if err != nil {
		return err
	}
	if leveledUp {
		log.Printf("[Level] 用户 %s 升级到 Lv.%d (exp=%d)", username, newLevel, newExp)
	}
	return nil
}

// GrantExp 给用户增加经验值，并自动升级。
// 保留无返回值签名供非关键路径调用；写入失败只记录日志。
func GrantExp(db *gorm.DB, userID uint, amount int, source string, articleID ...uint) {
	if err := GrantExpChecked(db, userID, amount, source, articleID...); err != nil {
		log.Printf("[Level] 经验写入失败 user=%d amount=%d source=%s: %v", userID, amount, source, err)
	}
}

// expKeyLocks 按业务键串行化经验发放判断（进程内互斥）。
var expKeyLocks sync.Map // key -> *sync.Mutex

// WithExpKeyLock 在同一进程内串行执行同一业务键（如「用户+日期」）的判断与发放，
// 避免并发请求在 ExpLog 落库前同时通过「今天是否已发」的 Count 检查而重复发经验。
func WithExpKeyLock(key string, fn func()) {
	mu, _ := expKeyLocks.LoadOrStore(key, &sync.Mutex{})
	m := mu.(*sync.Mutex)
	m.Lock()
	defer m.Unlock()
	fn()
}

// GetLevelTitle 获取等级称号
func GetLevelTitle(db *gorm.DB, level int) string {
	var lc model.LevelConfig
	if err := db.Where("level = ?", level).First(&lc).Error; err != nil {
		// fallback
		switch level {
		case 1:
			return "初来乍到"
		case 2:
			return "略有小成"
		case 3:
			return "渐入佳境"
		case 4:
			return "炉火纯青"
		case 5:
			return "登峰造极"
		case 6:
			return "一代宗师"
		default:
			return "初来乍到"
		}
	}
	return lc.Title
}

// GetAllLevelTitles 获取所有等级称号配置
func GetAllLevelTitles(db *gorm.DB) []model.LevelConfig {
	var configs []model.LevelConfig
	db.Order("level ASC").Find(&configs)
	return configs
}
