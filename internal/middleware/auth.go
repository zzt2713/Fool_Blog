package middleware

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"fool_blog_go/internal/model"
	"fool_blog_go/internal/service"
)

const (
	SessionUserID  = "user_id"
	SessionVersion = "session_version"
)

// SetLoginSession 统一写入登录态。修改密码、禁用账号、调整角色后会递增
// users.session_version，使旧会话在下一次请求时立即失效。
func SetLoginSession(c *gin.Context, u *model.User) error {
	if u == nil {
		return gorm.ErrInvalidData
	}
	s := sessions.Default(c)
	s.Set(SessionUserID, u.ID)
	s.Set(SessionVersion, u.SessionVersion)
	return s.Save()
}

func clearSession(c *gin.Context) {
	s := sessions.Default(c)
	s.Clear()
	_ = s.Save()
}

// userCache 缓存「用户ID → 用户行」，30 秒过期。
//
// 每个页面请求都要查一次 users 表（LoadCurrentUser），是整个站点最高频的查询。
// 用户资料（昵称/头像/等级）30 秒内不会变，缓存后能省掉绝大多数查询。
//
// 注意：改昵称/头像后最多 30 秒才生效。如果将来需要立即生效，
// 在对应 handler 里调用 InvalidateUserCache(uid) 主动失效。
var userCache sync.Map // uid(uint) -> userCacheEntry

type userCacheEntry struct {
	user    model.User
	expires time.Time
}

// InvalidateUserCache 清除指定用户的缓存（改资料后调用，让新值立即生效）。
func InvalidateUserCache(uid uint) {
	userCache.Delete(uid)
}

func cachedUser(db *gorm.DB, uid uint) (*model.User, bool) {
	if v, ok := userCache.Load(uid); ok {
		e := v.(userCacheEntry)
		if time.Now().Before(e.expires) {
			u := e.user
			return &u, true
		}
		userCache.Delete(uid)
	}
	var u model.User
	if err := db.First(&u, uid).Error; err != nil {
		return nil, false
	}
	userCache.Store(uid, userCacheEntry{user: u, expires: time.Now().Add(30 * time.Second)})
	return &u, true
}

// LoadCurrentUser 将当前登录用户挂到 context.user 与模板上下文。
func LoadCurrentUser(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		s := sessions.Default(c)
		v := s.Get(SessionUserID)
		if v != nil {
			if uid, ok := v.(uint); ok && uid > 0 {
				sessionVersion, ok := s.Get(SessionVersion).(int)
				if !ok {
					clearSession(c)
					c.Next()
					return
				}
				if u, ok := cachedUser(db, uid); ok &&
					u.Status == model.UserStatusActive &&
					u.SessionVersion == sessionVersion {
					c.Set("user", u)
					// 每日登录经验：靠带条件的 UPDATE 抢占，只有真正改到行的那次才发经验。
					//
					// 原实现先比 last_login_at 日期、再在 goroutine 里异步写回，
					// 主请求返回时写回可能还没落库，下一个请求又判定「今天没登录」，
					// 于是并发请求各开一个 goroutine 抢数据库连接，连接池瞬间打满
					// （曾导致 Max_used_connections 顶到上限、主键查询排队 260ms）。
					//
					// 现在先用内存里的 LastLoginAt 判断今天是否已登录，已登录直接跳过，
					// 不发任何 SQL。之前每个请求都跑一条注定 rows:0 的 UPDATE，
					// 在远程库（Azure）上每次事务提交 300~400ms，一个页面要跑好几次。
					now := time.Now()
					todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
					if u.LastLoginAt == nil || u.LastLoginAt.Before(todayStart) {
						// 用范围比较代替 DATE(last_login_at)：函数包裹会让 last_login_at
						// 上的索引失效。条件里的 last_login_at < todayStart 同时保证并发安全，
						// 只有真正没登录过的那次才会 RowsAffected > 0。
						res := db.Model(&model.User{}).
							Where("id = ? AND (last_login_at IS NULL OR last_login_at < ?)", uid, todayStart).
							Update("last_login_at", now)
						if res.Error == nil && res.RowsAffected > 0 {
							// 写回缓存，让同进程后续请求直接命中内存判断，不再发 SQL
							u.LastLoginAt = &now
							userCache.Store(uid, userCacheEntry{user: *u, expires: time.Now().Add(30 * time.Second)})
							go service.GrantExp(db, uid, service.ExpLogin, "login")
						}
					}
				} else {
					clearSession(c)
				}
			}
		}
		c.Next()
	}
}

func CurrentUser(c *gin.Context) *model.User {
	if v, ok := c.Get("user"); ok {
		if u, ok := v.(*model.User); ok {
			return u
		}
	}
	return nil
}

func AuthRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		if CurrentUser(c) == nil {
			if isHTMLRequest(c) {
				loginPath := "/login"
				if strings.Contains(c.Request.URL.Path, "_new") {
					loginPath = "/login_new"
				}
				c.Redirect(http.StatusFound, loginPath+"?next="+c.Request.URL.RequestURI())
			} else {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "未登录"})
				return
			}
			c.Abort()
			return
		}
		c.Next()
	}
}

func AdminRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := CurrentUser(c)
		if u == nil {
			c.Redirect(http.StatusFound, "/login?next="+c.Request.URL.RequestURI())
			c.Abort()
			return
		}
		if !u.IsAdmin() {
			c.String(http.StatusForbidden, "403 - 需要管理员权限")
			c.Abort()
			return
		}
		c.Next()
	}
}

func GuestOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		if CurrentUser(c) != nil {
			c.Redirect(http.StatusFound, "/")
			c.Abort()
			return
		}
		c.Next()
	}
}

func isHTMLRequest(c *gin.Context) bool {
	accept := c.GetHeader("Accept")
	if accept == "" {
		return true
	}
	return strings.Contains(accept, "text/html") || strings.Contains(accept, "application/xhtml")
}
