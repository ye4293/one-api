package audit

import (
	"net/http"
	"testing"
)

func TestRedactHeaders(t *testing.T) {
	cfg := loadConfig()
	h := http.Header{}
	h.Set("Authorization", "Bearer sk-secret")
	h.Set("Content-Type", "application/json")
	h.Set("X-Api-Key", "abc123")
	out := redactHeaders(h, cfg.redactSet)
	if out["Authorization"][0] != redactedValue {
		t.Errorf("Authorization 应被脱敏, got %v", out["Authorization"])
	}
	if out["X-Api-Key"][0] != redactedValue {
		t.Errorf("X-Api-Key 应被脱敏（大小写不敏感）")
	}
	if out["Content-Type"][0] != "application/json" {
		t.Errorf("Content-Type 不应被脱敏")
	}
}

func TestHeadersToJSON(t *testing.T) {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	s := headersToJSON(h)
	if s == "" || s[0] != '{' {
		t.Errorf("应返回 JSON 对象字符串, got %q", s)
	}
}

func TestRedactGeminiHeadersWithoutConfiguredRule(t *testing.T) {
	for _, name := range []string{"x-goog-api-key", "X-Goog-Api-Key", "X-GOOG-API-KEY"} {
		t.Run(name, func(t *testing.T) {
			h := http.Header{name: {"synthetic-gemini-key", "second-key"}, "Content-Type": {"application/json"}}
			out := redactHeaders(h, nil)
			if len(out[name]) != 1 || out[name][0] != redactedValue {
				t.Fatal("未配置 Gemini 请求头时也必须脱敏所有值")
			}
			if h[name][0] != "synthetic-gemini-key" || len(h[name]) != 2 {
				t.Fatal("脱敏不能修改上游实际使用的鉴权头")
			}
			if out.Get("Content-Type") != "application/json" {
				t.Fatal("非敏感请求头应保留")
			}
		})
	}
}

func TestRedactStoredHeadersInvalidData(t *testing.T) {
	for _, raw := range []string{`{"x-goog-api-key":["synthetic-key"]`, `{"x-goog-api-key":"synthetic-key"}`, `null`} {
		if got := redactStoredHeaders(raw, nil); got != "{}" {
			t.Fatal("历史请求头无法解析或为空时应返回空对象")
		}
	}
	if got := redactStoredHeaders("", nil); got != "" {
		t.Fatal("缺失的历史请求头应保持为空")
	}
}
