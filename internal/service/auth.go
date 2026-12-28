package service

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"fool_blog_go/internal/model"
	"fool_blog_go/internal/util"
)

func Register(db *gorm.DB, username, password, nickname, email string) (*model.User, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, errors.New("用户名和密码不能为空")
	}
	if len(password) < 6 {
		return nil, errors.New("密码至少 6 位")
	}
	var exist int64
	if err := db.Model(&model.User{}).Where("username = ?", username).Count(&exist).Error; err != nil {
		return nil, err
	}
	if exist > 0 {
		return nil, errors.New("用户名已被使用")
	}
	if email != "" {
		var emailExist int64
		if err := db.Model(&model.User{}).Where("email = ?", email).Count(&emailExist).Error; err != nil {
			return nil, err
		}
		if emailExist > 0 {
			return nil, errors.New("邮箱已被使用")
		}
	}
	hash, err := util.HashPassword(password)
	if err != nil {
		return nil, err
	}
	if nickname == "" {
		nickname = username
	}
	u := &model.User{
		Username:     username,
		PasswordHash: hash,
		Nickname:     nickname,
		Email:        email,
		Role:         model.RoleUser,
		Status:       model.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(u).Error; err != nil {
		return nil, err
	}
	return u, nil
}

func Authenticate(db *gorm.DB, username, password string) (*model.User, error) {
	var u model.User
	if err := db.Where("username = ?", username).First(&u).Error; err != nil {
		// 不区分「用户不存在」和「密码错误」，避免被用来枚举账号
		return nil, errors.New("用户名或密码错误")
	}
	if !util.CheckPassword(u.PasswordHash, password) {
		return nil, errors.New("用户名或密码错误")
	}
	// 密码校验通过后才提示禁用，避免用错误密码就能探测账号是否存在/被禁用
	if u.Status != model.UserStatusActive {
		return nil, errors.New("账号已被禁用")
	}
	// LastLoginAt 在 LoadCurrentUser 中间件统一更新，以便配合每日登录经验
	return &u, nil
}

func ResetPassword(db *gorm.DB, email, newPassword string) (*model.User, error) {
	if len(newPassword) < 6 {
		return nil, errors.New("密码至少 6 位")
	}
	var u model.User
	if err := db.Where("email = ?", email).First(&u).Error; err != nil {
		return nil, errors.New("用户不存在")
	}
	hash, err := util.HashPassword(newPassword)
	if err != nil {
		return nil, err
	}
	if err := db.Model(&u).Updates(map[string]any{
		"password_hash":   hash,
		"session_version": gorm.Expr("session_version + 1"),
	}).Error; err != nil {
		return nil, err
	}
	if err := db.First(&u, u.ID).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func ResetPasswordByID(db *gorm.DB, userID uint, emailAddr, newPassword string) (*model.User, error) {
	if len(newPassword) < 6 {
		return nil, errors.New("密码至少 6 位")
	}
	var u model.User
	if err := db.Where("id = ? AND email = ?", userID, emailAddr).First(&u).Error; err != nil {
		return nil, errors.New("用户不存在")
	}
	hash, err := util.HashPassword(newPassword)
	if err != nil {
		return nil, err
	}
	if err := db.Model(&u).Updates(map[string]any{
		"password_hash":   hash,
		"session_version": gorm.Expr("session_version + 1"),
	}).Error; err != nil {
		return nil, err
	}
	if err := db.First(&u, u.ID).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func FindOrCreateByQQ(db *gorm.DB, qqOpenID, nickname, avatar string) (*model.User, error) {
	var u model.User
	if err := db.Where("qq_open_id = ?", qqOpenID).First(&u).Error; err == nil {
		if u.Status != model.UserStatusActive {
			return nil, errors.New("账号已被禁用")
		}
		// 每次登录同步 QQ 昵称和头像
		updates := map[string]any{}
		if nickname != "" {
			updates["nickname"] = nickname
		}
		if avatar != "" {
			updates["avatar"] = avatar
		}
		if len(updates) > 0 {
			if err := db.Model(&u).Updates(updates).Error; err != nil {
				return nil, err
			}
			if err := db.Where("qq_open_id = ?", qqOpenID).First(&u).Error; err != nil {
				return nil, err
			}
		}
		return &u, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	// 生成唯一用户名
	base := "qq_" + qqOpenID
	if runes := []rune(base); len(runes) > 20 {
		base = string(runes[:20])
	}
	username := base
	var cnt int64
	if err := db.Model(&model.User{}).Where("username = ?", username).Count(&cnt).Error; err != nil {
		return nil, err
	}
	for i := 2; cnt > 0; i++ {
		username = base + "_" + strconv.Itoa(i)
		if err := db.Model(&model.User{}).Where("username = ?", username).Count(&cnt).Error; err != nil {
			return nil, err
		}
		if i > 10000 {
			return nil, errors.New("无法生成唯一用户名")
		}
	}

	if nickname == "" {
		nickname = "QQ用户"
	}

	u = model.User{
		Username:  username,
		Nickname:  nickname,
		Avatar:    avatar,
		QQOpenID:  qqOpenID,
		Role:      model.RoleUser,
		Status:    model.UserStatusActive,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := db.Create(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// FindOrCreateByGitHub 通过 GitHub 数字 ID 查找或注册账号。
// 查找顺序：github_id 精确匹配 → 已验证邮箱匹配老账号（自动回填 github_id）→ 自动注册新账号。
func FindOrCreateByGitHub(db *gorm.DB, githubID, ghLogin, nickname, email, avatar string) (*model.User, bool, error) {
	githubID = strings.TrimSpace(githubID)
	if githubID == "" {
		return nil, false, errors.New("GitHub ID 为空")
	}
	email = strings.ToLower(strings.TrimSpace(email))

	// 1. 按 github_id 查找
	var u model.User
	err := db.Where("github_id = ?", githubID).First(&u).Error
	if err == nil {
		u, e := finishGitHubLogin(db, &u, nickname, avatar)
		return u, false, e
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, err
	}

	// 2. 按已验证邮箱关联已有账号（避免同一用户生成两个账号）
	if email != "" {
		err = db.Where("email = ?", email).First(&u).Error
		if err == nil {
			if u.GitHubID != "" && u.GitHubID != githubID {
				// 邮箱已绑定了另一个 GitHub 账号，拒绝静默覆盖
				return nil, false, errors.New("该邮箱已绑定其他 GitHub 账号")
			}
			if err := db.Model(&u).Update("github_id", githubID).Error; err != nil {
				return nil, false, err
			}
			u.GitHubID = githubID
			u, e := finishGitHubLogin(db, &u, nickname, avatar)
			return u, false, e
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, err
		}
	}

	// 3. 自动注册新账号：优先尝试干净的 GitHub login 名，撞名则用 gh_xxx 去重
	base := sanitizeGHUsername(ghLogin)
	if base == "" {
		base = "gh_" + githubID
	}
	username := uniqueUsername(db, base)

	if nickname == "" {
		nickname = ghLogin
	}
	if nickname == "" {
		nickname = username
	}
	if len([]rune(nickname)) > 32 {
		nickname = string([]rune(nickname)[:32])
	}

	u = model.User{
		Username:  username,
		Nickname:  nickname,
		Avatar:    avatar,
		Email:     email,
		GitHubID:  githubID,
		Role:      model.RoleUser,
		Status:    model.UserStatusActive,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := db.Create(&u).Error; err != nil {
		// 并发回调导致唯一索引冲突时，重新按 github_id 查一次
		if qerr := db.Where("github_id = ?", githubID).First(&u).Error; qerr == nil {
			return &u, false, nil
		}
		// 邮箱并发冲突兜底：不带邮箱重试一次
		u.Email = ""
		u.Username = uniqueUsername(db, "gh_"+githubID)
		if err2 := db.Create(&u).Error; err2 != nil {
			return nil, false, err2
		}
	}
	return &u, true, nil
}

func finishGitHubLogin(db *gorm.DB, u *model.User, nickname, avatar string) (*model.User, error) {
	if u.Status != model.UserStatusActive {
		return nil, errors.New("账号已被禁用")
	}
	updates := map[string]any{}
	// 昵称/头像为空时不覆盖用户自己改过的资料；头像若已存在用户自定义头像也不强制覆盖？
	// 与 QQ 逻辑保持一致：GitHub 头像每次同步（用户未在本地改过的情况下体验最好）。
	// 保守策略：只同步空缺的资料字段，避免覆盖用户本地精心设置的昵称。
	if nickname != "" && u.Nickname == "" {
		updates["nickname"] = nickname
	}
	if avatar != "" && u.Avatar == "" {
		updates["avatar"] = avatar
	}
	if len(updates) > 0 {
		if err := db.Model(u).Updates(updates).Error; err != nil {
			return nil, err
		}
		if err := db.First(u, u.ID).Error; err != nil {
			return nil, err
		}
	}
	return u, nil
}

func sanitizeGHUsername(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	runes := []rune(out)
	if len(runes) > 28 {
		out = string(runes[:28])
	}
	return out
}

func uniqueUsername(db *gorm.DB, base string) string {
	cand := base
	var cnt int64
	db.Model(&model.User{}).Where("username = ?", cand).Count(&cnt)
	for i := 2; cnt > 0 && i < 10000; i++ {
		suffix := strconv.Itoa(i)
		b := base
		maxRunes := 32 - len(suffix) - 1
		if runes := []rune(b); len(runes) > maxRunes {
			b = string(runes[:maxRunes])
		}
		cand = b + "_" + suffix
		db.Model(&model.User{}).Where("username = ?", cand).Count(&cnt)
	}
	return cand
}
