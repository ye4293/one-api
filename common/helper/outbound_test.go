package helper

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateOutboundURL(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_UPSTREAM", "false")
	blocked := []string{
		"http://127.0.0.1:3000",
		"http://localhost:8080",
		"http://169.254.169.254/latest/api/token#",
		"http://172.31.8.28:30370/login",
		"http://10.0.0.5/x",
		"http://192.168.1.1/x",
		"http://[::1]:3000",
		"http://100.64.0.1/x",
		"file:///etc/passwd",
		"http://foo.local/x",
	}
	for _, raw := range blocked {
		if err := ValidateOutboundURL(raw); err == nil {
			t.Fatalf("应当拒绝 %s", raw)
		}
	}
	allowed := []string{
		"",
		"https://api.openai.com/v1",
		"https://8.8.8.8/x",
	}
	for _, raw := range allowed {
		if err := ValidateOutboundURL(raw); err != nil {
			t.Fatalf("不应拒绝 %s: %v", raw, err)
		}
	}
}

func TestValidateOutboundURLAllowPrivateSwitch(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_UPSTREAM", "true")
	if err := ValidateOutboundURL("http://127.0.0.1:3000"); err != nil {
		t.Fatalf("开启开关后应放行内网地址: %v", err)
	}
}

func TestSafeHTTPClientBlocksLoopback(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_UPSTREAM", "false")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := NewSafeHTTPClient(2 * 1e9)
	if _, err := client.Get(server.URL); err == nil {
		t.Fatal("安全客户端应阻止访问回环地址")
	} else if !strings.Contains(err.Error(), "禁止访问") {
		t.Fatalf("错误信息应说明原因: %v", err)
	}
}
