package audit

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/songquanpeng/one-api/common/auditlog"
)

const redactedValue = "***REDACTED***"

func redactHeaders(h http.Header, redactSet map[string]struct{}) http.Header {
	out := http.Header{}
	for k, vs := range h {
		name := strings.ToLower(k)
		_, configured := redactSet[name]
		// Gemini 鉴权头必须脱敏，避免自定义配置遗漏渠道密钥。
		if configured || name == "x-goog-api-key" || auditlog.IsMFAKey(name) {
			out[k] = []string{redactedValue}
			continue
		}
		cp := make([]string, len(vs))
		copy(cp, vs)
		for i := range cp {
			cp[i] = auditlog.RedactMFA(cp[i])
		}
		out[k] = cp
	}
	return out
}

func redactStoredHeaders(raw string, redactSet map[string]struct{}) string {
	if raw == "" {
		return ""
	}
	var headers http.Header
	if err := json.Unmarshal([]byte(raw), &headers); err != nil {
		// 无法解析时不回退到原文，避免返回未经脱敏的历史请求头。
		return "{}"
	}
	return headersToJSON(redactHeaders(headers, redactSet))
}

func headersToJSON(h http.Header) string {
	b, err := json.Marshal(h)
	if err != nil {
		return "{}"
	}
	return string(b)
}
