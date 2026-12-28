package handler

import (
	"bufio"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"github.com/gin-gonic/gin/render"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"fool_blog_go/internal/config"
	"fool_blog_go/internal/email"
	"fool_blog_go/internal/model"
	"fool_blog_go/internal/util"
)

func TestPasswordResetRequiresUsernameEmailBinding(t *testing.T) {
	startTestSMTP(t)
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:resetbind?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.SiteSetting{}, &model.ReleaseNote{}); err != nil {
		t.Fatal(err)
	}

	ownerHash, err := util.HashPassword("owner-old-password")
	if err != nil {
		t.Fatal(err)
	}
	victimHash, err := util.HashPassword("victim-old-password")
	if err != nil {
		t.Fatal(err)
	}
	owner := model.User{Username: "owner", Email: "owner@example.com", PasswordHash: ownerHash, Status: model.UserStatusActive}
	victim := model.User{Username: "victim", Email: "victim@example.com", PasswordHash: victimHash, Status: model.UserStatusActive}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&victim).Error; err != nil {
		t.Fatal(err)
	}

	h := &Handler{
		DB: db, Cfg: &config.Config{},
		siteCache:     newTimeCache(time.Minute),
		viewsCache:    newTimeCache(time.Minute),
		yVisitorCache: newTimeCache(time.Minute),
		hotCache:      newTimeCache(time.Minute),
	}
	r := gin.New()
	store := cookie.NewStore([]byte("0123456789abcdef"))
	r.Use(sessions.Sessions("foolblog", store))
	r.HTMLRender = stubHTML{}
	r.POST("/forgot", h.ForgotSubmit())
	r.POST("/reset", h.ResetSubmit())

	post := func(path string, form url.Values, cookies []*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// A matching request authorizes this session to reset the owner's password.
	matched := post("/forgot", url.Values{"username": {"owner"}, "email": {"owner@example.com"}}, nil)
	if matched.Code != http.StatusFound {
		t.Fatalf("matched forgot status = %d, body = %s", matched.Code, matched.Body.String())
	}
	cookies := matched.Result().Cookies()
	email.SeedVerifyCode("owner@example.com", "ABC123", "reset")

	// A later mismatched request must clear that authorization.
	mismatch := post("/forgot", url.Values{"username": {"victim"}, "email": {"owner@example.com"}}, cookies)
	if mismatch.Code != http.StatusFound {
		t.Fatalf("mismatch forgot status = %d, body = %s", mismatch.Code, mismatch.Body.String())
	}
	if next := mismatch.Result().Cookies(); len(next) > 0 {
		cookies = next
	}

	reset := post("/reset", url.Values{
		"code":     {"ABC123"},
		"password": {"new-password"},
		"confirm":  {"new-password"},
	}, cookies)
	if reset.Code == http.StatusFound && strings.Contains(reset.Header().Get("Location"), "密码重置成功") {
		t.Fatal("mismatched reset was accepted")
	}

	var victimAfter model.User
	if err := db.First(&victimAfter, victim.ID).Error; err != nil {
		t.Fatal(err)
	}
	if util.CheckPassword(victimAfter.PasswordHash, "new-password") {
		t.Fatal("victim password was changed")
	}
	if !util.CheckPassword(victimAfter.PasswordHash, "victim-old-password") {
		t.Fatal("victim password changed unexpectedly")
	}

	// A legitimate matching reset still works. Use another mailbox so the
	// per-email send cooldown from the first request does not block it.
	otherHash, err := util.HashPassword("other-old-password")
	if err != nil {
		t.Fatal(err)
	}
	other := model.User{Username: "other", Email: "other@example.com", PasswordHash: otherHash, Status: model.UserStatusActive}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	again := post("/forgot", url.Values{"username": {"other"}, "email": {"other@example.com"}}, nil)
	if again.Code != http.StatusFound {
		t.Fatalf("second matched forgot status = %d, body = %s", again.Code, again.Body.String())
	}
	email.SeedVerifyCode("other@example.com", "XYZ789", "reset")
	okReset := post("/reset", url.Values{
		"code":     {"XYZ789"},
		"password": {"other-new-password"},
		"confirm":  {"other-new-password"},
	}, again.Result().Cookies())
	if okReset.Code != http.StatusFound {
		t.Fatalf("legitimate reset status = %d, body = %s", okReset.Code, okReset.Body.String())
	}
	var ownerAfter model.User
	if err := db.First(&ownerAfter, other.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !util.CheckPassword(ownerAfter.PasswordHash, "other-new-password") {
		t.Fatal("legitimate reset did not change the password")
	}
}

type stubHTML struct{}

func (stubHTML) Instance(string, any) render.Render { return renderHTML{} }

type renderHTML struct{}

func (renderHTML) Render(http.ResponseWriter) error { return nil }
func (renderHTML) WriteContentType(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
}

func startTestSMTP(t *testing.T) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	certFile := filepath.Join(t.TempDir(), "smtp.pem")
	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", certFile)

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveTestSMTP(conn)
		}
	}()
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	portNum := 0
	for _, ch := range port {
		portNum = portNum*10 + int(ch-'0')
	}
	config.Current = &config.Config{Email: config.EmailConfig{
		Host: "localhost", Port: portNum, User: "u", Password: "p", From: "noreply@example.com",
	}}
}

func serveTestSMTP(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	write := func(s string) { _, _ = conn.Write([]byte(s)) }
	write("220 localhost ESMTP\r\n")
	inData := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		if inData {
			if strings.TrimSpace(line) == "." {
				inData = false
				write("250 ok\r\n")
			}
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			write("250-localhost\r\n250 AUTH PLAIN\r\n")
		case strings.HasPrefix(upper, "AUTH"):
			write("235 ok\r\n")
		case strings.HasPrefix(upper, "MAIL"), strings.HasPrefix(upper, "RCPT"):
			write("250 ok\r\n")
		case strings.HasPrefix(upper, "DATA"):
			inData = true
			write("354 go\r\n")
		case strings.HasPrefix(upper, "QUIT"):
			write("221 bye\r\n")
			return
		default:
			write("250 ok\r\n")
		}
	}
}
