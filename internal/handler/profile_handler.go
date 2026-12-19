package handler

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
	"fool_blog_go/internal/util"
)

// ProfilePage 个人中心
func (h *Handler) ProfilePage() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		levelTitle := service.GetLevelTitle(h.DB, u.Level)
		nextExp := model.NextLevelExp(u.Level)
		var expPercent int
		if nextExp > 0 {
			prevExp := model.LevelThresholds[u.Level]
			need := nextExp - prevExp
			has := u.Exp - prevExp
			if need > 0 {
				expPercent = has * 100 / need
				if expPercent > 100 {
					expPercent = 100
				}
			} else {
				expPercent = 100
			}
		} else {
			expPercent = 100
		}
		var expLogs []model.ExpLog
		h.DB.Where("user_id = ?", u.ID).Order("created_at DESC").Limit(10).Find(&expLogs)

		// 判断今天是否已签到
		checkedInToday := false
		if u.LastCheckInAt != nil && u.LastCheckInAt.Format("2006-01-02") == time.Now().Format("2006-01-02") {
			checkedInToday = true
		}

		// 查询本月签到日期
		now := time.Now()
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		monthEnd := monthStart.AddDate(0, 1, 0)
		var checkinLogs []model.ExpLog
		h.DB.Select("created_at").
			Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?",
				u.ID, "checkin", monthStart, monthEnd).
			Find(&checkinLogs)
		checkinDates := make([]string, 0, len(checkinLogs))
		for _, l := range checkinLogs {
			checkinDates = append(checkinDates, l.CreatedAt.Format("2006-01-02"))
		}

		avatarFrames := listAvatarFrames()

		c.HTML(http.StatusOK, "profile", h.viewData(c, gin.H{
			"Title":          "个人中心",
			"Me":             u,
			"LevelTitle":     levelTitle,
			"NextLevelExp":   nextExp,
			"ExpPercent":     expPercent,
			"ExpLogs":        expLogs,
			"CheckedInToday": checkedInToday,
			"CheckInDates":   checkinDates,
			"AvatarFrames":   avatarFrames,
		}))
	}
}

// ProfileUpdate 更新昵称、邮箱、密码
func (h *Handler) ProfileUpdate() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.Redirect(http.StatusFound, "/login")
			return
		}
		nickname := strings.TrimSpace(c.PostForm("nickname"))
		email := strings.TrimSpace(c.PostForm("email"))
		bio := strings.TrimSpace(c.PostForm("bio"))
		oldPwd := c.PostForm("old_password")
		newPwd := c.PostForm("new_password")

		var msg, errMsg string
		updates := map[string]any{"updated_at": time.Now()}
		if nickname != "" {
			updates["nickname"] = nickname
		}
		updates["email"] = email
		updates["bio"] = bio
		if newPwd != "" {
			if len(newPwd) < 6 {
				errMsg = "新密码至少 6 位"
			} else if !util.CheckPassword(u.PasswordHash, oldPwd) {
				errMsg = "旧密码错误"
			} else {
				hash, err := util.HashPassword(newPwd)
				if err != nil {
					errMsg = "密码加密失败"
				} else {
					updates["password_hash"] = hash
				}
			}
		}
		if errMsg == "" {
			h.DB.Model(&model.User{}).Where("id = ?", u.ID).Updates(updates)
			middleware.InvalidateUserCache(u.ID)
		// 首次设置昵称奖励
		if nickname != "" && u.Nickname == "" {
			var cnt int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ?", u.ID, "profile_nickname").Count(&cnt)
			if cnt == 0 {
				service.GrantExp(h.DB, u.ID, service.ExpProfileEdit, "profile_nickname")
			}
		}
		// 首次填写简介奖励
		if bio != "" && u.Bio == "" {
			var cnt int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ?", u.ID, "profile_bio").Count(&cnt)
			if cnt == 0 {
				service.GrantExp(h.DB, u.ID, service.ExpProfileEdit, "profile_bio")
			}
		}
			msg = "保存成功"
		}
		h.DB.First(u, u.ID)
		levelTitle := service.GetLevelTitle(h.DB, u.Level)
		nextExp := model.NextLevelExp(u.Level)
		var expPercent int
		if nextExp > 0 {
			prevExp := model.LevelThresholds[u.Level]
			need := nextExp - prevExp
			has := u.Exp - prevExp
			if need > 0 {
				expPercent = has * 100 / need
				if expPercent > 100 {
					expPercent = 100
				}
			} else {
				expPercent = 100
			}
		} else {
			expPercent = 100
		}
		var expLogs []model.ExpLog
		h.DB.Where("user_id = ?", u.ID).Order("created_at DESC").Limit(10).Find(&expLogs)
		checkedInToday := false
		if u.LastCheckInAt != nil && u.LastCheckInAt.Format("2006-01-02") == time.Now().Format("2006-01-02") {
			checkedInToday = true
		}
		c.HTML(http.StatusOK, "profile", h.viewData(c, gin.H{
			"Title":          "个人中心",
			"Me":             u,
			"LevelTitle":     levelTitle,
			"NextLevelExp":   nextExp,
			"ExpPercent":     expPercent,
			"ExpLogs":        expLogs,
			"CheckedInToday": checkedInToday,
			"Message":        msg,
			"Error":          errMsg,
			"AvatarFrames":   listAvatarFrames(),
		}))
	}
}

// UploadAvatar 头像上传
func (h *Handler) UploadAvatar() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "未登录"})
			return
		}
		file, err := c.FormFile("file")
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 400, "msg": "缺少 file"})
			return
		}
		max := int64(h.Cfg.Upload.MaxSizeMB) * 1024 * 1024
		url, err := util.SaveUploadedImage(file, h.Cfg.Upload.AvatarDir, max, false)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 400, "msg": err.Error()})
			return
		}
		h.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("avatar", url)
		middleware.InvalidateUserCache(u.ID)
		// 首次设置头像奖励
		if u.Avatar == "" {
			var count int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ?", u.ID, "profile_avatar").Count(&count)
			if count == 0 {
				service.GrantExp(h.DB, u.ID, service.ExpProfileEdit, "profile_avatar")
			}
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"url": url}})
	}
}

// SetAvatarFrame 设置头像框
func (h *Handler) SetAvatarFrame() gin.HandlerFunc {
	return func(c *gin.Context) {
		frame := strings.TrimSpace(c.PostForm("frame"))
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "未登录"})
			return
		}
		if frame != "" {
			framePath := filepath.Join("static", "avatar_frames", frame)
			if _, err := os.Stat(framePath); os.IsNotExist(err) {
				frame = ""
			}
		}
		h.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("avatar_frame", frame)
		middleware.InvalidateUserCache(u.ID)
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"frame": frame}})
	}
}

// sameDay 判断两个时间是否落在同一个自然日（按本地时区）。
func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// isNextDay 判断 b 是否是 a 的「下一个自然日」。
// 签到连续天数必须按自然日算，按小时差会在跨时段时误判。
func isNextDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	y, m, d := b.Date()
	next := time.Date(ay, am, ad, 0, 0, 0, 0, a.Location()).AddDate(0, 0, 1)
	return next.Year() == y && next.Month() == m && next.Day() == d
}

// CheckIn 签到打卡
func (h *Handler) CheckIn() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "未登录"})
			return
		}
		now := time.Now()
		today := now.Format("2006-01-02")

		var checkedInToday bool
		if u.LastCheckInAt != nil && u.LastCheckInAt.Format("2006-01-02") == today {
			checkedInToday = true
		}

		if checkedInToday {
			c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "今天已签到", "data": gin.H{"consecutive": u.ConsecutiveCheckIn}})
			return
		}

		// 计算连续签到天数：按「自然日」判断，不能按小时差。
		// 原实现用 now.Sub(last).Hours()/24 <= 1，昨天晚上 22 点签到、今天
		// 上午 9 点再签，间隔 11 小时算 0.45 天没问题；但昨天 9 点签、今天
		// 10 点签，间隔 25 小时 = 1.04 天就直接断开，日历上明明是连着的。
		consecutive := 1
		if u.LastCheckInAt != nil {
			if isNextDay(*u.LastCheckInAt, now) || sameDay(*u.LastCheckInAt, now) {
				consecutive = u.ConsecutiveCheckIn + 1
			}
		}

		nowT := time.Now()
		// 用带条件的 UPDATE 抢占签到权，避免并发请求重复发经验
		res := h.DB.Model(&model.User{}).
			Where("id = ? AND (last_check_in_at IS NULL OR DATE(last_check_in_at) < ?)", u.ID, today).
			Updates(map[string]any{
				"last_check_in_at":      &nowT,
				"consecutive_check_in": consecutive,
			})
		if res.Error != nil || res.RowsAffected == 0 {
			c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "今天已签到", "data": gin.H{"consecutive": u.ConsecutiveCheckIn}})
			return
		}

		expAmount := consecutive*2 + service.ExpCheckinBase
		if expAmount > service.ExpCheckinMax {
			expAmount = service.ExpCheckinMax
		}
		service.GrantExp(h.DB, u.ID, expAmount, "checkin")
		service.CheckStreakAchievement(h.DB, u.ID, consecutive)

		// 签到连续里程碑奖励
		msg := fmt.Sprintf("签到成功，+%d EXP", expAmount)
		switch consecutive {
		case 3:
			service.GrantExp(h.DB, u.ID, 3, "checkin_streak_3")
			msg += "，连续3天 +3 EXP"
		case 7:
			service.GrantExp(h.DB, u.ID, 7, "checkin_streak_7")
			msg += "，连续7天 +7 EXP"
		case 14:
			service.GrantExp(h.DB, u.ID, 14, "checkin_streak_14")
			msg += "，连续14天 +14 EXP"
		case 30:
			service.GrantExp(h.DB, u.ID, 30, "checkin_streak_30")
			msg += "，连续30天 +30 EXP"
		}

		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": msg, "data": gin.H{"consecutive": consecutive, "exp": expAmount}})
	}

}

	// CheckInCalendar returns check-in dates for a given year-month as JSON
func (h *Handler) CheckInCalendar() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "未登录"})
			return
		}
		var year, month int
		ym := c.DefaultQuery("ym", "")
		if ym != "" {
			fmt.Sscanf(ym, "%d-%d", &year, &month)
		}
		if year == 0 {
			year = time.Now().Year()
		}
		if month == 0 {
			month = int(time.Now().Month())
		}
		monthStart := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.Local)
		monthEnd := monthStart.AddDate(0, 1, 0)
		var logs []model.ExpLog
		h.DB.Select("created_at").
			Where("user_id = ? AND source = ? AND created_at >= ? AND created_at < ?",
				u.ID, "checkin", monthStart, monthEnd).
			Find(&logs)
		dates := make([]string, 0, len(logs))
		for _, l := range logs {
			dates = append(dates, l.CreatedAt.Format("2006-01-02"))
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "dates": dates})
	}
}

// ContributionCalendar 返回过去一年（365天）的每日贡献次数
// 路由 /me/contributions 取当前用户；/user/:id/contributions 取目标用户
func (h *Handler) ContributionCalendar() gin.HandlerFunc {
	return func(c *gin.Context) {
		var userID uint
		if id := c.Param("id"); id != "" {
			var user model.User
			if err := h.DB.First(&user, id).Error; err != nil {
				c.JSON(http.StatusNotFound, gin.H{"code": 404, "msg": "用户不存在"})
				return
			}
			userID = user.ID
		} else {
			u := middleware.CurrentUser(c)
			if u == nil {
				c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "未登录"})
				return
			}
			userID = u.ID
		}
		days := 365
		now := time.Now()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		start := today.AddDate(0, 0, -(days - 1))

		var logs []model.ExpLog
		h.DB.Select("source", "created_at").
			Where("user_id = ? AND source <> ? AND created_at >= ?", userID, "visitor", start).
			Find(&logs)

		counts := make(map[string]int)
		breakdown := make(map[string]map[string]int)
		for _, l := range logs {
			d := l.CreatedAt.Format("2006-01-02")
			counts[d]++
			if breakdown[d] == nil {
				breakdown[d] = map[string]int{}
			}
			breakdown[d][l.Source]++
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{
			"start":     start.Format("2006-01-02"),
			"days":      days,
			"total":     len(logs),
			"counts":    counts,
			"breakdown": breakdown,
		}})
	}
}

func (h *Handler) RandomAvatar() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(http.StatusOK, gin.H{"code": 401, "msg": "未登录"})
			return
		}
		// 必须设超时 + 限制响应大小：上游挂起会长期占住 goroutine，
		// 上游返回超大文件会把磁盘写满（目标目录是 uploads/avatar）。
		client := &http.Client{Timeout: 15 * time.Second}
		resp, err := client.Get("https://www.loliapi.com/acg/pp/")
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "获取随机头像失败"})
			return
		}
		defer resp.Body.Close()

		ext := ".jpg"
		ct := resp.Header.Get("Content-Type")
		switch {
		case strings.Contains(ct, "png"):
			ext = ".png"
		case strings.Contains(ct, "gif"):
			ext = ".gif"
		case strings.Contains(ct, "webp"):
			ext = ".webp"
		}

		dir := h.Cfg.Upload.AvatarDir
		if err := os.MkdirAll(dir, 0o755); err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "创建目录失败"})
			return
		}
		name := uuid.NewString() + ext
		dst := filepath.Join(dir, name)

		out, err := os.Create(dst)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "保存文件失败"})
			return
		}
		defer out.Close()

		// 头像上限 5MB：正常图片远小于此，超出直接中断，防止写满磁盘
		const maxAvatarBytes = 5 << 20
		if _, err := io.Copy(out, io.LimitReader(resp.Body, maxAvatarBytes)); err != nil {
			c.JSON(http.StatusOK, gin.H{"code": 500, "msg": "写入文件失败"})
			return
		}

		url := "/" + filepath.ToSlash(dst)
		h.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("avatar", url)
		middleware.InvalidateUserCache(u.ID)
		// 首次设置头像奖励
		if u.Avatar == "" {
			var count int64
			h.DB.Model(&model.ExpLog{}).Where("user_id = ? AND source = ?", u.ID, "profile_avatar").Count(&count)
			if count == 0 {
				service.GrantExp(h.DB, u.ID, service.ExpProfileEdit, "profile_avatar")
			}
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": gin.H{"url": url}})
	}
}

// listAvatarFrames 列出可用的头像框文件名
func listAvatarFrames() []string {
	entries, err := os.ReadDir("static/avatar_frames")
	if err != nil {
		return nil
	}
	frames := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".gif" || ext == ".webp" {
			_ = ext
			frames = append(frames, e.Name())
		}
	}
	return frames
}

// ListAvatarFrames 列出可用头像框
func (h *Handler) ListAvatarFrames() gin.HandlerFunc {
	return func(c *gin.Context) {
		frames := listAvatarFrames()
		c.JSON(http.StatusOK, gin.H{"code": 0, "data": gin.H{"frames": frames}})
	}
}
