package audit

import (
	"net/http"
	"strings"
	"testing"
)

func TestMFAHeadersAndSerializedAuditRedacted(t *testing.T) {
	headers := http.Header{"X-Totp-Code": {"654321"}, "X-Mfa-Secret": {"synthetic-mfa-secret"}, "Content-Type": {"application/json"}}
	redacted := redactHeaders(headers, nil)
	if redacted.Get("X-Totp-Code") != redactedValue || redacted.Get("X-Mfa-Secret") != redactedValue || redacted.Get("Content-Type") != "application/json" {
		t.Fatal("MFA 请求头必须强制打码并保留普通请求头")
	}
	if headers.Get("X-Totp-Code") != "654321" {
		t.Fatal("脱敏不得修改实际请求头")
	}
	line := toNDJSONLine(&AuditRecord{
		OriginalReqBody:  `{"totp_code":"654321"}`,
		ConvertedReqBody: `{"totpSecret":"synthetic-mfa-secret"}`,
		UpstreamResponse: `{"secret":"synthetic-mfa-secret"}`,
		ClientResponse:   `{"provisioning_url":"otpauth://totp/test?secret=synthetic-mfa-secret"}`,
	})
	if strings.Contains(line, "654321") || strings.Contains(line, "synthetic-mfa-secret") || strings.Contains(line, "otpauth://") {
		t.Fatal("请求与响应审计最终序列化不得包含 MFA 明文")
	}
}
