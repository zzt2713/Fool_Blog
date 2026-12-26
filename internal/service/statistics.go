package service

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"fool_blog_go/internal/model"
)

type DashboardStats struct {
	ArticleCount  int64
	UserCount     int64
	CommentCount  int64
	TagCount      int64
	TotalViews    int64
	TotalLikes    int64
	TodayArticles int64
	TodayComments int64
	TodayViews    int64
	TodayVisitors int64
	OnlineUsers   int64

	// 昨日同口径，用于趋势对比
	YesterdayArticles int64
	YesterdayComments int64
	YesterdayVisitors int64
	// 环比百分比（正数为增长），无昨日数据时为 0
	ArticleDelta int
	CommentDelta int
	VisitorDelta int
	// 是否有昨日数据（决定要不要显示对比）
	HasArticleDelta bool
	HasCommentDelta bool
	HasVisitorDelta bool
	RecentArticles  []model.Article
	RecentComments  []model.Comment
	SiteCreated     string
}

func GetDashboard(db *gorm.DB) (*DashboardStats, error) {
	s := &DashboardStats{}
	if err := db.Model(&model.Article{}).Count(&s.ArticleCount).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&model.User{}).Count(&s.UserCount).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&model.Comment{}).Count(&s.CommentCount).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&model.Tag{}).Count(&s.TagCount).Error; err != nil {
		return nil, err
	}

	var sumViews struct{ V int64 }
	if err := db.Raw("SELECT COALESCE(SUM(view_count),0) AS v FROM articles WHERE deleted_at IS NULL").Scan(&sumViews).Error; err != nil {
		return nil, err
	}
	s.TotalViews = sumViews.V

	var sumLikes struct{ V int64 }
	if err := db.Raw("SELECT COALESCE(SUM(like_count),0) AS v FROM articles WHERE deleted_at IS NULL").Scan(&sumLikes).Error; err != nil {
		return nil, err
	}
	s.TotalLikes = sumLikes.V

	// 在线用户（7天内登录过）
	weekAgo := time.Now().AddDate(0, 0, -7)
	if err := db.Model(&model.User{}).Where("last_login_at > ?", weekAgo).Count(&s.OnlineUsers).Error; err != nil {
		return nil, err
	}

	// 今日访客：直接数 visitor_logs 里今天的去重 IP 行数。
	// visitor_logs 的 (date, ip) 是唯一索引，所以行数就是当日独立访客数，
	// 比 visitor_stats.today_count 更可靠（后者依赖写入时序）。
	// 也不能用 OnlineUsers——那是「7 天内登录过的用户数」，含义完全不同。
	today := time.Now().Format("2006-01-02")
	if err := db.Model(&model.VisitorLog{}).Where("date = ?", today).Count(&s.TodayVisitors).Error; err != nil {
		return nil, err
	}
	if s.TodayVisitors == 0 {
		// 兜底：visitor_logs 没数据时退回 visitor_stats
		var vs model.VisitorStats
		if err := db.Where("date = ?", today).First(&vs).Error; err == nil {
			s.TodayVisitors = vs.TodayCount
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}

	// 今日新增：用 Go 算好的当天起止时间做区间查询。
	// 不用 DATE(created_at)=? —— MySQL 的 DATE() 走服务器时区，
	// 而 Go 侧是 Local，两者不一致时会把「今天」判断错。
	dayStart := time.Now().Truncate(24 * time.Hour)
	if loc := time.Local; loc != nil {
		n := time.Now()
		dayStart = time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	}
	dayEnd := dayStart.Add(24 * time.Hour)
	// 文章按「发布时间」算，草稿不计入「今日新增」
	if err := db.Model(&model.Article{}).
		Where("published_at >= ? AND published_at < ?", dayStart, dayEnd).
		Count(&s.TodayArticles).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&model.Comment{}).
		Where("created_at >= ? AND created_at < ?", dayStart, dayEnd).
		Count(&s.TodayComments).Error; err != nil {
		return nil, err
	}

	// 昨日同口径数据，用于「比昨天 +N%」的趋势对比
	yStart := dayStart.AddDate(0, 0, -1)
	if err := db.Model(&model.Article{}).
		Where("published_at >= ? AND published_at < ?", yStart, dayStart).
		Count(&s.YesterdayArticles).Error; err != nil {
		return nil, err
	}
	if err := db.Model(&model.Comment{}).
		Where("created_at >= ? AND created_at < ?", yStart, dayStart).
		Count(&s.YesterdayComments).Error; err != nil {
		return nil, err
	}
	yDate := yStart.Format("2006-01-02")
	if err := db.Model(&model.VisitorLog{}).Where("date = ?", yDate).Count(&s.YesterdayVisitors).Error; err != nil {
		return nil, err
	}

	// 环比：昨日有数据才计算，否则不显示对比（避免「比昨天 +100%」这种误导）
	delta := func(today, yesterday int64) (int, bool) {
		if yesterday == 0 {
			return 0, false
		}
		pct := int(float64(today-yesterday) / float64(yesterday) * 100)
		return pct, true
	}
	s.ArticleDelta, s.HasArticleDelta = delta(s.TodayArticles, s.YesterdayArticles)
	s.CommentDelta, s.HasCommentDelta = delta(s.TodayComments, s.YesterdayComments)
	s.VisitorDelta, s.HasVisitorDelta = delta(s.TodayVisitors, s.YesterdayVisitors)

	var site model.SiteSetting
	if err := db.First(&site).Error; err == nil {
		if site.SiteCreatedAt != nil {
			s.SiteCreated = site.SiteCreatedAt.Format("2006-01-02 15:04")
		} else if !site.CreatedAt.IsZero() {
			s.SiteCreated = site.CreatedAt.Format("2006-01-02 15:04")
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if s.SiteCreated == "" {
		s.SiteCreated = "-"
	}

	if err := db.Order("created_at DESC").Limit(5).Find(&s.RecentArticles).Error; err != nil {
		return nil, err
	}
	if err := db.Preload("User").Preload("Article").Order("created_at DESC").Limit(5).Find(&s.RecentComments).Error; err != nil {
		return nil, err
	}
	return s, nil
}

// WriteLog 写一条操作日志，失败不阻塞业务。
func WriteLog(db *gorm.DB, log *model.OperationLog) {
	_ = db.Create(log).Error
}
