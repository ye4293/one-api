package auditlog

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSanitizeMFAFieldsCompletely(t *testing.T) {
	for _, key := range []string{"totp_code", "totpCode", "MFA-Code", "otp_code", "totp_secret", "mfaSecret", "secret", "recovery_codes", "backupCodes", "provisioning_url", "otpauthUri", "X-MFA-Code"} {
		t.Run(key, func(t *testing.T) {
			for _, value := range []any{"synthetic-mfa-secret-123456", 654321, []any{"first-backup-code", "second-backup-code"}, map[string]any{"code": "654321"}} {
				result := Sanitize(map[string]any{key: value, "totp_enabled": true, "status_code": 200}).(map[string]any)
				if result[key] != "***" {
					t.Fatalf("MFA 字段 %s 必须完整打码", key)
				}
				if result["totp_enabled"] != true || result["status_code"] != 200 {
					t.Fatal("应保留非凭据的验证状态与状态码")
				}
			}
			result := Sanitize(map[string]string{key: "synthetic-mfa-secret"}).(map[string]any)
			if result[key] != "***" {
				t.Fatal("字符串映射中的 MFA 字段也必须完整打码")
			}
		})
	}
}

func TestRedactMFAInNestedJSONAndText(t *testing.T) {
	for _, raw := range []string{
		`{"context":{"totpCode":"654321"},"items":[{"totp_secret":"synthetic-mfa-secret"}],"enabled":true}`,
		`{"detail":"{\"totp_code\":\"654321\",\"secret\":\"synthetic-mfa-secret\"}"}`,
		`{"recovery_codes":["synthetic-mfa-secret","654321"]}`,
		`totpCode=654321 secret='synthetic-mfa-secret'`,
		`{"totp_code":"654321","secret":"synthetic-mfa-secret"`,
		`{"recovery_codes":["synthetic-mfa-secret","654321"`,
		`扫码地址 otpauth://totp/test?secret=synthetic-mfa-secret&issuer=test`,
		`otpauth%3A%2F%2Ftotp%2Ftest%3Fsecret%3Dsynthetic-mfa-secret`,
	} {
		redacted := RedactMFA(raw)
		for _, secret := range []string{"654321", "synthetic-mfa-secret", "otpauth://", "otpauth%3A"} {
			if strings.Contains(redacted, secret) {
				t.Fatal("JSON、嵌套日志、文本和绑定地址不得保留 MFA 明文")
			}
		}
		if json.Valid([]byte(raw)) && !json.Valid([]byte(redacted)) {
			t.Fatal("有效 JSON 脱敏后仍应可解析")
		}
		if again := RedactMFA(redacted); again != redacted {
			t.Fatal("重复脱敏应保持稳定")
		}
	}
	if result := RedactMFA(`{"model":"gpt-4","totp_enabled":true,"status_code":200}`); !strings.Contains(result, `"totp_enabled":true`) || !strings.Contains(result, `"model":"gpt-4"`) {
		t.Fatal("普通业务信息应保持可用")
	}
	if result := RedactMFA(`{"totp_code":"654321","request_id":9007199254740993}`); !strings.Contains(result, "9007199254740993") {
		t.Fatal("脱敏不能改变大整数标识符的精度")
	}
}
