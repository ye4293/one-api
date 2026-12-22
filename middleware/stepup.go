package middleware

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/model"
)

// RequireStepUp 要求当前会话在 5 分钟内完成过密码 + MFA 强认证。
func RequireStepUp() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 访问密钥已在认证阶段按路由白名单校验 scope，以 IP 白名单替代逐次二次验证。
		if c.GetInt(ApiAccessKeyIdKey) > 0 {
			c.Next()
			return
		}
		sessionID := c.GetInt("session_id")
		if sessionID == 0 {
			c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "会话无效，请重新登录"})
			c.Abort()
			return
		}
		var session model.UserSession
		if err := model.DB.First(&session, sessionID).Error; err != nil || session.RevokedAt != 0 {
			c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "会话无效，请重新登录"})
			c.Abort()
			return
		}
		if session.StepUpAt == 0 || time.Now().Unix()-session.StepUpAt > model.SessionStepUpWindowSecs {
			c.JSON(http.StatusForbidden, gin.H{
				"success":       false,
				"message":       "敏感操作需要重新验证，请先完成密码与 MFA 验证",
				"reauth_needed": true,
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

// RequireStepUpForWrite 仅对非只读方法要求 step-up，用于管理员写操作分组。
func RequireStepUpForWrite() gin.HandlerFunc {
	stepUp := RequireStepUp()
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		stepUp(c)
	}
}
