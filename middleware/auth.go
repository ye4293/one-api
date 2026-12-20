package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/blacklist"
	"github.com/songquanpeng/one-api/common/logger"
	"github.com/songquanpeng/one-api/model"
)

// sessionCredentialSigKey 存放会话签发时用户的凭据指纹。
// 密码或 access_token 变更后指纹改变，旧会话立即失效。
const sessionCredentialSigKey = "cred_sig"

// resolveManagementUser 只将会话中的 ID 作为身份线索，状态、权限与凭据指纹始终从数据库读取。
func resolveManagementUser(c *gin.Context) *model.User {
	session := sessions.Default(c)
	if session.Get("username") != nil {
		id, ok := session.Get("id").(int)
		if ok && id > 0 {
			user, err := model.GetUserById(id, true)
			if err == nil && user.Status == common.UserStatusEnabled && !blacklist.IsUserBanned(user.Id) {
				if sig, _ := session.Get(sessionCredentialSigKey).(string); sig != "" && sig == model.SessionCredentialSig(user) {
					return user
				}
			}
		}
		session.Clear()
		_ = session.Save()
		return nil
	}
	user := model.ValidateAccessToken(c.GetHeader("Authorization"))
	if user == nil || user.Status != common.UserStatusEnabled || blacklist.IsUserBanned(user.Id) {
		return nil
	}
	return user
}

func authHelper(c *gin.Context, minRole int) {
	user := resolveManagementUser(c)
	if user == nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Not authorized for this operation, account or credentials are invalid",
		})
		c.Abort()
		return
	}
	if user.Role < minRole {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "You do not have permission to perform this operation. Insufficient permissions.",
		})
		c.Abort()
		return
	}
	c.Set("username", user.Username)
	c.Set("role", user.Role)
	c.Set("id", user.Id)
	c.Next()
}

func UserAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		authHelper(c, common.RoleCommonUser)
	}
}

func AdminAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		authHelper(c, common.RoleAdminUser)
	}
}

func RootAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		authHelper(c, common.RoleRootUser)
	}
}

// TryUserAuth 可选认证中间件：有认证信息就解析并设置 role/id，没有则跳过（不 abort）
// 用于公开端点需要根据角色返回不同数据的场景
func TryUserAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		if user := resolveManagementUser(c); user != nil {
			c.Set("username", user.Username)
			c.Set("role", user.Role)
			c.Set("id", user.Id)
		}
		c.Next()
	}
}

func TokenAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		// Claude API 从 x-api-key header 中获取 key
		// 支持 /v1/messages 路径
		if strings.HasPrefix(c.Request.URL.Path, "/v1/messages") {
			xApiKey := c.Request.Header.Get("x-api-key")
			if xApiKey != "" {
				c.Request.Header.Set("Authorization", "Bearer "+xApiKey)
			}
		}

		// Gemini API 从 query 参数或 x-goog-api-key header 中获取 key
		// 支持 v1beta、v1alpha、v1 等版本路径
		if strings.HasPrefix(c.Request.URL.Path, "/v1beta/models") ||
			strings.HasPrefix(c.Request.URL.Path, "/v1beta/openai/models") ||
			strings.HasPrefix(c.Request.URL.Path, "/v1alpha/models") ||
			strings.HasPrefix(c.Request.URL.Path, "/v1/models/") {
			skKey := c.Query("key")
			if skKey != "" {
				c.Request.Header.Set("Authorization", "Bearer "+skKey)
			}
			// 从 x-goog-api-key header 中获取 key
			xGoogKey := c.Request.Header.Get("x-goog-api-key")
			if xGoogKey != "" {
				c.Request.Header.Set("Authorization", "Bearer "+xGoogKey)
			}
		}

		// Flux API 从 x-key header 中获取 key
		// 支持 /flux/ 路径及视频放大的 BFL 原生路径。
		if strings.HasPrefix(c.Request.URL.Path, "/flux/") || c.Request.URL.Path == "/v1/flux-tools/video-upscale-v1" {
			xKey := c.Request.Header.Get("x-key")
			if xKey != "" {
				c.Request.Header.Set("Authorization", "Bearer "+xKey)
			}
		}
		key := c.Request.Header.Get("Authorization")
		parts := make([]string, 0)
		key = strings.TrimPrefix(key, "Bearer ")
		if key == "" || key == "midjourney-proxy" {
			key = c.Request.Header.Get("mj-api-secret")
			key = strings.TrimPrefix(key, "Bearer ")
			key = strings.TrimPrefix(key, "sk-")
			parts = strings.Split(key, "-")
			key = parts[0]
		} else {
			key = strings.TrimPrefix(key, "sk-")
			parts = strings.Split(key, "-")
			key = parts[0]
		}
		token, err := model.ValidateUserToken(key)
		if err != nil {
			abortWithMessage(c, http.StatusUnauthorized, err.Error())
			return
		}
		userEnabled, err := model.CacheIsUserEnabled(token.UserId)
		if err != nil {
			abortWithMessage(c, http.StatusInternalServerError, err.Error())
			return
		}
		if !userEnabled {
			abortWithMessage(c, http.StatusForbidden, "User has been banned")
			return
		}
		c.Set("id", token.UserId)
		c.Set("token_id", token.Id)
		c.Set("token_name", token.Name)
		c.Set("username", model.GetUsernameById(token.UserId))
		if len(parts) > 1 {
			if model.IsAdmin(token.UserId) {
				c.Set("specific_channel_id", parts[1])
			} else {
				abortWithMessage(c, http.StatusForbidden, "Ordinary users do not support designated channels")
				return
			}
		}
		c.Next()
	}
}

func CryptCallbackAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		signature := c.Request.Header.Get("x-ca-signature")
		url := "https://" + c.Request.Host + c.Request.URL.String()
		err := model.VerifyCryptCallbackSignature(url, signature)
		if err != nil {
			logger.Error(c.Request.Context(), "crypt callback signature verification failed: "+err.Error())
			abortWithMessage(c, http.StatusUnauthorized, err.Error())
			return
		}
		c.Next()
	}
}
