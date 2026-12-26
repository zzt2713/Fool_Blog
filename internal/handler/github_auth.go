package handler

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"

	"fool_blog_go/internal/middleware"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
)

const githubStateTTL = 10 * time.Minute

var githubHTTPClient = &http.Client{Timeout: 15 * time.Second}

// GitHubLogin 跳转到 GitHub OAuth 授权页
func (h *Handler) GitHubLogin() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := h.Cfg.GitHub
		if strings.TrimSpace(cfg.ClientID) == "" || strings.TrimSpace(cfg.ClientSecret) == "" {
			c.Redirect(http.StatusFound, "/login?error=gh_not_configured")
			return
		}
		next := safeNext(c.DefaultQuery("next", "/"))
		state, err := newQQState() // 复用 32 字节 crypto/rand 十六进制 state 生成器
		if err != nil {
			c.Redirect(http.StatusFound, "/login?error=gh_init_failed")
			return
		}
		s := sessions.Default(c)
		s.Set("gh_login_next", next)
		s.Set("gh_login_state", state)
		s.Set("gh_login_state_exp", time.Now().Add(githubStateTTL).Unix())
		if err := s.Save(); err != nil {
			log.Printf("[GitHub] 保存 OAuth state 失败: %v", err)
			c.Redirect(http.StatusFound, "/login?error=gh_init_failed")
			return
		}

		callback := cfg.Callback
		if callback == "" {
			callback = h.siteHost() + "/auth/github/callback"
		}
		authURL := fmt.Sprintf(
			"https://github.com/login/oauth/authorize?client_id=%s&redirect_uri=%s&scope=%s&state=%s",
			url.QueryEscape(cfg.ClientID),
			url.QueryEscape(callback),
			url.QueryEscape("read:user user:email"),
			url.QueryEscape(state),
		)
		c.Redirect(http.StatusFound, authURL)
	}
}

// GitHubCallback GitHub 授权回调：换 token → 拉取用户与已验证邮箱 → 查找/注册账号 → 登录
func (h *Handler) GitHubCallback() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := sessions.Default(c)
		savedState, _ := s.Get("gh_login_state").(string)
		stateExp, _ := s.Get("gh_login_state_exp").(int64)
		next, _ := s.Get("gh_login_next").(string)
		s.Delete("gh_login_state")
		s.Delete("gh_login_state_exp")
		s.Delete("gh_login_next")
		_ = s.Save()

		stateValid := savedState != "" && stateExp > 0 &&
			time.Now().Unix() <= stateExp &&
			subtle.ConstantTimeCompare([]byte(savedState), []byte(c.Query("state"))) == 1
		if !stateValid {
			c.Redirect(http.StatusFound, "/login?error=gh_state_invalid")
			return
		}
		code := c.Query("code")
		if code == "" {
			// 用户在 GitHub 点了 Cancel
			c.Redirect(http.StatusFound, "/login?error=gh_cancelled")
			return
		}

		cfg := h.Cfg.GitHub
		callback := cfg.Callback
		if callback == "" {
			callback = h.siteHost() + "/auth/github/callback"
		}

		token, err := githubExchangeToken(cfg.ClientID, cfg.ClientSecret, code, callback)
		if err != nil {
			log.Printf("[GitHub] 换 access_token 失败: %v", err)
			c.Redirect(http.StatusFound, "/login?error=gh_failed")
			return
		}

		info, err := githubFetchUser(token)
		if err != nil {
			log.Printf("[GitHub] 获取用户信息失败: %v", err)
			c.Redirect(http.StatusFound, "/login?error=gh_failed")
			return
		}

		// 只从 /user/emails 里取 GitHub 官方确认 Verified=true 的邮箱。
		// 绝不盲信 /user 公开资料里的 email 字段去关联老账号（公开邮箱未经 GitHub 验证可能被伪造，有账号接管风险）。
		emailAddr, _ := githubFetchPrimaryEmail(token)
		// 邮箱格式兜底校验
		if emailAddr != "" && !validEmailAddress(emailAddr) {
			emailAddr = ""
		}

		githubIDStr := strconv.FormatInt(info.ID, 10)
		ghLogin := info.Login
		nickname := info.Name
		if nickname == "" {
			nickname = ghLogin
		}

		u, isNew, err := service.FindOrCreateByGitHub(h.DB, githubIDStr, ghLogin, nickname, emailAddr, info.AvatarURL)
		if err != nil {
			log.Printf("[GitHub] FindOrCreate 失败: %v", err)
			msg := "gh_failed"
			if strings.Contains(err.Error(), "已被禁用") {
				msg = "gh_banned"
			} else if strings.Contains(err.Error(), "绑定其他") {
				msg = "gh_email_conflict"
			}
			c.Redirect(http.StatusFound, "/login?error=" + msg)
			return
		}

		if err := middleware.SetLoginSession(c, u); err != nil {
			log.Printf("[GitHub] 保存登录会话失败 uid=%d: %v", u.ID, err)
			c.Redirect(http.StatusFound, "/login?error=gh_failed")
			return
		}

		// 经验发放：首次注册发注册经验，首次按 GitHub 建档（未设密码不算密码登录，但发一次性注册奖励）
		if isNew {
			go service.GrantExp(h.DB, u.ID, service.ExpRegister, "register")
		}
		now := time.Now()
		if u.LastLoginAt == nil || u.LastLoginAt.Format("2006-01-02") != now.Format("2006-01-02") {
			go service.GrantExp(h.DB, u.ID, service.ExpLogin, "login")
			if err := h.DB.Model(&model.User{}).Where("id = ?", u.ID).Update("last_login_at", now).Error; err != nil {
				log.Printf("[GitHub] 更新最后登录时间失败 uid=%d: %v", u.ID, err)
			}
		}

		c.Redirect(http.StatusFound, safeNext(next))
	}
}

type ghUserInfo struct {
	ID                  int64  `json:"id"`
	Login               string `json:"login"`
	Name                string `json:"name"`
	Email               string `json:"email"`
	AvatarURL           string `json:"avatar_url"`
}

func githubExchangeToken(clientID, clientSecret, code, redirectURI string) (string, error) {
	payload, _ := json.Marshal(map[string]string{
		"client_id":     clientID,
		"client_secret": clientSecret,
		"code":          code,
		"redirect_uri":  redirectURI,
	})
	req, err := http.NewRequest(http.MethodPost, "https://github.com/login/oauth/access_token", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Fool-Blog")

	resp, err := githubHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var res struct {
		AccessToken      string `json:"access_token"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return "", err
	}
	if res.AccessToken == "" {
		return "", fmt.Errorf("github token error: %s %s", res.Error, res.ErrorDescription)
	}
	return res.AccessToken, nil
}

func githubFetchUser(token string) (*ghUserInfo, error) {
	var info ghUserInfo
	err := githubAPIGet("https://api.github.com/user", token, &info)
	if err != nil {
		return nil, err
	}
	if info.ID == 0 {
		return nil, errors.New("empty github user id")
	}
	return &info, nil
}

func githubFetchPrimaryEmail(token string) (string, bool) {
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := githubAPIGet("https://api.github.com/user/emails", token, &emails); err != nil {
		log.Printf("[GitHub] 获取用户邮箱列表失败: %v", err)
		return "", false
	}
	// 优先主邮箱（且已验证）
	for _, e := range emails {
		if e.Primary && e.Verified {
			return e.Email, true
		}
	}
	// 兜底任意已验证邮箱
	for _, e := range emails {
		if e.Verified {
			return e.Email, true
		}
	}
	return "", false
}

func githubAPIGet(endpoint, token string, out any) error {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Fool-Blog")

	resp, err := githubHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("github api %s status %d: %s", endpoint, resp.StatusCode, string(body[:min(len(body), 200)]))
	}
	return json.Unmarshal(body, out)
}
