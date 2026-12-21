package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/helper"
)

const (
	SessionIdleSecondsAdmin = 30 * 60
	SessionIdleSecondsUser  = 2 * 60 * 60
	SessionAbsSecondsAdmin  = 8 * 60 * 60
	SessionAbsSecondsUser   = 24 * 60 * 60
	SessionStepUpWindowSecs = 5 * 60
)

// UserSession 服务端会话：Cookie 或 Bearer 只携带随机 token，服务端存哈希，可随时吊销。
type UserSession struct {
	Id         int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId     int    `json:"user_id" gorm:"index"`
	TokenHash  string `json:"-" gorm:"type:char(64);uniqueIndex"`
	CreatedAt  int64  `json:"created_at" gorm:"bigint"`
	LastSeenAt int64  `json:"last_seen_at" gorm:"bigint"`
	ExpiresAt  int64  `json:"expires_at" gorm:"bigint;index"`
	IdleUntil  int64  `json:"idle_until" gorm:"bigint"`
	StepUpAt   int64  `json:"step_up_at" gorm:"bigint;default:0"`
	PendingMFA bool   `json:"-" gorm:"default:false"`
	RevokedAt  int64  `json:"revoked_at" gorm:"bigint;default:0;index"`
	IP         string `json:"ip" gorm:"type:varchar(64)"`
	UserAgent  string `json:"user_agent" gorm:"type:varchar(255)"`
}

func (UserSession) TableName() string {
	return "user_sessions"
}

func hashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// CreateUserSession 创建服务端会话并返回明文 token（仅此一次可见）。
func CreateUserSession(user *User, ip, userAgent string, pendingMFA bool, stepUp bool) (string, *UserSession, error) {
	token, err := newSessionToken()
	if err != nil {
		return "", nil, err
	}
	now := time.Now().Unix()
	idle, abs := int64(SessionIdleSecondsUser), int64(SessionAbsSecondsUser)
	if user.Role >= common.RoleAdminUser {
		idle, abs = SessionIdleSecondsAdmin, SessionAbsSecondsAdmin
	}
	if pendingMFA {
		idle, abs = 10*60, 10*60
	}
	session := &UserSession{
		UserId:     user.Id,
		TokenHash:  hashSessionToken(token),
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now + abs,
		IdleUntil:  now + idle,
		IP:         ip,
		UserAgent:  truncateUA(userAgent),
		PendingMFA: pendingMFA,
	}
	if stepUp && !pendingMFA {
		session.StepUpAt = now
	}
	if err := DB.Create(session).Error; err != nil {
		return "", nil, err
	}
	return token, session, nil
}

func truncateUA(ua string) string {
	if len(ua) > 255 {
		return ua[:255]
	}
	return ua
}

// ValidateUserSession 校验 token 并滑动续期空闲时间；返回会话与最新用户。
// allowPending 为 false 时拒绝尚未完成 MFA 的会话。
func ValidateUserSession(token string, allowPending bool) (*UserSession, *User, error) {
	if token == "" {
		return nil, nil, errors.New("empty session token")
	}
	var session UserSession
	if err := DB.Where("token_hash = ?", hashSessionToken(token)).First(&session).Error; err != nil {
		return nil, nil, err
	}
	now := time.Now().Unix()
	if session.RevokedAt != 0 || now >= session.ExpiresAt || now >= session.IdleUntil {
		return nil, nil, errors.New("session expired or revoked")
	}
	if session.PendingMFA && !allowPending {
		return nil, nil, errors.New("mfa verification pending")
	}
	user, err := GetUserById(session.UserId, true)
	if err != nil {
		return nil, nil, err
	}
	if user.Status != common.UserStatusEnabled {
		return nil, nil, errors.New("user disabled")
	}
	if !session.PendingMFA {
		idle := int64(SessionIdleSecondsUser)
		if user.Role >= common.RoleAdminUser {
			idle = SessionIdleSecondsAdmin
		}
		idleUntil := now + idle
		if idleUntil > session.ExpiresAt {
			idleUntil = session.ExpiresAt
		}
		session.LastSeenAt = now
		session.IdleUntil = idleUntil
		DB.Model(&UserSession{}).Where("id = ?", session.Id).Updates(map[string]any{
			"last_seen_at": now,
			"idle_until":   idleUntil,
		})
	}
	return &session, user, nil
}

// MarkSessionStepUp 记录当前会话最近一次强认证时间。
func MarkSessionStepUp(sessionID int) error {
	return DB.Model(&UserSession{}).Where("id = ?", sessionID).Update("step_up_at", helper.GetTimestamp()).Error
}

// RevokeSession 吊销单个会话。
func RevokeSession(sessionID int) error {
	return DB.Model(&UserSession{}).Where("id = ? AND revoked_at = 0", sessionID).Update("revoked_at", helper.GetTimestamp()).Error
}

// RevokeSessionByToken 按明文 token 吊销会话。
func RevokeSessionByToken(token string) error {
	if token == "" {
		return nil
	}
	return DB.Model(&UserSession{}).Where("token_hash = ? AND revoked_at = 0", hashSessionToken(token)).Update("revoked_at", helper.GetTimestamp()).Error
}

// RevokeUserSessions 吊销某用户全部会话，可排除当前会话。
func RevokeUserSessions(userID int, exceptSessionID int) error {
	q := DB.Model(&UserSession{}).Where("user_id = ? AND revoked_at = 0", userID)
	if exceptSessionID > 0 {
		q = q.Where("id <> ?", exceptSessionID)
	}
	return q.Update("revoked_at", helper.GetTimestamp()).Error
}

// CleanupExpiredSessions 删除过期会话记录。
func CleanupExpiredSessions() error {
	now := helper.GetTimestamp()
	return DB.Where("expires_at < ? OR revoked_at > 0", now).Delete(&UserSession{}).Error
}

// ActivatePendingSession 将有效的待 MFA 会话转为正式会话，并重设正式会话期限。
func ActivatePendingSession(sessionID int) error {
	now := helper.GetTimestamp()
	var session UserSession
	if err := DB.Where("id = ? AND pending_mfa = ? AND revoked_at = 0 AND expires_at > ? AND idle_until > ?", sessionID, true, now, now).First(&session).Error; err != nil {
		return err
	}
	var user User
	if err := DB.First(&user, session.UserId).Error; err != nil {
		return err
	}
	if user.Status != common.UserStatusEnabled {
		return errors.New("user disabled")
	}
	idle, abs := int64(SessionIdleSecondsUser), int64(SessionAbsSecondsUser)
	if user.Role >= common.RoleAdminUser {
		idle, abs = SessionIdleSecondsAdmin, SessionAbsSecondsAdmin
	}
	// 更新时再次校验状态，避免并发吊销或重复验证重新延长会话。
	result := DB.Model(&UserSession{}).Where("id = ? AND pending_mfa = ? AND revoked_at = 0 AND expires_at > ? AND idle_until > ?", sessionID, true, now, now).Updates(map[string]any{
		"pending_mfa":  false,
		"step_up_at":   now,
		"last_seen_at": now,
		"expires_at":   now + abs,
		"idle_until":   now + idle,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("session expired, revoked or already activated")
	}
	return nil
}
