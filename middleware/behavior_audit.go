package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/common/logger"
	"github.com/songquanpeng/one-api/model"
)

// bodySizeLimit 请求体采集上限（超出则放弃采集 body，仍记录行为）
const auditBodySizeLimit = 64 * 1024

// BehaviorAudit 用户行为审计兜底中间件
// 仅记录有副作用的请求（POST/PUT/PATCH/DELETE）与登录/登出等认证请求。
func BehaviorAudit() gin.HandlerFunc {
	return func(c *gin.Context) {
		ev := auditlog.Init(c)
		method := c.Request.Method
		path := c.Request.URL.Path

		// 是否属于需要审计的行为
		shouldAudit := method == http.MethodPost || method == http.MethodPut ||
			method == http.MethodPatch || method == http.MethodDelete || strings.HasPrefix(path, "/api/user/login") || path == "/api/user/logout"

		if !shouldAudit {
			auditlog.Skip(c)
			c.Next()
			return
		}

		// 预读请求体（用于登录用户名、批量删除 ids 等），并恢复
		var body []byte
		if c.Request.Body != nil && method != http.MethodGet {
			if c.Request.ContentLength == 0 || (c.Request.ContentLength > 0 && c.Request.ContentLength <= auditBodySizeLimit) {
				b, err := io.ReadAll(io.LimitReader(c.Request.Body, auditBodySizeLimit+1))
				if err == nil {
					if len(b) <= auditBodySizeLimit {
						body = b
					}
					c.Request.Body = io.NopCloser(bytes.NewReader(b))
				}
			}
		}

		// 默认 action 根据 method + path 生成
		ev.Action = defaultAuditAction(method, path)

		c.Next()

		if ev.Skip {
			return
		}
		status := c.Writer.Status()
		success := status < 400
		if ev.Success != nil {
			success = *ev.Success
		}

		userId := ev.UserId
		username := ev.Username
		role := 0
		if id := c.GetInt("id"); id > 0 {
			if userId == 0 {
				userId = id
			}
			if u := c.GetString("username"); u != "" && username == "" {
				username = u
			}
			role = c.GetInt("role")
		}

		// 合并语义详情与脱敏后的请求体
		detail := map[string]any{}
		if len(body) > 0 {
			var parsed any
			if err := json.Unmarshal(body, &parsed); err == nil {
				if m, ok := parsed.(map[string]any); ok {
					for k, v := range m {
						detail[k] = v
					}
				} else {
					detail["request_body"] = parsed
				}
			} else {
				// 非 JSON 请求体（如表单）不记录原文，避免泄露密码
			}
		}
		for k, v := range ev.Detail {
			detail[k] = v
		}
		// 登录失败时尝试从请求体提取用户名（不记录密码）
		if username == "" {
			if u, ok := detail["username"].(string); ok && u != "" {
				username = u
			} else if u, ok := detail["email"].(string); ok && u != "" {
				username = u
			}
		}
		// 登录场景强制剔除密码等敏感字段
		delete(detail, "password")
		sanitized := auditlog.SanitizeJSON(detail, 0)
		if len(sanitized) > 8192 {
			sanitized = sanitized[:8192] + "...(truncated)"
		}

		resourceId := ev.ResourceId
		if resourceId == "" {
			resourceId = c.Param("id")
		}
		requestId := c.GetString(logger.RequestIdKey)
		if requestId == "" {
			requestId = c.GetHeader(logger.RequestIdKey)
		}

		model.RecordUserAudit(&model.UserAuditLog{
			UserId:       userId,
			Username:     username,
			ActorRole:    role,
			Action:       ev.Action,
			ResourceType: ev.ResourceType,
			ResourceId:   resourceId,
			Method:       method,
			Path:         c.FullPath(),
			StatusCode:   status,
			Success:      success,
			ClientIP:     c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			RequestId:    requestId,
			Detail:       sanitized,
		})
	}
}

// defaultAuditAction 依据 method 与路径生成默认 action
func defaultAuditAction(method, path string) string {
	resource := "unknown"
	segments := strings.Split(strings.Trim(path, "/"), "/")
	// 找 /api/<resource>
	for i, s := range segments {
		if s == "api" && i+1 < len(segments) {
			resource = segments[i+1]
			break
		}
	}
	// 特殊路径
	if strings.HasPrefix(path, "/api/user/login") {
		return "auth.login"
	}
	if strings.HasPrefix(path, "/api/user/register") {
		return "auth.register"
	}
	if strings.HasPrefix(path, "/api/user/logout") {
		return "auth.logout"
	}
	if strings.HasPrefix(path, "/api/user/reset") {
		return "auth.reset_password"
	}
	switch method {
	case http.MethodPost:
		return resource + ".create"
	case http.MethodPut, http.MethodPatch:
		return resource + ".update"
	case http.MethodDelete:
		return resource + ".delete"
	}
	return resource + ".action"
}
