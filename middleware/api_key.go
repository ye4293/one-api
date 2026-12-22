package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/common/blacklist"
	"github.com/songquanpeng/one-api/common/logger"
	"github.com/songquanpeng/one-api/model"
)

// ApiAccessKeyIdKey 上下文中访问密钥 id；>0 表示本次请求由访问密钥认证。
const ApiAccessKeyIdKey = "api_key_id"

// apiAccessKeyRoutes 访问密钥可调用的接口白名单（方法 + gin FullPath → scope）。
// 不在表内的路由一律拒绝；新增接口必须显式登记，router 包测试会校验条目真实存在。
var apiAccessKeyRoutes = map[string]string{
	// 渠道只读
	"GET /api/channel/":       model.ScopeChannelRead,
	"GET /api/channel/search": model.ScopeChannelRead,
	"GET /api/channel/:id":    model.ScopeChannelRead,
	"GET /api/channel/types":  model.ScopeChannelRead,
	"GET /api/channel/models": model.ScopeChannelRead,
	// 渠道创建、修改、手动禁用、测试、拉取上游模型（不含删除、批量启用）
	"POST /api/channel/":                model.ScopeChannelWrite,
	"PUT /api/channel/":                 model.ScopeChannelWrite,
	"POST /api/channel/disabled":        model.ScopeChannelWrite,
	"POST /api/channel/test/:id":        model.ScopeChannelWrite,
	"POST /api/channel/fetch_models":    model.ScopeChannelWrite,
	"GET /api/channel/fetch_models/:id": model.ScopeChannelWrite,
	// 全站用量（可按 channel 参数筛选单个渠道）
	"GET /api/log/":            model.ScopeUsageRead,
	"GET /api/log/search":      model.ScopeUsageRead,
	"GET /api/log/stat":        model.ScopeUsageRead,
	"GET /api/dashboard/":      model.ScopeUsageRead,
	"GET /api/dashboard/graph": model.ScopeUsageRead,
}

// ApiAccessKeyRoutes 返回白名单副本，供路由一致性测试使用。
func ApiAccessKeyRoutes() map[string]string {
	out := make(map[string]string, len(apiAccessKeyRoutes))
	for k, v := range apiAccessKeyRoutes {
		out[k] = v
	}
	return out
}

// apiAccessKeyFromRequest 只从 Authorization 头识别访问密钥，Cookie 中的值不被当作密钥。
func apiAccessKeyFromRequest(c *gin.Context) (string, bool) {
	auth := c.GetHeader("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return "", false
	}
	token := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	if !strings.HasPrefix(token, model.ApiAccessKeyPrefix) {
		return "", false
	}
	return token, true
}

// authenticateApiAccessKey 依次校验密钥、所属用户、IP 白名单与路由 scope。
// 失败时返回 HTTP 状态码与对外提示；具体原因只写服务端日志，避免被探测。
func authenticateApiAccessKey(c *gin.Context, plain string) (*model.User, *model.ApiAccessKey, int, string) {
	const unauthorized = "Not authorized for this operation, account or credentials are invalid"
	key, user, err := model.ValidateApiAccessKey(plain)
	if err != nil {
		return nil, nil, http.StatusUnauthorized, unauthorized
	}
	if blacklist.IsUserBanned(user.Id) {
		return nil, nil, http.StatusUnauthorized, unauthorized
	}
	ip := TrustedClientIP(c)
	if !key.AllowsIP(ip) {
		ipStr := "<unknown>"
		if ip != nil {
			ipStr = ip.String()
		}
		logger.Warnf(c.Request.Context(), "access key %s rejected: ip %s not in allowlist", key.KeyPrefix, ipStr)
		return nil, nil, http.StatusUnauthorized, unauthorized
	}
	scope, ok := apiAccessKeyRoutes[c.Request.Method+" "+c.FullPath()]
	if !ok || !key.HasScope(scope) {
		logger.Warnf(c.Request.Context(), "access key %s rejected: %s %s not permitted", key.KeyPrefix, c.Request.Method, c.FullPath())
		return nil, nil, http.StatusForbidden, "该访问密钥无权调用此接口"
	}
	model.TouchApiAccessKey(key, ip.String())
	auditlog.SetDetail(c, map[string]any{
		"auth_via":          "api_access_key",
		"api_key_id":        key.Id,
		"api_key_prefix":    key.KeyPrefix,
		"api_key_client_ip": ip.String(),
	})
	return user, key, 0, ""
}
