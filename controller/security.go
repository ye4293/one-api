package controller

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/common/config"
	"github.com/songquanpeng/one-api/model"
)

type reauthRequest struct {
	Password string `json:"password"`
	TotpCode string `json:"totp_code"`
}

// Reauth 对当前会话执行密码 + MFA 强认证，成功后开启 5 分钟 step-up 窗口。
func Reauth(c *gin.Context) {
	var req reauthRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Password == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "请输入密码"})
		return
	}
	user, err := model.GetUserById(c.GetInt("id"), true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "用户不存在"})
		return
	}
	auditlog.SetAction(c, "auth.reauth")
	auditlog.SetActor(c, user.Id, user.Username)
	if !common.ValidatePasswordAndHash(req.Password, user.Password) {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "密码错误"})
		return
	}
	if user.Role >= common.RoleAdminUser && !user.TotpEnabled {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "管理员必须先启用 MFA", "mfa_setup_required": true})
		return
	}
	if user.TotpEnabled && !common.VerifyTOTP(user.TotpSecret, req.TotpCode) {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "MFA 验证码错误"})
		return
	}
	if err := model.MarkSessionStepUp(c.GetInt("session_id")); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "会话状态更新失败"})
		return
	}
	auditlog.SetSuccess(c, true)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"step_up_seconds": model.SessionStepUpWindowSecs}})
}

// pendingSessionAuth 只接受待 MFA 会话，用于 MFA 绑定与验证。
func pendingSessionAuth(c *gin.Context) (*model.User, *model.UserSession) {
	token := currentSessionToken(c)
	session, user, err := model.ValidateUserSession(token, true)
	if err != nil || !session.PendingMFA {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "会话无效或无需 MFA 验证"})
		c.Abort()
		return nil, nil
	}
	return user, session
}

// MfaSetup 为待验证会话生成 TOTP 密钥；未激活前不生效。
func MfaSetup(c *gin.Context) {
	user, _ := pendingSessionAuth(c)
	if user == nil {
		return
	}
	if user.TotpEnabled {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "MFA 已启用"})
		return
	}
	secret, err := common.GenerateTOTPSecret()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "生成密钥失败"})
		return
	}
	user.TotpSecret = secret
	if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Update("totp_secret", secret).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "保存密钥失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"secret":           secret,
			"provisioning_url": common.TOTPProvisioningURL(config.SystemName, user.Username, secret),
		},
	})
}

type mfaCodeRequest struct {
	TotpCode string `json:"totp_code"`
}

// MfaEnable 验证并启用 TOTP，同时激活待 MFA 会话。
func MfaEnable(c *gin.Context) {
	user, session := pendingSessionAuth(c)
	if user == nil {
		return
	}
	var req mfaCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid parameter"})
		return
	}
	if user.TotpEnabled || user.TotpSecret == "" || !common.VerifyTOTP(user.TotpSecret, req.TotpCode) {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "MFA 验证码错误"})
		return
	}
	auditlog.SetAction(c, "auth.mfa_enable")
	auditlog.SetActor(c, user.Id, user.Username)
	if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Update("totp_enabled", true).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "启用 MFA 失败"})
		return
	}
	if err := model.ActivatePendingSession(session.Id); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "激活会话失败"})
		return
	}
	auditlog.SetSuccess(c, true)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"mfa_enabled": true, "session_token": currentSessionToken(c)}})
}

// MfaVerify 校验已启用 MFA 账号的动态码并激活待 MFA 会话。
func MfaVerify(c *gin.Context) {
	user, session := pendingSessionAuth(c)
	if user == nil {
		return
	}
	var req mfaCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid parameter"})
		return
	}
	auditlog.SetAction(c, "auth.mfa_verify")
	auditlog.SetActor(c, user.Id, user.Username)
	if !user.TotpEnabled || !common.VerifyTOTP(user.TotpSecret, req.TotpCode) {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "MFA 验证码错误"})
		return
	}
	if err := model.ActivatePendingSession(session.Id); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "激活会话失败"})
		return
	}
	auditlog.SetSuccess(c, true)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"session_token": currentSessionToken(c)}})
}

// sessionWithinStepUp 供非路由级强认证的 handler 自行判断。
func sessionWithinStepUp(c *gin.Context) bool {
	sessionID := c.GetInt("session_id")
	if sessionID == 0 {
		return false
	}
	var session model.UserSession
	if err := model.DB.First(&session, sessionID).Error; err != nil || session.RevokedAt != 0 {
		return false
	}
	return session.StepUpAt > 0 && int64(model.SessionStepUpWindowSecs) >= nowUnix()-session.StepUpAt
}

func nowUnix() int64 {
	return time.Now().Unix()
}
