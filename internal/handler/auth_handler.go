package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/email"
	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
)

func (h *Handler) LoginPage() gin.HandlerFunc {
	return func(c *gin.Context) {
		next := c.DefaultQuery("next", homePath(c))
		c.HTML(http.StatusOK, pageTpl(c, "login"), h.viewData(c, gin.H{
			"Title": "登录",
			"Next":  next,
		}))
	}
}

func (h *Handler) LoginSubmit() gin.HandlerFunc {
	return func(c *gin.Context) {
		username := strings.TrimSpace(c.PostForm("username"))
		password := c.PostForm("password")
		next := c.DefaultPostForm("next", homePath(c))
		if next == "" || next[0] != '/' || strings.Contains(next, "//") || strings.Contains(next, "..") {
			next = homePath(c)
		}
		u, err := service.Authenticate(h.DB, username, password)
		if err != nil {
			middleware.RecordLoginFail(c.ClientIP())
			c.HTML(http.StatusOK, pageTpl(c, "login"), h.viewData(c, gin.H{
				"Title":    "登录",
				"Error":    err.Error(),
				"Username": username,
				"Next":     next,
			}))
			return
		}
		middleware.ClearLoginAttempts(c.ClientIP())
		// 登录时发放每日登录经验
		now := time.Now()
		if u.LastLoginAt == nil || u.LastLoginAt.Format("2006-01-02") != now.Format("2006-01-02") {
			go service.GrantExp(h.DB, u.ID, 1, "login")
			h.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("last_login_at", now)
		}
		s := sessions.Default(c)
		s.Set(middleware.SessionUserID, u.ID)
		_ = s.Save()
		c.Redirect(http.StatusFound, next)
	}
}

func (h *Handler) RegisterPage() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.HTML(http.StatusOK, pageTpl(c, "register"), h.viewData(c, gin.H{"Title": "注册"}))
	}
}

func (h *Handler) RegisterSubmit() gin.HandlerFunc {
	return func(c *gin.Context) {
		username := strings.TrimSpace(c.PostForm("username"))
		password := c.PostForm("password")
		nickname := strings.TrimSpace(c.PostForm("nickname"))
		emailAddr := strings.TrimSpace(c.PostForm("email"))
		code := strings.TrimSpace(c.PostForm("code"))

		if emailAddr == "" {
			c.HTML(http.StatusOK, pageTpl(c, "register"), h.viewData(c, gin.H{
				"Title":    "注册",
				"Error":    "邮箱不能为空",
				"Username": username,
				"Nickname": nickname,
				"Email":    emailAddr,
			}))
			return
		}
		if !email.VerifyCode(emailAddr, code) {
			c.HTML(http.StatusOK, pageTpl(c, "register"), h.viewData(c, gin.H{
				"Title":    "注册",
				"Error":    "验证码错误或已过期",
				"Username": username,
				"Nickname": nickname,
				"Email":    emailAddr,
			}))
			return
		}

		u, err := service.Register(h.DB, username, password, nickname, emailAddr)
		if err != nil {
			c.HTML(http.StatusOK, pageTpl(c, "register"), h.viewData(c, gin.H{
				"Title":    "注册",
				"Error":    err.Error(),
				"Username": username,
				"Nickname": nickname,
				"Email":    emailAddr,
			}))
			return
		}
		s := sessions.Default(c)
		s.Set(middleware.SessionUserID, u.ID)
		_ = s.Save()
		go service.GrantExp(h.DB, u.ID, 5, "register")
		c.Redirect(http.StatusFound, homePath(c))
	}
}

func (h *Handler) SendVerifyCode() gin.HandlerFunc {
	return func(c *gin.Context) {
		emailAddr := strings.TrimSpace(c.PostForm("email"))
		if emailAddr == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "邮箱不能为空"})
			return
		}
		ip := c.ClientIP()
		if wait := middleware.SendEmailRateLimit(emailAddr, ip); wait > 0 {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "操作过于频繁，请 " + formatWait(wait) + " 后再试"})
			return
		}
		_, err := email.SendVerifyCode(emailAddr, "register")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "发送失败: " + err.Error()})
			return
		}
		middleware.RecordEmailSendWithLimit(emailAddr, ip)
		c.JSON(http.StatusOK, gin.H{"message": "验证码已发送"})
	}
}

func (h *Handler) Logout() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := sessions.Default(c)
		s.Clear()
		_ = s.Save()
		c.Redirect(http.StatusFound, "/")
	}
}

func (h *Handler) ForgotPage() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.HTML(http.StatusOK, pageTpl(c, "forgot"), h.viewData(c, gin.H{"Title": "忘记密码"}))
	}
}

func (h *Handler) ForgotSubmit() gin.HandlerFunc {
	return func(c *gin.Context) {
		username := strings.TrimSpace(c.PostForm("username"))
		emailAddr := strings.TrimSpace(c.PostForm("email"))
		if username == "" || emailAddr == "" {
			c.HTML(http.StatusOK, pageTpl(c, "forgot"), h.viewData(c, gin.H{
				"Title":    "忘记密码",
				"Error":    "用户名和邮箱不能为空",
				"Username": username,
				"Email":    emailAddr,
			}))
			return
		}
		var count int64
		h.DB.Model(&model.User{}).Where("username = ? AND email = ?", username, emailAddr).Count(&count)
		if count == 0 {
			c.HTML(http.StatusOK, pageTpl(c, "forgot"), h.viewData(c, gin.H{
				"Title":    "忘记密码",
				"Error":    "用户名与邮箱不匹配",
				"Username": username,
				"Email":    emailAddr,
			}))
			return
		}
		ip := c.ClientIP()
		if wait := middleware.SendEmailRateLimit(emailAddr, ip); wait > 0 {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "操作过于频繁，请 " + formatWait(wait) + " 后再试"})
			return
		}
		_, err := email.SendVerifyCode(emailAddr, "reset")
		if err != nil {
			c.HTML(http.StatusOK, pageTpl(c, "forgot"), h.viewData(c, gin.H{
				"Title":    "忘记密码",
				"Error":    "验证码发送失败: " + err.Error(),
				"Username": username,
				"Email":    emailAddr,
			}))
			return
		}
		middleware.RecordEmailSendWithLimit(emailAddr, ip)
		session := sessions.Default(c)
		session.Set("reset_email", emailAddr)
		session.Set("reset_username", username)
		session.Save()
		c.Redirect(http.StatusFound, pagePath(c, "/reset"))
	}
}

func (h *Handler) ResetPage() gin.HandlerFunc {
	return func(c *gin.Context) {
		session := sessions.Default(c)
		emailAddr, _ := session.Get("reset_email").(string)
		if emailAddr == "" {
			c.Redirect(http.StatusFound, pagePath(c, "/forgot"))
			return
		}
		c.HTML(http.StatusOK, pageTpl(c, "reset"), h.viewData(c, gin.H{
			"Title": "重置密码",
			"Email": emailAddr,
		}))
	}
}

func (h *Handler) ResetSubmit() gin.HandlerFunc {
	return func(c *gin.Context) {
		session := sessions.Default(c)
		emailAddr, _ := session.Get("reset_email").(string)
		username, _ := session.Get("reset_username").(string)
		if emailAddr == "" || username == "" {
			c.Redirect(http.StatusFound, pagePath(c, "/forgot"))
			return
		}
		code := strings.TrimSpace(c.PostForm("code"))
		password := c.PostForm("password")
		confirm := c.PostForm("confirm")

		if code == "" || password == "" {
			c.HTML(http.StatusOK, pageTpl(c, "reset"), h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": "请填写完整信息",
				"Email": emailAddr,
			}))
			return
		}
		if password != confirm {
			c.HTML(http.StatusOK, pageTpl(c, "reset"), h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": "两次密码不一致",
				"Email": emailAddr,
			}))
			return
		}
		if len(password) < 6 {
			c.HTML(http.StatusOK, pageTpl(c, "reset"), h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": "密码至少 6 位",
				"Email": emailAddr,
			}))
			return
		}
		if !email.VerifyCode(emailAddr, code) {
			c.HTML(http.StatusOK, pageTpl(c, "reset"), h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": "验证码错误或已过期",
				"Email": emailAddr,
			}))
			return
		}
		err := service.ResetPasswordByUsername(h.DB, username, password)
		if err != nil {
			c.HTML(http.StatusOK, pageTpl(c, "reset"), h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": err.Error(),
				"Email": emailAddr,
			}))
			return
		}
		session.Delete("reset_email")
		session.Delete("reset_username")
		session.Save()
		c.Redirect(http.StatusFound, pagePath(c, "/login")+"?msg=密码重置成功，请登录")
	}
}

// Subscribe 订阅文章通知
func (h *Handler) Subscribe() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(401, gin.H{"error": "请先登录"})
			return
		}
		if u.Email == "" {
			c.JSON(400, gin.H{"error": "请先在个人中心设置邮箱"})
			return
		}
		var sub model.Subscription
		if h.DB.Where("user_id = ?", u.ID).First(&sub).Error == nil {
			c.JSON(200, gin.H{"ok": true, "msg": "已订阅"})
			return
		}
		sub = model.Subscription{UserID: u.ID, CreatedAt: time.Now()}
		h.DB.Create(&sub)
		c.JSON(200, gin.H{"ok": true, "msg": "订阅成功"})
	}
}

// Unsubscribe 取消订阅
func (h *Handler) Unsubscribe() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := middleware.CurrentUser(c)
		if u == nil {
			c.JSON(401, gin.H{"error": "请先登录"})
			return
		}
		h.DB.Where("user_id = ?", u.ID).Delete(&model.Subscription{})
		c.JSON(200, gin.H{"ok": true, "msg": "已取消订阅"})
	}
}

// NotifySubscribers 通知所有有邮箱的用户（去重）
func (h *Handler) NotifySubscribers(host, title, summary, slug string, articleID uint) {
	site := h.loadSite()
	slugOrID := slug
	if slugOrID == "" {
		slugOrID = fmt.Sprintf("%d", articleID)
	}
	link := fmt.Sprintf("http://%s/article/%s", host, slugOrID)
	var users []model.User
	h.DB.Joins("JOIN subscriptions ON subscriptions.user_id = users.id").
		Where("users.email != '' AND users.email IS NOT NULL").Find(&users)
	log.Printf("[NotifySubscribers] 文章=%s 有邮箱用户数=%d link=%s", title, len(users), link)
	sent := make(map[string]bool)
	for _, u := range users {
		addr := strings.TrimSpace(u.Email)
		if addr == "" || sent[addr] {
			continue
		}
		sent[addr] = true
		log.Printf("[NotifySubscribers] 发送通知 email=%s", addr)
		if err := email.SendArticleNotify(addr, site.SiteName, title, summary, link); err != nil {
			log.Printf("[NotifySubscribers] 发送失败 email=%s err=%v", addr, err)
		} else {
			middleware.RecordEmailSend(addr)
		}
	}
}

func formatWait(s int) string {
	if s < 60 {
		return fmt.Sprintf("%d 秒", s)
	}
	return fmt.Sprintf("%d 分钟", s/60)
}

// ========== QQ OAuth ==========

func (h *Handler) QQLogin() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := h.Cfg.QQ
		if cfg.AppID == "" {
			c.HTML(http.StatusOK, pageTpl(c, "login"), h.viewData(c, gin.H{
				"Title": "登录",
				"Error": "QQ 登录未配置",
			}))
			return
		}
		s := sessions.Default(c)
		next := c.DefaultQuery("next", "/")
		s.Set("qq_login_next", next)
		_ = s.Save()

		callback := cfg.Callback
		if callback == "" {
			callback = "https://" + c.Request.Host + "/auth/qq/callback"
		}
		authURL := fmt.Sprintf(
			"https://graph.qq.com/oauth2.0/authorize?response_type=code&client_id=%s&redirect_uri=%s&state=qq",
			url.QueryEscape(cfg.AppID),
			url.QueryEscape(callback),
		)
		c.Redirect(http.StatusFound, authURL)
	}
}

func (h *Handler) QQCallback() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := h.Cfg.QQ
		code := c.Query("code")
		if code == "" {
			c.Redirect(http.StatusFound, "/login?error=QQ授权失败")
			return
		}

		callback := cfg.Callback
		if callback == "" {
			callback = "https://" + c.Request.Host + "/auth/qq/callback"
		}

		// 1. 用 code 换 access_token
		accessToken, err := h.qqGetAccessToken(cfg.AppID, cfg.AppKey, code, callback)
		if err != nil {
			log.Printf("[QQ] 获取 access_token 失败: %v", err)
			c.Redirect(http.StatusFound, "/login?error=QQ登录失败，请重试")
			return
		}

		// 2. 获取 openid
		openID, err := h.qqGetOpenID(accessToken)
		if err != nil {
			log.Printf("[QQ] 获取 openid 失败: %v", err)
			c.Redirect(http.StatusFound, "/login?error=QQ登录失败，请重试")
			return
		}

		// 3. 获取用户信息
		nickname, avatar, err := h.qqGetUserInfo(accessToken, openID)
		if err != nil {
			log.Printf("[QQ] 获取用户信息失败: %v", err)
			nickname = "QQ用户"
		}

		// 4. 查找或创建用户
		u, err := service.FindOrCreateByQQ(h.DB, openID, nickname, avatar)
		if err != nil {
			log.Printf("[QQ] 创建用户失败: %v", err)
			c.Redirect(http.StatusFound, "/login?error=QQ登录失败，请重试")
			return
		}

		// 5. 设置 session
		s := sessions.Default(c)
		s.Set(middleware.SessionUserID, u.ID)
		next, _ := s.Get("qq_login_next").(string)
		s.Delete("qq_login_next")
		_ = s.Save()

		if next == "" || next[0] != '/' || strings.Contains(next, "//") {
			next = "/"
		}
		c.Redirect(http.StatusFound, next)
	}
}

func (h *Handler) qqGetAccessToken(appID, appKey, code, callback string) (string, error) {
	resp, err := http.PostForm("https://graph.qq.com/oauth2.0/token", url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {appID},
		"client_secret": {appKey},
		"code":          {code},
		"redirect_uri":  {callback},
		"fmt":           {"json"},
	})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	// 尝试 JSON 解析
	var result map[string]interface{}
	if json.Unmarshal(body, &result) == nil {
		if tok, ok := result["access_token"].(string); ok && tok != "" {
			return tok, nil
		}
		if errDesc, ok := result["error_description"].(string); ok {
			return "", fmt.Errorf("%s", errDesc)
		}
	}

	// 回退：解析 URL-encoded 格式
	values, err := url.ParseQuery(string(body))
	if err != nil {
		return "", fmt.Errorf("解析 token 响应失败: %s", string(body))
	}
	tok := values.Get("access_token")
	if tok == "" {
		return "", fmt.Errorf("access_token 为空: %s", string(body))
	}
	return tok, nil
}

func (h *Handler) qqGetOpenID(accessToken string) (string, error) {
	resp, err := http.Get(fmt.Sprintf("https://graph.qq.com/oauth2.0/me?access_token=%s&fmt=json", url.QueryEscape(accessToken)))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	// 尝试 JSON 解析
	var result map[string]interface{}
	if json.Unmarshal(body, &result) == nil {
		if id, ok := result["openid"].(string); ok && id != "" {
			return id, nil
		}
	}

	// 回退：解析 callback( { "openid": "xxx" } ) 格式
	s := strings.TrimSpace(string(body))
	s = strings.TrimPrefix(s, "callback(")
	s = strings.TrimSuffix(s, ");")
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "{") {
		if json.Unmarshal([]byte(s), &result) == nil {
			if id, ok := result["openid"].(string); ok && id != "" {
				return id, nil
			}
		}
	}

	return "", fmt.Errorf("openid 解析失败: %s", string(body))
}

func (h *Handler) qqGetUserInfo(accessToken, openID string) (nickname, avatar string, err error) {
	resp, err := http.Get(fmt.Sprintf(
		"https://graph.qq.com/user/get_user_info?access_token=%s&oauth_consumer_key=%s&openid=%s&fmt=json",
		url.QueryEscape(accessToken),
		url.QueryEscape(h.Cfg.QQ.AppID),
		url.QueryEscape(openID),
	))
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	var result map[string]interface{}
	if json.Unmarshal(body, &result) != nil {
		return "", "", fmt.Errorf("JSON 解析失败")
	}

	if ret, ok := result["ret"].(float64); ok && ret != 0 {
		msg, _ := result["msg"].(string)
		return "", "", fmt.Errorf("QQ API 错误: %v %s", int(ret), msg)
	}

	nickname, _ = result["nickname"].(string)
	avatar, _ = result["figureurl_qq"].(string)
	if avatar == "" {
		avatar, _ = result["figureurl_qq_2"].(string)
	}
	if nickname == "" {
		nickname = "QQ用户"
	}
	return nickname, avatar, nil
}
