package email

import (
	"crypto/rand"
	"crypto/tls"
	"fmt"
	"html"
	"math/big"
	"net"
	"net/smtp"
	"strings"
	"sync"
	"time"

	"fool_blog_go/internal/config"
)

type codeEntry struct {
	Code      string
	CreatedAt time.Time
	Attempts  int
}

var (
	codes   = make(map[string]*codeEntry)
	codesMu sync.Mutex
)

func init() {
	go func() {
		for {
			time.Sleep(time.Minute)
			codesMu.Lock()
			now := time.Now()
			for k, v := range codes {
				if now.Sub(v.CreatedAt) > 5*time.Minute {
					delete(codes, k)
				}
			}
			codesMu.Unlock()
		}
	}()
}

func genCode() string {
	const chars = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 6)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		b[i] = chars[n.Int64()]
	}
	return string(b)
}

func codeKey(emailAddr, scene string) string {
	return strings.ToLower(strings.TrimSpace(emailAddr)) + "\x00" + scene
}

func SendVerifyCode(emailAddr, scene string) (string, error) {
	cfg := config.Current
	if cfg == nil || cfg.Email.Host == "" {
		return "", fmt.Errorf("邮件服务未配置")
	}

	code := genCode()
	subject := "Fool Blog 验证码"
	sceneText := "注册"
	switch scene {
	case "reset":
		sceneText = "重置密码"
	case "email_change":
		sceneText = "修改邮箱"
	default:
		scene = "register"
	}

	addr := fmt.Sprintf("%s:%d", cfg.Email.Host, cfg.Email.Port)
	htmlBody := fmt.Sprintf(`<div style="max-width:480px;margin:0 auto;padding:32px 24px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif">
<div style="text-align:center;margin-bottom:24px"><span style="font-size:20px;font-weight:700;color:#111">Fool Blog</span></div>
<div style="background:#f8f9fa;border-radius:8px;padding:24px;text-align:center">
<p style="margin:0 0 8px;color:#555;font-size:14px">%s 验证码</p>
<p style="margin:0;font-size:32px;font-weight:700;letter-spacing:6px;color:#111">%s</p>
</div>
<p style="margin:16px 0 0;color:#999;font-size:12px;text-align:center">验证码 5 分钟内有效，请勿泄露给他人。</p>
</div>`, html.EscapeString(sceneText), code)
	msg := []byte(fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n%s",
		cfg.Email.From, emailAddr, sanitizeHeader(subject), htmlBody))

	// 465 端口用 SSL 直连。
	// 必须校验服务端证书：跳过校验时，中间人可以截获邮箱账号密码明文。
	// QQ/163 等主流服务商的证书链由公共 CA 签发，系统根证书池足以验证。
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	tlsConn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
		ServerName: cfg.Email.Host,
		MinVersion: tls.VersionTLS12,
	})
	if err != nil {
		return "", fmt.Errorf("SSL连接失败: %v", err)
	}
	defer tlsConn.Close()
	_ = tlsConn.SetDeadline(time.Now().Add(30 * time.Second))

	client, err := smtp.NewClient(tlsConn, cfg.Email.Host)
	if err != nil {
		return "", fmt.Errorf("SMTP客户端创建失败: %v", err)
	}
	defer client.Close()

	auth := smtp.PlainAuth("", cfg.Email.User, cfg.Email.Password, cfg.Email.Host)
	if err := client.Auth(auth); err != nil {
		return "", fmt.Errorf("SMTP认证失败: %v", err)
	}
	if err := client.Mail(cfg.Email.From); err != nil {
		return "", fmt.Errorf("发件人设置失败: %v", err)
	}
	if err := client.Rcpt(emailAddr); err != nil {
		return "", fmt.Errorf("收件人设置失败: %v", err)
	}
	w, err := client.Data()
	if err != nil {
		return "", fmt.Errorf("数据通道打开失败: %v", err)
	}
	if _, err := w.Write(msg); err != nil {
		return "", fmt.Errorf("邮件写入失败: %v", err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("邮件发送失败: %v", err)
	}

	codesMu.Lock()
	codes[codeKey(emailAddr, scene)] = &codeEntry{Code: code, CreatedAt: time.Now()}
	codesMu.Unlock()

	return code, nil
}

// SendArticleNotify 给订阅者发送新文章通知
func SendArticleNotify(toEmail, siteName, title, summary, link string) error {
	cfg := config.Current
	if cfg == nil || cfg.Email.Host == "" {
		return fmt.Errorf("邮件服务未配置")
	}

	addr := fmt.Sprintf("%s:%d", cfg.Email.Host, cfg.Email.Port)
	subject := fmt.Sprintf("%s 发布了新文章：%s", siteName, title)
	summaryText := summary
	if len([]rune(summaryText)) > 80 {
		summaryText = string([]rune(summaryText)[:80]) + "…"
	}
	htmlBody := fmt.Sprintf(`<div style="max-width:560px;margin:0 auto;padding:32px 24px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif">
<div style="text-align:center;margin-bottom:24px"><span style="font-size:20px;font-weight:700;color:#111">%s</span></div>
<div style="background:#f8f9fa;border-radius:8px;padding:24px">
<h2 style="margin:0 0 12px;font-size:18px;color:#111">%s</h2>
<p style="margin:0;color:#555;font-size:14px;line-height:1.6">%s</p>
<div style="margin-top:20px;text-align:center"><a href="%s" style="display:inline-block;padding:10px 28px;background:#2563eb;color:#fff;border-radius:6px;text-decoration:none;font-size:14px">阅读全文</a></div>
</div>
<p style="margin:16px 0 0;color:#999;font-size:12px;text-align:center">如需取消订阅，请登录后在个人中心操作。</p>
</div>`, html.EscapeString(siteName), html.EscapeString(title), html.EscapeString(summaryText), html.EscapeString(link))
	msg := []byte(fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n%s",
		cfg.Email.From, toEmail, sanitizeHeader(subject), htmlBody))

	// 同上：不校验证书等于把邮箱凭据暴露给任意中间人
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	tlsConn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
		ServerName: cfg.Email.Host,
		MinVersion: tls.VersionTLS12,
	})
	if err != nil {
		return err
	}
	defer tlsConn.Close()
	_ = tlsConn.SetDeadline(time.Now().Add(30 * time.Second))

	client, err := smtp.NewClient(tlsConn, cfg.Email.Host)
	if err != nil {
		return err
	}
	defer client.Close()

	auth := smtp.PlainAuth("", cfg.Email.User, cfg.Email.Password, cfg.Email.Host)
	if err := client.Auth(auth); err != nil {
		return err
	}
	if err := client.Mail(cfg.Email.From); err != nil {
		return err
	}
	if err := client.Rcpt(toEmail); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	return w.Close()
}

func sanitizeHeader(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}

func VerifyCode(emailAddr, code, scene string) bool {
	codesMu.Lock()
	defer codesMu.Unlock()
	key := codeKey(emailAddr, scene)
	entry, ok := codes[key]
	if !ok {
		return false
	}
	if time.Since(entry.CreatedAt) > 5*time.Minute {
		delete(codes, key)
		return false
	}
	if !strings.EqualFold(entry.Code, code) {
		entry.Attempts++
		if entry.Attempts >= 5 {
			delete(codes, key)
		}
		return false
	}
	delete(codes, key)
	return true
}

// SeedVerifyCode stores a verification code without sending mail.
// It is only used by tests.
func SeedVerifyCode(emailAddr, code, scene string) {
	codesMu.Lock()
	defer codesMu.Unlock()
	codes[codeKey(emailAddr, scene)] = &codeEntry{Code: code, CreatedAt: time.Now()}
}
