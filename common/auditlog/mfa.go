package auditlog

import (
	"encoding/json"
	"io"
	"regexp"
	"strings"
)

var mfaKeyNormalizer = strings.NewReplacer("_", "", "-", "", " ", "")

// IsMFAKey 识别验证码、绑定密钥和恢复凭据；这些字段必须完整打码。
func IsMFAKey(key string) bool {
	switch strings.TrimPrefix(mfaKeyNormalizer.Replace(strings.ToLower(strings.TrimSpace(key))), "x") {
	case "mfa", "totp", "otp", "totpcode", "mfacode", "otpcode", "totpsecret", "mfasecret", "otpsecret",
		"totpkey", "mfakey", "otpkey", "totptoken", "mfatoken", "otptoken", "secret",
		"recoverycode", "recoverycodes", "backupcode", "backupcodes", "provisioningurl", "mfaprovisioningurl",
		"otpauthurl", "otpauthuri", "totpuri", "otpuri":
		return true
	}
	return false
}

var mfaTextField = regexp.MustCompile(`(?i)((?:"|')?(?:(?:totp|mfa|otp)[_-]?(?:code|secret|token|key)|(?:recovery|backup)[_-]?codes?|provisioning[_-]?url|otpauth[_-]?(?:url|uri)|secret)(?:"|')?\s*[:=]\s*)(?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^\s,;&}\]]+)`)
var mfaProvisioningURL = regexp.MustCompile(`(?i)otpauth(?:://|%3a%2f%2f)[^\s"'<>\\]*`)
var mfaMarker = regexp.MustCompile(`(?i)totp|mfa|otp|secret|recovery|backup|provisioning`)

// RedactMFA 脱敏日志中的 JSON、嵌套 JSON、键值文本和绑定地址，不保留凭据首尾。
func RedactMFA(raw string) string {
	if !mfaMarker.MatchString(raw) {
		return raw
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) == nil && decoder.Decode(new(any)) == io.EOF {
		if data, err := json.Marshal(redactMFAValue(value)); err == nil {
			return string(data)
		}
	}
	// 截断或损坏的 JSON 无法可靠定位字段边界，整体隐藏以避免遗漏数组或嵌套凭据。
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return "***"
	}
	return redactMFAText(raw)
}

func redactMFAValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if IsMFAKey(key) {
				v[key] = "***"
			} else {
				v[key] = redactMFAValue(item)
			}
		}
	case []any:
		for i, item := range v {
			v[i] = redactMFAValue(item)
		}
	case string:
		return RedactMFA(v)
	}
	return value
}

func redactMFAText(raw string) string {
	raw = mfaTextField.ReplaceAllString(raw, `${1}"***"`)
	return mfaProvisioningURL.ReplaceAllString(raw, "***")
}
