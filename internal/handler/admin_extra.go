package handler

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
)

// ---------- 相册管理 ----------

// adminAlbumItem 后台相册列表的一行
type adminAlbumItem struct {
	RelPath string // 相对 ArticleDir 的路径，删除/改名的唯一标识
	Src     string // 原图 URL
	Thumb   string // 缩略图 URL
	Name    string
	Size    int64
	ModTime time.Time
}

// AdminAlbum 相册管理页：列出 uploads/article 下所有图片。
// 注意：相册是「扫描文件系统」而非数据库表，这里的删除操作会直接删文件。
func (h *Handler) AdminAlbum() gin.HandlerFunc {
	dir := h.Cfg.Upload.ArticleDir
	return func(c *gin.Context) {
		var items []adminAlbumItem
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
			info, ierr := d.Info()
			var size int64
			var mt time.Time
			if ierr == nil {
				size = info.Size()
				mt = info.ModTime()
			}
			items = append(items, adminAlbumItem{
				RelPath: rel,
				Src:     "/" + filepath.ToSlash(filepath.Join(dir, rel)),
				Thumb:   "/album_thumb/" + albumThumbKey(rel),
				Name:    d.Name(),
				Size:    size,
				ModTime: mt,
			})
			return nil
		})

		// 按修改时间倒序（最新在前）
		sort.Slice(items, func(i, j int) bool {
			return items[i].ModTime.After(items[j].ModTime)
		})

		var totalSize int64
		for _, it := range items {
			totalSize += it.Size
		}

		c.HTML(http.StatusOK, "admin_album", h.adminView(c, gin.H{
			"Title":     "相册管理",
			"Items":     items,
			"Total":     len(items),
			"TotalSize": totalSize,
		}))
	}
}

// AdminAlbumDelete 删除相册图片（直接删文件，不可撤销）
func (h *Handler) AdminAlbumDelete() gin.HandlerFunc {
	dir := h.Cfg.Upload.ArticleDir
	return func(c *gin.Context) {
		rel := c.PostForm("path")
		if rel == "" {
			c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "缺少文件路径"})
			return
		}
		clean := filepath.Clean(filepath.FromSlash(rel))
		// 防路径穿越：清理后不能以 .. 开头，也不能是绝对路径
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "非法路径"})
			return
		}
		target := filepath.Join(dir, clean)
		// 再确认目标确实在 dir 内
		absDir, _ := filepath.Abs(dir)
		absTarget, _ := filepath.Abs(target)
		if !strings.HasPrefix(absTarget, absDir+string(os.PathSeparator)) {
			c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "非法路径"})
			return
		}
		if _, err := os.Stat(target); err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "文件不存在"})
			return
		}
		if err := os.Remove(target); err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 1, "msg": "删除失败: " + err.Error()})
			return
		}
		// 顺便删掉对应缩略图缓存
		thumb := filepath.Join(albumThumbRoot(dir), albumThumbKey(rel)+".jpg")
		_ = os.Remove(thumb)

		h.logOp(c, "album", "delete", "image", rel, "删除相册图片 "+rel)
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "已删除"})
	}
}

// ---------- 系统信息 ----------

type dirUsage struct {
	Name  string
	Path  string
	Size  int64
	Count int
}

// AdminSystem 系统信息页：磁盘占用、运行状态
func (h *Handler) AdminSystem() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 统计各上传目录体积
		dirs := []struct{ name, path string }{
			{"文章图片", h.Cfg.Upload.ArticleDir},
			{"封面图", h.Cfg.Upload.CoverDir},
			{"头像", h.Cfg.Upload.AvatarDir},
			{"原图留底", filepath.Join(filepath.Dir(h.Cfg.Upload.ArticleDir), "origin")},
		}
		var usage []dirUsage
		var grandTotal int64
		for _, d := range dirs {
			u := dirUsage{Name: d.name, Path: d.path}
			_ = filepath.WalkDir(d.path, func(p string, e os.DirEntry, err error) error {
				if err != nil || e.IsDir() {
					return nil
				}
				if info, ierr := e.Info(); ierr == nil {
					u.Size += info.Size()
					u.Count++
				}
				return nil
			})
			grandTotal += u.Size
			usage = append(usage, u)
		}

		// 磁盘剩余空间
		var diskFree, diskTotal uint64
		if df, dt, err := diskUsage("."); err == nil {
			diskFree, diskTotal = df, dt
		}

		// 数据库统计
		var articleCount, commentCount, userCount, tagCount int64
		h.DB.Model(&model.Article{}).Count(&articleCount)
		h.DB.Model(&model.Comment{}).Count(&commentCount)
		h.DB.Model(&model.User{}).Count(&userCount)
		h.DB.Model(&model.Tag{}).Count(&tagCount)

		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)

		c.HTML(http.StatusOK, "admin_system", h.adminView(c, gin.H{
			"Title":        "系统信息",
			"Usage":        usage,
			"GrandTotal":   grandTotal,
			"DiskFree":     diskFree,
			"DiskTotal":    diskTotal,
			"GoVersion":    runtime.Version(),
			"NumCPU":       runtime.NumCPU(),
			"Goroutines":   runtime.NumGoroutine(),
			"MemAlloc":     ms.Alloc,
			"MemSys":       ms.Sys,
			"Uptime":       time.Since(startTime),
			"ArticleCount": articleCount,
			"CommentCount": commentCount,
			"UserCount":    userCount,
			"TagCount":     tagCount,
		}))
	}
}

// ---------- 数据统计 ----------

// AdminStats 数据统计页
func (h *Handler) AdminStats() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 近 30 天访客
		// 注意：visitor_stats 每天只有一行，访客数存在 today_count 字段里，
		// 不能用 Count() 数行数（那样每天只会得到 0 或 1）。
		type dayCount struct {
			Date  string
			Count int64
		}
		// 30 天趋势：原来每天一条 SQL（固定 30 次往返），合并成一次范围查询
		startDate := time.Now().AddDate(0, 0, -29).Format("2006-01-02")
		var vrows []struct {
			Date       string
			TodayCount int64
		}
		h.DB.Table("visitor_stats").Select("date, today_count").
			Where("date >= ?", startDate).Scan(&vrows)
		byDate := make(map[string]int64, len(vrows))
		for _, r := range vrows {
			byDate[r.Date] = r.TodayCount
		}
		var visitorTrend []dayCount
		for i := 29; i >= 0; i-- {
			d := time.Now().AddDate(0, 0, -i).Format("2006-01-02")
			visitorTrend = append(visitorTrend, dayCount{Date: d, Count: byDate[d]})
		}

		// 文章阅读排行 Top 10
		var topArticles []model.Article
		h.DB.Select("id, title, slug, view_count, like_count, comment_count").
			Where("status = ?", model.ArticleStatusPublished).
			Order("view_count DESC").Limit(10).Find(&topArticles)

		// 标签使用分布
		type tagStat struct {
			Name  string
			Count int64
		}
		var tagStats []tagStat
		h.DB.Raw(`SELECT tags.name, COUNT(article_tags.article_id) as count
			FROM tags LEFT JOIN article_tags ON tags.id = article_tags.tag_id
			GROUP BY tags.id ORDER BY count DESC LIMIT 15`).Scan(&tagStats)

		// 汇总
		var totalViews, totalLikes, totalComments int64
		h.DB.Model(&model.Article{}).Select("COALESCE(SUM(view_count),0)").Scan(&totalViews)
		h.DB.Model(&model.Article{}).Select("COALESCE(SUM(like_count),0)").Scan(&totalLikes)
		h.DB.Model(&model.Comment{}).Count(&totalComments)

		c.HTML(http.StatusOK, "admin_stats", h.adminView(c, gin.H{
			"Title":         "数据统计",
			"VisitorTrend":  visitorTrend,
			"TopArticles":   topArticles,
			"TagStats":      tagStats,
			"TotalViews":    totalViews,
			"TotalLikes":    totalLikes,
			"TotalComments": totalComments,
		}))
	}
}

// ---------- 访客日志 ----------

// AdminVisitors 访客日志页：展示 visitor_logs 表（每日 IP 去重记录）
func (h *Handler) AdminVisitors() gin.HandlerFunc {
	return func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		if page < 1 {
			page = 1
		}
		date := strings.TrimSpace(c.Query("date"))
		ip := strings.TrimSpace(c.Query("ip"))
		const pageSize = 50

		q := h.DB.Model(&model.VisitorLog{})
		if date != "" {
			q = q.Where("date = ?", date)
		}
		if ip != "" {
			q = q.Where("ip LIKE ?", "%"+ip+"%")
		}

		var total int64
		q.Count(&total)
		page = clampPage(page, total, pageSize)

		var logs []model.VisitorLog
		q.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&logs)

		// 每日独立访客数（近 14 天，用于顶部小图）
		// 原来循环里每天一次 COUNT，固定 14 次往返；合并成一次 GROUP BY。
		type dayCount struct {
			Date  string
			Count int64
		}
		start := time.Now().AddDate(0, 0, -13).Format("2006-01-02")
		var rows []dayCount
		h.DB.Model(&model.VisitorLog{}).
			Select("date, COUNT(*) AS count").
			Where("date >= ?", start).
			Group("date").
			Find(&rows)
		byDate := make(map[string]int64, len(rows))
		for _, r := range rows {
			byDate[r.Date] = r.Count
		}
		var trend []dayCount
		for i := 13; i >= 0; i-- {
			d := time.Now().AddDate(0, 0, -i).Format("2006-01-02")
			trend = append(trend, dayCount{Date: d, Count: byDate[d]})
		}

		// 总独立访客（所有历史 IP 去重）
		var uniqIPs int64
		h.DB.Model(&model.VisitorLog{}).Distinct("ip").Count(&uniqIPs)

		// 今日访客
		var todayCount int64
		h.DB.Model(&model.VisitorLog{}).
			Where("date = ?", time.Now().Format("2006-01-02")).
			Count(&todayCount)

		c.HTML(http.StatusOK, "admin_visitors", h.adminView(c, gin.H{
			"Title":      "访客日志",
			"Logs":       logs,
			"Total":      total,
			"Page":       page,
			"PageSize":   pageSize,
			"HasNext":    int64(page*pageSize) < total,
			"HasPrev":    page > 1,
			"Date":       date,
			"IP":         ip,
			"Trend":      trend,
			"UniqIPs":    uniqIPs,
			"TodayCount": todayCount,
		}))
	}
}

// ---------- 系统监控 ----------

// AdminMonitor 系统监控页
func (h *Handler) AdminMonitor() gin.HandlerFunc {
	return func(c *gin.Context) {
		sys := readSystemMetrics()
		req := middleware.SnapshotMetrics()

		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)

		var diskFree, diskTotal uint64
		if df, dt, err := diskUsage("."); err == nil {
			diskFree, diskTotal = df, dt
		}

		c.HTML(http.StatusOK, "admin_monitor", h.adminView(c, gin.H{
			"Title":         "系统监控",
			"CPUCount":      sys.CPUCount,
			"LoadAvg1":      fmt.Sprintf("%.2f", sys.LoadAvg1),
			"LoadAvg5":      fmt.Sprintf("%.2f", sys.LoadAvg5),
			"LoadAvg15":     fmt.Sprintf("%.2f", sys.LoadAvg15),
			"LoadPercent":   loadPercent(sys),
			"MemTotal":      sys.MemTotal,
			"MemUsed":       sys.MemUsed,
			"MemPercent":    percentU(sys.MemUsed, sys.MemTotal),
			"MemGoAlloc":    ms.Alloc,
			"MemGoSys":      ms.Sys,
			"DiskFree":      diskFree,
			"DiskTotal":     diskTotal,
			"DiskPercent":   percentU(diskTotal-diskFree, diskTotal),
			"Uptime":        time.Since(startTime).String(),
			"Goroutines":    runtime.NumGoroutine(),
			"GoVersion":     runtime.Version(),
			"TotalRequests": req.TotalRequests,
			"ActiveReq":     req.ActiveRequests,
			"Req4xx":        req.Requests4xx,
			"Req5xx":        req.Requests5xx,
			"AvgDurationMs": fmt.Sprintf("%.1f", req.AvgDurationMs),
			"GCCount":       ms.NumGC,
			"Services":      h.checkServices(),
		}))
	}
}

// loadPercent 把 1 分钟负载换算成「占 CPU 核数的百分比」。
func loadPercent(s systemMetrics) int {
	if s.CPUCount <= 0 {
		return 0
	}
	p := int(s.LoadAvg1 / float64(s.CPUCount) * 100)
	if p > 100 {
		p = 100
	}
	return p
}

// percentU 算 a 占 b 的百分比（uint64 版）。
func percentU(a, b uint64) int {
	if b == 0 {
		return 0
	}
	p := int(float64(a) / float64(b) * 100)
	if p > 100 {
		p = 100
	}
	return p
}

// ---------- 服务健康检查 ----------

type serviceHealth struct {
	Name      string
	Status    string // ok / warn / down
	Detail    string
	LatencyMs string
}

// checkServices 检查关键依赖的可用性与延迟。
func (h *Handler) checkServices() []serviceHealth {
	var out []serviceHealth

	// MySQL：执行一次 SELECT 1 测往返延迟
	start := time.Now()
	sqlDB, err := h.DB.DB()
	if err == nil {
		if perr := sqlDB.Ping(); perr == nil {
			lat := time.Since(start).Milliseconds()
			st, det := "ok", "连接正常"
			if lat > 300 {
				st, det = "warn", "响应偏慢"
			}
			out = append(out, serviceHealth{
				Name: "MySQL", Status: st,
				Detail: det, LatencyMs: fmt.Sprintf("%d ms", lat),
			})
		} else {
			out = append(out, serviceHealth{Name: "MySQL", Status: "down", Detail: perr.Error()})
		}
		// 连接池状态
		stats := sqlDB.Stats()
		// 只显示当前快照，不显示 WaitCount/WaitDuration。
		// 那两个是「进程启动至今的累计值」，放这里会让管理员误以为现在有大量请求排队
		// （曾出现「累计排队 52615 次」被误读成当前故障）。
		// 池压力看「使用中 / 上限」的比例就够了。
		poolStatus := "ok"
		if stats.MaxOpenConnections > 0 {
			usage := float64(stats.InUse) / float64(stats.MaxOpenConnections)
			if usage > 0.8 {
				poolStatus = "warn"
			}
		}
		out = append(out, serviceHealth{
			Name:   "连接池",
			Status: poolStatus,
			Detail: fmt.Sprintf("打开 %d / 空闲 %d / 使用中 %d / 上限 %d",
				stats.OpenConnections, stats.Idle, stats.InUse, stats.MaxOpenConnections),
		})
	} else {
		out = append(out, serviceHealth{Name: "MySQL", Status: "down", Detail: err.Error()})
	}

	// 磁盘写入（上传目录可写）
	if f, err := os.CreateTemp(h.Cfg.Upload.ArticleDir, ".health-*"); err == nil {
		f.Close()
		os.Remove(f.Name())
		out = append(out, serviceHealth{Name: "上传目录", Status: "ok", Detail: "可写"})
	} else {
		out = append(out, serviceHealth{Name: "上传目录", Status: "down", Detail: err.Error()})
	}

	// 内存压力
	sys := readSystemMetrics()
	if sys.MemTotal > 0 {
		usedPct := percentU(sys.MemUsed, sys.MemTotal)
		st := "ok"
		if usedPct >= 90 {
			st = "down"
		} else if usedPct >= 75 {
			st = "warn"
		}
		out = append(out, serviceHealth{
			Name: "内存压力", Status: st,
			Detail: fmt.Sprintf("已用 %d%%", usedPct),
		})
	}

	// 磁盘空间
	if free, total, err := diskUsage("."); err == nil && total > 0 {
		freePct := int(float64(free) / float64(total) * 100)
		st := "ok"
		if freePct <= 5 {
			st = "down"
		} else if freePct <= 15 {
			st = "warn"
		}
		out = append(out, serviceHealth{
			Name: "磁盘空间", Status: st,
			Detail: fmt.Sprintf("剩余 %d%%（%s）", freePct, fmtSize(free)),
		})
	}

	return out
}

func fmtSize(v uint64) string {
	n := float64(v)
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %s", n, units[i])
}

// ---------- 用户详情 ----------

// AdminUserDetail 用户详情页：基础资料 + 发表的文章 + 评论记录
func (h *Handler) AdminUserDetail() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		var u model.User
		if err := h.DB.First(&u, id).Error; err != nil {
			c.String(http.StatusNotFound, "用户不存在")
			return
		}

		// 该用户的文章（含草稿）
		var articles []model.Article
		h.DB.Select("id", "title", "status", "view_count", "created_at").
			Where("author_id = ?", u.ID).Order("created_at DESC").Limit(20).Find(&articles)
		var articleCount int64
		h.DB.Model(&model.Article{}).Where("author_id = ?", u.ID).Count(&articleCount)

		// 该用户的评论
		var comments []model.Comment
		h.DB.Preload("Article").Where("user_id = ?", u.ID).
			Order("created_at DESC").Limit(20).Find(&comments)
		var commentCount int64
		h.DB.Model(&model.Comment{}).Where("user_id = ?", u.ID).Count(&commentCount)

		// 统计数据
		var favCount, likeCount, readCount int64
		h.DB.Model(&model.Favorite{}).Where("user_id = ?", u.ID).Count(&favCount)
		h.DB.Model(&model.ArticleLike{}).Where("user_id = ?", u.ID).Count(&likeCount)
		h.DB.Model(&model.ReadRecord{}).Where("user_id = ?", u.ID).Count(&readCount)

		c.HTML(http.StatusOK, "admin_user_detail", h.adminView(c, gin.H{
			"Title":        "用户详情 · " + u.Nickname,
			"U":            u,
			"Articles":     articles,
			"Comments":     comments,
			"ArticleCount": articleCount,
			"CommentCount": commentCount,
			"FavCount":     favCount,
			"LikeCount":    likeCount,
			"ReadCount":    readCount,
		}))
	}
}
