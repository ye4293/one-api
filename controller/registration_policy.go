package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/model"
)

func rejectLegacySocialLogin(c *gin.Context) {
	auditlog.SetAction(c, "auth.login_failed")
	auditlog.SetSuccess(c, false)
	auditlog.SetDetail(c, map[string]any{"reason": "legacy_social_login_disabled"})
	c.JSON(http.StatusGone, gin.H{
		"success": false,
		"message": "此登录接口已停用，请使用标准 OAuth 授权流程或密码登录",
	})
}

// selfRegistrationAllowed 每次从共享数据库读取总开关，缺失或查询失败时拒绝注册。
func selfRegistrationAllowed(c *gin.Context) bool {
	var option model.Option
	allowed := model.DB != nil && model.DB.Where(&model.Option{Key: "RegisterEnabled"}).First(&option).Error == nil && option.Value == "true"
	if !allowed {
		auditlog.SetAction(c, "auth.register")
		auditlog.SetSuccess(c, false)
		auditlog.SetDetail(c, map[string]any{"reason": "registration_disabled"})
	}
	return allowed
}
