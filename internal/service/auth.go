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
	db.Model(&model.User{}).Where("username = ?", username).Count(&exist)
	if exist > 0 {
		return nil, errors.New("用户名已被使用")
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
		return nil, errors.New("用户不存在")
	}
	if u.Status == model.UserStatusDisabled {
		return nil, errors.New("账号已被禁用")
	}
	if !util.CheckPassword(u.PasswordHash, password) {
		return nil, errors.New("密码错误")
	}
	// LastLoginAt 在 LoadCurrentUser 中间件统一更新，以便配合每日登录经验
	return &u, nil
}

func ResetPassword(db *gorm.DB, email, newPassword string) error {
	if len(newPassword) < 6 {
		return errors.New("密码至少 6 位")
	}
	var u model.User
	if err := db.Where("email = ?", email).First(&u).Error; err != nil {
		return errors.New("用户不存在")
	}
	hash, err := util.HashPassword(newPassword)
	if err != nil {
		return err
	}
	return db.Model(&u).Update("password_hash", hash).Error
}

func ResetPasswordByUsername(db *gorm.DB, username, newPassword string) error {
	if len(newPassword) < 6 {
		return errors.New("密码至少 6 位")
	}
	var u model.User
	if err := db.Where("username = ?", username).First(&u).Error; err != nil {
		return errors.New("用户不存在")
	}
	hash, err := util.HashPassword(newPassword)
	if err != nil {
		return err
	}
	return db.Model(&u).Update("password_hash", hash).Error
}

func FindOrCreateByQQ(db *gorm.DB, qqOpenID, nickname, avatar string) (*model.User, error) {
	var u model.User
	if err := db.Where("qq_open_id = ?", qqOpenID).First(&u).Error; err == nil {
		// 每次登录同步 QQ 昵称和头像
		updates := map[string]any{}
		if nickname != "" {
			updates["nickname"] = nickname
		}
		if avatar != "" {
			updates["avatar"] = avatar
		}
		if len(updates) > 0 {
			db.Model(&u).Updates(updates)
			db.Where("qq_open_id = ?", qqOpenID).First(&u)
		}
		return &u, nil
	}

	// 生成唯一用户名
	base := "qq_" + qqOpenID
	if len(base) > 20 {
		base = base[:20]
	}
	username := base
	var cnt int64
	db.Model(&model.User{}).Where("username = ?", username).Count(&cnt)
	for i := 2; cnt > 0; i++ {
		username = base + "_" + strconv.Itoa(i)
		db.Model(&model.User{}).Where("username = ?", username).Count(&cnt)
	}

	if nickname == "" {
		nickname = "QQ用户"
	}

	u = model.User{
		Username:     username,
		Nickname:     nickname,
		Avatar:       avatar,
		QQOpenID:     qqOpenID,
		Role:         model.RoleUser,
		Status:       model.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}
