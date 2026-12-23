package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/blacklist"
	"github.com/songquanpeng/one-api/common/logger"
	"github.com/songquanpeng/one-api/model"
)

// SessionCookieName 是会话 Cookie 名，Cookie 内只放随机会话 token。
const SessionCookieName = "oneapi_sid"

// sessionTokenFromRequest 优先 Bearer 头（前端/API），其次会话 Cookie。
func sessionTokenFromRequest(c *gin.Context) string {
	if auth := c.GetHeader("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	if cookie, err := c.Cookie(SessionCookieName); err == nil && cookie != "" {
		return cookie
	}
	return ""
}

// resolveManagementSession 只从服务端会话表还原身份；状态、权限、过期均实时校验。
func resolveManagementSession(c *gin.Context) (*model.User, *model.UserSession) {
	token := sessionTokenFromRequest(c)
	if token == "" {
		return nil, nil
	}
	session, user, err := model.ValidateUserSession(token, false)
	if err != nil || user.Status != common.UserStatusEnabled || blacklist.IsUserBanned(user.Id) {
		return nil, nil
	}
	c.Set("session_id", session.Id)
	return user, session
}

func resolveManagementUser(c *gin.Context) *model.User {
	user, _ := resolveManagementSession(c)
	return user
}

func authHelper(c *gin.Context, minRole int) {
	// 访问密钥（ezk_ 前缀）走独立校验：IP 白名单 + 路由 scope，不回退到会话认证。
	if plain, ok := apiAccessKeyFromRequest(c); ok {
		user, key, status, message := authenticateApiAccessKey(c, plain)
		if user == nil {
			c.JSON(status, gin.H{"success": false, "message": message})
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
		c.Set(ApiAccessKeyIdKey, key.Id)
		c.Set("username", user.Username)
		c.Set("role", user.Role)
		c.Set("id", user.Id)
		c.Next()
		return
	}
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
		// 访问密钥不用于可选认证的公开接口，按匿名处理。
		if _, ok := apiAccessKeyFromRequest(c); ok {
			c.Next()
			return
		}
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

		// Responses API 兼容 x-api-key 头（仅当未提供 Authorization 时回退）
		if strings.HasPrefix(c.Request.URL.Path, "/v1/responses") {
			if c.Request.Header.Get("Authorization") == "" {
				xApiKey := c.Request.Header.Get("x-api-key")
				if xApiKey != "" {
					c.Request.Header.Set("Authorization", "Bearer "+xApiKey)
				}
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
