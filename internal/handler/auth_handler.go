package handler

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"fool_blog_go/internal/email"
	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
)

const qqStateTTL = 10 * time.Minute

var qqHTTPClient = &http.Client{Timeout: 15 * time.Second}

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") ||
		strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n") ||
		strings.Contains(next, "..") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || u.Host != "" {
		return "/"
	}
	return next
}

func validEmailAddress(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s && strings.Contains(addr.Address, "@")
}

func newQQState() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (h *Handler) LoginPage() gin.HandlerFunc {
	return func(c *gin.Context) {
		nextDefault := "/"
		if c.GetBool("ui_new") {
			nextDefault = "/_new"
		}
		next := safeNext(c.DefaultQuery("next", nextDefault))
		errMsg := ""
		if code := c.Query("error"); code != "" {
			switch code {
			case "gh_not_configured":
				errMsg = "GitHub 登录暂未配置"
			case "gh_state_invalid":
				errMsg = "GitHub 授权已失效或会话过期，请重新点击登录"
			case "gh_cancelled":
				errMsg = "已取消 GitHub 授权登录"
			case "gh_banned":
				errMsg = "账号已被禁用"
			case "gh_email_conflict":
				errMsg = "该邮箱已绑定其他 GitHub 账号，请使用原方式登录"
			case "gh_init_failed":
				errMsg = "GitHub 登录初始化失败，请重试"
			default:
				errMsg = "GitHub 登录失败，请稍后重试"
			}
		}
		if c.GetBool("ui_new") && c.Query("error") == "rate_limited" {
			errMsg = "登录尝试过多，请稍后再试"
		}
		renderPage(c, "login", http.StatusOK, h.viewData(c, gin.H{
			"Title": "登录",
			"Next":  next,
			"Error": errMsg,
		}))
	}
}

func (h *Handler) LoginSubmit() gin.HandlerFunc {
	return func(c *gin.Context) {
		username := strings.TrimSpace(c.PostForm("username"))
		password := c.PostForm("password")
		nextDefault := "/"
		if c.GetBool("ui_new") {
			nextDefault = "/_new"
		}
		next := safeNext(c.DefaultPostForm("next", nextDefault))
		u, err := service.Authenticate(h.DB, username, password)
		if err != nil {
			middleware.RecordLoginFail(c.ClientIP())
			renderPage(c, "login", http.StatusOK, h.viewData(c, gin.H{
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
			go service.GrantExp(h.DB, u.ID, service.ExpLogin, "login")
			if err := h.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("last_login_at", now).Error; err != nil {
				log.Printf("[Login] 更新最后登录时间失败 uid=%d: %v", u.ID, err)
			}
		}
		if err := middleware.SetLoginSession(c, u); err != nil {
			log.Printf("[Login] 保存登录会话失败 uid=%d: %v", u.ID, err)
			renderPage(c, "login", http.StatusInternalServerError, h.viewData(c, gin.H{
				"Title": "登录", "Error": "登录状态保存失败，请重试", "Username": username, "Next": next,
			}))
			return
		}
		c.Redirect(http.StatusFound, next)
	}
}

func (h *Handler) RegisterPage() gin.HandlerFunc {
	return func(c *gin.Context) {
		renderPage(c, "register", http.StatusOK, h.viewData(c, gin.H{"Title": "注册"}))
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
			renderPage(c, "register", http.StatusOK, h.viewData(c, gin.H{
				"Title":    "注册",
				"Error":    "邮箱不能为空",
				"Username": username,
				"Nickname": nickname,
				"Email":    emailAddr,
			}))
			return
		}
		if !validEmailAddress(emailAddr) {
			renderPage(c, "register", http.StatusOK, h.viewData(c, gin.H{
				"Title":    "注册",
				"Error":    "邮箱格式不正确",
				"Username": username,
				"Nickname": nickname,
				"Email":    emailAddr,
			}))
			return
		}
		if !email.VerifyCode(emailAddr, code, "register") {
			renderPage(c, "register", http.StatusOK, h.viewData(c, gin.H{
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
			renderPage(c, "register", http.StatusOK, h.viewData(c, gin.H{
				"Title":    "注册",
				"Error":    err.Error(),
				"Username": username,
				"Nickname": nickname,
				"Email":    emailAddr,
			}))
			return
		}
		if err := middleware.SetLoginSession(c, u); err != nil {
			log.Printf("[Register] 保存登录会话失败 uid=%d: %v", u.ID, err)
			renderPage(c, "register", http.StatusInternalServerError, h.viewData(c, gin.H{
				"Title": "注册", "Error": "注册成功但登录状态保存失败，请前往登录",
				"Username": username, "Nickname": nickname, "Email": emailAddr,
			}))
			return
		}
		go service.GrantExp(h.DB, u.ID, service.ExpRegister, "register")
		if c.GetBool("ui_new") {
			c.Redirect(http.StatusFound, "/_new")
			return
		}
		c.Redirect(http.StatusFound, "/")
	}
}

func (h *Handler) SendVerifyCode() gin.HandlerFunc {
	return func(c *gin.Context) {
		emailAddr := strings.TrimSpace(c.PostForm("email"))
		if emailAddr == "" || !validEmailAddress(emailAddr) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "邮箱格式不正确"})
			return
		}
		ip := c.ClientIP()
		if wait := middleware.ReserveEmailSend(emailAddr, ip); wait > 0 {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "操作过于频繁，请 " + formatWait(wait) + " 后再试"})
			return
		}
		if _, err := email.SendVerifyCode(emailAddr, "register"); err != nil {
			// 不把 SMTP 内部错误（服务器地址、账号配置等）回显给客户端
			log.Printf("[SendVerifyCode] 发送验证码失败: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "发送失败，请稍后重试"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "验证码已发送"})
	}
}

func (h *Handler) Logout() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := sessions.Default(c)
		s.Clear()
		_ = s.Save()
		dest := "/"
		if ref := c.Request.Referer(); ref != "" {
			if u, err := url.Parse(ref); err == nil {
				p := u.Path
				if p == "/_new" || strings.Contains(p, "_new") {
					dest = "/_new"
				}
			}
		}
		c.Redirect(http.StatusFound, dest)
	}
}

func (h *Handler) ForgotPage() gin.HandlerFunc {
	return func(c *gin.Context) {
		renderPage(c, "forgot", http.StatusOK, h.viewData(c, gin.H{"Title": "忘记密码"}))
	}
}

func (h *Handler) ForgotSubmit() gin.HandlerFunc {
	return func(c *gin.Context) {
		username := strings.TrimSpace(c.PostForm("username"))
		emailAddr := strings.TrimSpace(c.PostForm("email"))
		if username == "" || emailAddr == "" {
			renderPage(c, "forgot", http.StatusOK, h.viewData(c, gin.H{
				"Title":    "忘记密码",
				"Error":    "用户名和邮箱不能为空",
				"Username": username,
				"Email":    emailAddr,
			}))
			return
		}
		ip := c.ClientIP()
		var matched model.User
		err := h.DB.Where("username = ? AND email = ?", username, emailAddr).First(&matched).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Printf("[Forgot] 查询用户失败: %v", err)
			renderPage(c, "forgot", http.StatusInternalServerError, h.viewData(c, gin.H{
				"Title": "忘记密码", "Error": "服务暂时不可用，请稍后重试",
				"Username": username, "Email": emailAddr,
			}))
			return
		}
		if err == nil {
			if wait := middleware.ReserveEmailSend(emailAddr, ip); wait > 0 {
				c.JSON(http.StatusTooManyRequests, gin.H{"error": "操作过于频繁，请 " + formatWait(wait) + " 后再试"})
				return
			}
			if _, err := email.SendVerifyCode(emailAddr, "reset"); err != nil {
				log.Printf("[Forgot] 发送重置验证码失败: %v", err)
				renderPage(c, "forgot", http.StatusOK, h.viewData(c, gin.H{
					"Title":    "忘记密码",
					"Error":    "发送失败，请稍后重试",
					"Username": username,
					"Email":    emailAddr,
				}))
				return
			}
		} else {
			// 用户名与邮箱不匹配时也走同一套页面/跳转，不再返回「不匹配」，
			// 避免这个接口被当成「用户名+邮箱绑定关系」枚举器。
			// 只按 IP 限流，不占用该邮箱的发送配额（否则可用错误组合锁死他人邮箱）。
			if ok, wait := middleware.AllowForgotAttempt(ip); !ok {
				c.JSON(http.StatusTooManyRequests, gin.H{"error": "操作过于频繁，请 " + formatWait(wait) + " 后再试"})
				return
			}
		}
		session := sessions.Default(c)
		session.Set("reset_email", emailAddr)
		session.Delete("reset_username")
		if err == nil {
			session.Set("reset_user_id", int(matched.ID))
		} else {
			// 用户名和邮箱不属于同一账号时，清掉之前可能留下的重置授权，
			// 避免这次提交把会话改成可以重置另一个账号。
			session.Delete("reset_user_id")
		}
		if err := session.Save(); err != nil {
			log.Printf("[Forgot] 保存重置会话失败: %v", err)
			renderPage(c, "forgot", http.StatusInternalServerError, h.viewData(c, gin.H{
				"Title": "忘记密码", "Error": "会话保存失败，请重试",
				"Username": username, "Email": emailAddr,
			}))
			return
		}
		if c.GetBool("ui_new") {
			c.Redirect(http.StatusFound, "/reset_new")
			return
		}
		c.Redirect(http.StatusFound, "/reset")
	}
}

func (h *Handler) ResetPage() gin.HandlerFunc {
	return func(c *gin.Context) {
		session := sessions.Default(c)
		emailAddr, _ := session.Get("reset_email").(string)
		if emailAddr == "" {
			if c.GetBool("ui_new") {
				c.Redirect(http.StatusFound, "/forgot_new")
				return
			}
			c.Redirect(http.StatusFound, "/forgot")
			return
		}
		renderPage(c, "reset", http.StatusOK, h.viewData(c, gin.H{
			"Title": "重置密码",
			"Email": emailAddr,
		}))
	}
}

func (h *Handler) ResetSubmit() gin.HandlerFunc {
	return func(c *gin.Context) {
		session := sessions.Default(c)
		emailAddr, _ := session.Get("reset_email").(string)
		if emailAddr == "" {
			if c.GetBool("ui_new") {
				c.Redirect(http.StatusFound, "/forgot_new")
				return
			}
			c.Redirect(http.StatusFound, "/forgot")
			return
		}
		resetUserID, hasResetUser := sessionUserID(session.Get("reset_user_id"))
		if ok, wait := middleware.AllowPasswordReset(c.ClientIP(), emailAddr); !ok {
			renderPage(c, "reset", http.StatusTooManyRequests, h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": "操作过于频繁，请 " + formatWait(wait) + " 后再试",
				"Email": emailAddr,
			}))
			return
		}
		code := strings.TrimSpace(c.PostForm("code"))
		password := c.PostForm("password")
		confirm := c.PostForm("confirm")

		if code == "" || password == "" {
			renderPage(c, "reset", http.StatusOK, h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": "请填写完整信息",
				"Email": emailAddr,
			}))
			return
		}
		if password != confirm {
			renderPage(c, "reset", http.StatusOK, h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": "两次密码不一致",
				"Email": emailAddr,
			}))
			return
		}
		if len(password) < 6 {
			renderPage(c, "reset", http.StatusOK, h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": "密码至少 6 位",
				"Email": emailAddr,
			}))
			return
		}
		if !hasResetUser || !email.VerifyCode(emailAddr, code, "reset") {
			renderPage(c, "reset", http.StatusOK, h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": "验证码错误或已过期",
				"Email": emailAddr,
			}))
			return
		}
		u, err := service.ResetPasswordByID(h.DB, resetUserID, emailAddr, password)
		if err != nil {
			renderPage(c, "reset", http.StatusOK, h.viewData(c, gin.H{
				"Title": "重置密码",
				"Error": err.Error(),
				"Email": emailAddr,
			}))
			return
		}
		middleware.InvalidateUserCache(u.ID)
		session.Delete("reset_email")
		session.Delete("reset_username")
		session.Delete("reset_user_id")
		if err := session.Save(); err != nil {
			log.Printf("[Reset] 清理重置会话失败: %v", err)
		}
		if c.GetBool("ui_new") {
			c.Redirect(http.StatusFound, "/login_new?msg=密码重置成功，请登录")
			return
		}
		c.Redirect(http.StatusFound, "/login"+"?msg=密码重置成功，请登录")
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
//
// 链接统一由 h.siteHost() 生成：它按配置的 app.domain 决定协议（配了 https:// 就是 https），
// 不要用请求头的 Host 自己拼 —— 请求头只有主机名，硬编码 http:// 会把全站邮件链接写成 http。
func (h *Handler) NotifySubscribers(title, summary, slug string, articleID uint) {
	site := h.loadSite()
	slugOrID := slug
	if slugOrID == "" {
		slugOrID = fmt.Sprintf("%d", articleID)
	}
	link := h.siteHost() + "/article/" + slugOrID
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
			renderPage(c, "login", http.StatusOK, h.viewData(c, gin.H{
				"Title": "登录",
				"Error": "QQ 登录未配置",
			}))
			return
		}
		s := sessions.Default(c)
		next := safeNext(c.DefaultQuery("next", "/"))
		state, err := newQQState()
		if err != nil {
			c.Redirect(http.StatusFound, "/login?error=QQ登录初始化失败")
			return
		}
		s.Set("qq_login_next", next)
		s.Set("qq_login_state", state)
		s.Set("qq_login_state_exp", time.Now().Add(qqStateTTL).Unix())
		if err := s.Save(); err != nil {
			log.Printf("[QQ] 保存 OAuth state 失败: %v", err)
			c.Redirect(http.StatusFound, "/login?error=QQ登录初始化失败")
			return
		}

		callback := cfg.Callback
		if callback == "" {
			callback = h.siteHost() + "/auth/qq/callback"
		}
		authURL := fmt.Sprintf(
			"https://graph.qq.com/oauth2.0/authorize?response_type=code&client_id=%s&redirect_uri=%s&state=%s",
			url.QueryEscape(cfg.AppID),
			url.QueryEscape(callback),
			url.QueryEscape(state),
		)
		c.Redirect(http.StatusFound, authURL)
	}
}

func (h *Handler) QQCallback() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := h.Cfg.QQ
		code := c.Query("code")
		s := sessions.Default(c)
		savedState, _ := s.Get("qq_login_state").(string)
		stateExp, _ := s.Get("qq_login_state_exp").(int64)
		next, _ := s.Get("qq_login_next").(string)
		s.Delete("qq_login_state")
		s.Delete("qq_login_state_exp")
		s.Delete("qq_login_next")
		stateValid := savedState != "" && stateExp > 0 &&
			time.Now().Unix() <= stateExp &&
			subtle.ConstantTimeCompare([]byte(savedState), []byte(c.Query("state"))) == 1
		if !stateValid {
			_ = s.Save()
			c.Redirect(http.StatusFound, "/login?error=QQ授权已失效，请重试")
			return
		}
		_ = s.Save()
		if code == "" {
			c.Redirect(http.StatusFound, "/login?error=QQ授权失败")
			return
		}

		callback := cfg.Callback
		if callback == "" {
			callback = h.siteHost() + "/auth/qq/callback"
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
		if err := middleware.SetLoginSession(c, u); err != nil {
			log.Printf("[QQ] 保存登录会话失败 uid=%d: %v", u.ID, err)
			c.Redirect(http.StatusFound, "/login?error=QQ登录状态保存失败")
			return
		}
		c.Redirect(http.StatusFound, safeNext(next))
	}
}

func (h *Handler) qqGetAccessToken(appID, appKey, code, callback string) (string, error) {
	resp, err := qqHTTPClient.PostForm("https://graph.qq.com/oauth2.0/token", url.Values{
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
	body, err := readQQResponse(resp)
	if err != nil {
		return "", err
	}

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
	resp, err := qqHTTPClient.Get(fmt.Sprintf("https://graph.qq.com/oauth2.0/me?access_token=%s&fmt=json", url.QueryEscape(accessToken)))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := readQQResponse(resp)
	if err != nil {
		return "", err
	}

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
	resp, err := qqHTTPClient.Get(fmt.Sprintf(
		"https://graph.qq.com/user/get_user_info?access_token=%s&oauth_consumer_key=%s&openid=%s&fmt=json",
		url.QueryEscape(accessToken),
		url.QueryEscape(h.Cfg.QQ.AppID),
		url.QueryEscape(openID),
	))
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, err := readQQResponse(resp)
	if err != nil {
		return "", "", err
	}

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

func readQQResponse(resp *http.Response) ([]byte, error) {
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("QQ API HTTP %d", resp.StatusCode)
	}
	const maxBody = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("QQ API 响应过大")
	}
	return body, nil
}

func sessionUserID(v any) (uint, bool) {
	switch n := v.(type) {
	case int:
		if n > 0 {
			return uint(n), true
		}
	case int64:
		if n > 0 {
			return uint(n), true
		}
	case uint:
		if n > 0 {
			return n, true
		}
	}
	return 0, false
}
