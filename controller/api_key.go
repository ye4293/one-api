package controller

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/middleware"
	"github.com/songquanpeng/one-api/model"
)

type createApiAccessKeyRequest struct {
	Name          string   `json:"name"`
	Scopes        []string `json:"scopes"`
	IpAllowlist   []string `json:"ip_allowlist"`
	ExpiresInDays int      `json:"expires_in_days"`
}

// rejectApiAccessKeyCaller 访问密钥不能管理访问密钥，只接受浏览器会话或管理令牌。
func rejectApiAccessKeyCaller(c *gin.Context) bool {
	if c.GetInt(middleware.ApiAccessKeyIdKey) > 0 || c.GetInt("session_id") == 0 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "请使用登录会话管理访问密钥"})
		return true
	}
	return false
}

// CreateApiAccessKey 签发长期访问密钥；明文只在本次响应中返回。
func CreateApiAccessKey(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if rejectApiAccessKeyCaller(c) {
		return
	}
	var req createApiAccessKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "请求参数无效"})
		return
	}
	user, err := model.GetUserById(c.GetInt("id"), true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "用户不存在"})
		return
	}
	auditlog.SetAction(c, "user.api_key_create")
	auditlog.SetResource(c, "api_access_key", "")
	plain, key, err := model.CreateApiAccessKey(user, req.Name, req.Scopes, req.IpAllowlist, req.ExpiresInDays)
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	auditlog.SetResourceId(c, strconv.Itoa(key.Id))
	auditlog.SetDetail(c, map[string]any{
		"api_key_prefix": key.KeyPrefix,
		"scopes":         key.Scopes,
		"ip_allowlist":   key.IpAllowlist,
		"expires_at":     key.ExpiresAt,
	})
	auditlog.SetSuccess(c, true)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "访问密钥已创建，请立即保存，关闭后无法再次查看",
		"data": gin.H{
			"key":          plain,
			"id":           key.Id,
			"name":         key.Name,
			"key_prefix":   key.KeyPrefix,
			"scopes":       key.Scopes,
			"ip_allowlist": key.IpAllowlist,
			"expires_at":   key.ExpiresAt,
		},
	})
}

// ListApiAccessKeys 列出当前用户的访问密钥（不含明文与哈希）。
func ListApiAccessKeys(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if rejectApiAccessKeyCaller(c) {
		return
	}
	keys, err := model.ListApiAccessKeys(c.GetInt("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": keys})
}

// RevokeApiAccessKey 吊销访问密钥；吊销是防御性操作，不要求二次验证。
func RevokeApiAccessKey(c *gin.Context) {
	if rejectApiAccessKeyCaller(c) {
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 id"})
		return
	}
	auditlog.SetAction(c, "user.api_key_revoke")
	auditlog.SetResource(c, "api_access_key", strconv.Itoa(id))
	isRoot := c.GetInt("role") >= common.RoleRootUser
	if err := model.RevokeApiAccessKey(id, c.GetInt("id"), isRoot); err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	auditlog.SetSuccess(c, true)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "访问密钥已吊销"})
}
