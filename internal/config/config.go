package config

import (
	"errors"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

type AppConfig struct {
	Addr   string `yaml:"addr"`
	Name   string `yaml:"name"`
	Domain string `yaml:"domain"`
}

type DatabaseConfig struct {
	Driver   string `yaml:"driver"`
	Path     string `yaml:"path"`
	DSN      string `yaml:"dsn"`
	Host     string `yaml:"host"`
	Port     string `yaml:"port"`
	Name     string `yaml:"name"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
}

type SecurityConfig struct {
	SessionKey string `yaml:"session_key"`
	// 已废弃：早期设计里用来给密码加盐，现在密码走 bcrypt（哈希自带随机盐），
	// 全仓库没有任何代码读这个字段。保留注释是为了让旧 config.yaml 里的
	// password_salt 能继续被忽略而不报错；新配置不要再写它。
	// CookieSecure 控制会话 Cookie 是否只走 HTTPS。
	// 生产站（有证书）应保持 true；本地 http 调试时设 false，否则登录态无法保存。
	CookieSecure *bool `yaml:"cookie_secure"`
}

type UploadConfig struct {
	MaxSizeMB  int    `yaml:"max_size_mb"`
	AvatarDir  string `yaml:"avatar_dir"`
	CoverDir   string `yaml:"cover_dir"`
	ArticleDir string `yaml:"article_dir"`
}

type WallpaperConfig struct {
	Enabled   bool   `yaml:"enabled"`
	API       string `yaml:"api"`
	CustomURL string `yaml:"custom_url"`
}

type AdminConfig struct {
	DefaultUsername string `yaml:"default_username"`
	DefaultPassword string `yaml:"default_password"`
}

type EmailConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	From     string `yaml:"from"`
}

type AIConfig struct {
	BaseURL string `yaml:"base_url"`
	APIKey  string `yaml:"api_key"`
	Model   string `yaml:"model"`
}

type UpdateConfig struct {
	LatestVersion string `yaml:"latest_version"`
	DownloadURL   string `yaml:"download_url"`
	UpdateNotes   string `yaml:"update_notes"`
}

type QQConfig struct {
	AppID    string `yaml:"app_id"`
	AppKey   string `yaml:"app_key"`
	Callback string `yaml:"callback"`
}

type GitHubConfig struct {
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
	Callback     string `yaml:"callback"`
}

type Config struct {
	App       AppConfig       `yaml:"app"`
	Database  DatabaseConfig  `yaml:"database"`
	Security  SecurityConfig  `yaml:"security"`
	Upload    UploadConfig    `yaml:"upload"`
	Wallpaper WallpaperConfig `yaml:"wallpaper"`
	Admin     AdminConfig     `yaml:"admin"`
	Email     EmailConfig     `yaml:"email"`
	AI        AIConfig        `yaml:"ai"`
	Update    UpdateConfig    `yaml:"update"`
	QQ        QQConfig        `yaml:"qq"`
	GitHub    GitHubConfig    `yaml:"github"`
}

var Current *Config

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Config{}
	if err := yaml.Unmarshal(data, c); err != nil {
		return nil, err
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	Current = c
	return c, nil
}

// validate 检查致命配置项。会话密钥为空时 cookie 签名形同虚设，
// 任何人都能伪造登录态，必须启动即失败而不是静默降级。
func (c *Config) validate() error {
	if strings.TrimSpace(c.Security.SessionKey) == "" {
		return errors.New("config: security.session_key 不能为空（否则会话可被伪造）")
	}
	if len(c.Security.SessionKey) < 16 {
		return errors.New("config: security.session_key 长度至少 16 位")
	}
	if strings.TrimSpace(c.App.Addr) == "" {
		return errors.New("config: app.addr 不能为空")
	}
	if c.Database.Driver == "" {
		return errors.New("config: database.driver 不能为空")
	}
	if c.Database.Driver == "mysql" && (c.Database.Host == "" || c.Database.Name == "") {
		return errors.New("config: mysql 需要 database.host 与 database.name")
	}
	if c.Upload.MaxSizeMB <= 0 {
		c.Upload.MaxSizeMB = 5 // 缺省值，避免上传直接失败
	}
	return nil
}

// CookieSecure 返回会话 Cookie 是否启用 Secure。
// 未显式配置时默认 true（生产站有 HTTPS 证书），本地调试可设 false。
func (c *Config) CookieSecure() bool {
	if c.Security.CookieSecure == nil {
		return true
	}
	return *c.Security.CookieSecure
}
