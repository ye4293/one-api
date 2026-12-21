package auditlog

import (
	"encoding/json"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	ctxKeyEvent       = "auditlog_event"
	ctxKeyAction      = "auditlog_action"
	ctxKeyResourceTyp = "auditlog_resource_type"
	ctxKeyResourceID  = "auditlog_resource_id"
	ctxKeySuccess     = "auditlog_success"
	ctxKeyDetail      = "auditlog_detail"
	ctxKeyUserId      = "auditlog_user_id"
	ctxKeyUsername    = "auditlog_username"
	ctxKeySkip        = "auditlog_skip"
)

// Event 中间件在处理完请求后读取的行为审计事件（由 handler 填充）
type Event struct {
	Action       string
	ResourceType string
	ResourceId   string
	UserId       int
	Username     string
	Success      *bool
	Detail       map[string]any
	Skip         bool
}

// Get 取出当前请求的事件对象
func Get(c *gin.Context) *Event {
	v, ok := c.Get(ctxKeyEvent)
	if !ok {
		return nil
	}
	if ev, ok := v.(*Event); ok {
		return ev
	}
	return nil
}

// Init 由中间件调用，初始化事件对象
func Init(c *gin.Context) *Event {
	ev := &Event{}
	c.Set(ctxKeyEvent, ev)
	return ev
}

// SetAction 设置语义化 action，如 channel.create
func SetAction(c *gin.Context, action string) {
	if ev := Get(c); ev != nil {
		ev.Action = action
	}
}

// SetResource 设置操作对象
func SetResource(c *gin.Context, resourceType, resourceId string) {
	if ev := Get(c); ev != nil {
		ev.ResourceType = resourceType
		ev.ResourceId = resourceId
	}
}

// SetResourceId 仅设置资源 id
func SetResourceId(c *gin.Context, resourceId string) {
	if ev := Get(c); ev != nil {
		ev.ResourceId = resourceId
	}
}

// SetActor 设置操作者（用于登录成功/失败等中间件拿不到身份的入口）
func SetActor(c *gin.Context, userId int, username string) {
	if ev := Get(c); ev != nil {
		ev.UserId = userId
		ev.Username = username
	}
}

// SetSuccess 显式设置成功与否
func SetSuccess(c *gin.Context, success bool) {
	if ev := Get(c); ev != nil {
		ev.Success = &success
	}
}

// SetDetail 附加语义化详情（会与请求体合并并脱敏）
func SetDetail(c *gin.Context, detail map[string]any) {
	if ev := Get(c); ev != nil {
		if ev.Detail == nil {
			ev.Detail = map[string]any{}
		}
		for k, v := range detail {
			ev.Detail[k] = v
		}
	}
}

// Skip 表示该请求不记录（如健康检查、流式上传）
func Skip(c *gin.Context) {
	if ev := Get(c); ev != nil {
		ev.Skip = true
	}
}

var sensitiveKeys = map[string]bool{
	"password":        true,
	"passwd":          true,
	"pwd":             true,
	"key":             true,
	"keys":            true,
	"api_key":         true,
	"apikey":          true,
	"api-key":         true,
	"access_token":    true,
	"accesstoken":     true,
	"token":           true,
	"secret":          true,
	"authorization":   true,
	"cookie":          true,
	"client_secret":   true,
	"header_override": true,
	"headeroverride":  true,
	"private_key":     true,
}

// IsSensitiveKey 判断字段名是否为敏感字段
func IsSensitiveKey(k string) bool {
	return IsMFAKey(k) || sensitiveKeys[strings.ToLower(strings.TrimSpace(k))]
}

// MaskSecret 保留首尾少量字符，中间用 *** 替代
func MaskSecret(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "***"
	}
	return s[:4] + "***" + s[len(s)-4:]
}

// Sanitize 递归脱敏 map/slice 中的敏感字段，并截断过长字符串
func Sanitize(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			if IsMFAKey(k) {
				out[k] = "***"
				continue
			}
			if IsSensitiveKey(k) {
				out[k] = maskAny(item)
				continue
			}
			out[k] = Sanitize(item)
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(val))
		for k, item := range val {
			if IsMFAKey(k) {
				out[k] = "***"
				continue
			}
			if IsSensitiveKey(k) {
				out[k] = MaskSecret(item)
				continue
			}
			out[k] = truncate(RedactMFA(item))
		}
		return out
	case []any:
		out := make([]any, 0, len(val))
		for _, item := range val {
			out = append(out, Sanitize(item))
		}
		return out
	case string:
		return truncate(RedactMFA(val))
	default:
		return v
	}
}

func maskAny(v any) any {
	switch val := v.(type) {
	case string:
		// 多行 key（渠道多 key）逐行打码
		if strings.Contains(val, "\n") {
			parts := strings.Split(val, "\n")
			for i := range parts {
				parts[i] = MaskSecret(parts[i])
			}
			return truncate(strings.Join(parts, "\n"))
		}
		return MaskSecret(val)
	default:
		return "***"
	}
}

const maxStringLen = 1024

func truncate(s string) string {
	if len(s) <= maxStringLen {
		return s
	}
	return s[:maxStringLen] + "...(truncated)"
}

// SanitizeJSON 将任意值转为脱敏后的 JSON 字符串，最大长度 maxLen
func SanitizeJSON(v any, maxLen int) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(Sanitize(v))
	if err != nil {
		return ""
	}
	if maxLen > 0 && len(b) > maxLen {
		return string(b[:maxLen]) + "...(truncated)"
	}
	return string(b)
}
