package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestApplicationAndAccessLogsRedactMFA(t *testing.T) {
	var output bytes.Buffer
	oldWriter, oldErrorWriter := gin.DefaultWriter, gin.DefaultErrorWriter
	oldAccessWriter, oldWorking := accessWriter, setupLogWorking
	gin.DefaultWriter, gin.DefaultErrorWriter, accessWriter = &output, &output, &output
	setupLogWorking = true
	t.Cleanup(func() {
		gin.DefaultWriter, gin.DefaultErrorWriter = oldWriter, oldErrorWriter
		accessWriter, setupLogWorking = oldAccessWriter, oldWorking
	})
	SysLog(`{"totp_code":"654321"}`)
	Error(context.Background(), "totpSecret=synthetic-mfa-secret")
	WriteAccessLog([]byte("{\"path\":\"/api/user/reauth?totp_code=654321&secret=synthetic-mfa-secret\",\"status\":403}\n"))
	if strings.Contains(output.String(), "654321") || strings.Contains(output.String(), "synthetic-mfa-secret") {
		t.Fatal("应用日志和访问日志不得包含 MFA 明文")
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 3 {
		t.Fatal("日志条目和换行应保留")
	}
	for _, line := range lines {
		if !json.Valid([]byte(line)) {
			t.Fatal("脱敏日志必须保留有效 JSON")
		}
	}
}

func TestFrameworkRecoveryLogsRedactMFA(t *testing.T) {
	var output bytes.Buffer
	r := gin.New()
	r.Use(gin.RecoveryWithWriter(RedactMFAWriter(&output)))
	r.POST("/api/user/reauth", func(c *gin.Context) {
		panic(map[string]string{"totp_code": "654321", "totp_secret": "synthetic-mfa-secret"})
	})
	req := httptest.NewRequest(http.MethodPost, "/api/user/reauth", nil)
	req.Header.Set("X-Totp-Code", "654321")
	req.Header.Set("X-Mfa-Secret", "synthetic-mfa-secret")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError || output.Len() == 0 {
		t.Fatal("异常恢复必须继续返回 500 并记录诊断信息")
	}
	if strings.Contains(output.String(), "654321") || strings.Contains(output.String(), "synthetic-mfa-secret") {
		t.Fatal("框架异常日志中的请求头和异常内容不得泄露 MFA")
	}
}
