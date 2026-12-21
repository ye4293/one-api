package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestBehaviorAuditRedactsMFAWithoutChangingRequest(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB; _ = connection.Close() })
	if err := db.AutoMigrate(&model.UserAuditLog{}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/user/login", "/api/user/reauth", "/api/user/mfa/enable", "/api/user/mfa/verify"} {
		for _, status := range []int{http.StatusOK, http.StatusForbidden} {
			r := gin.New()
			r.Use(BehaviorAudit())
			r.POST(path, func(c *gin.Context) {
				var body map[string]any
				if err := c.ShouldBindJSON(&body); err != nil || body["totp_code"] != "654321" {
					t.Fatal("脱敏不得改变认证处理器收到的原始验证码")
				}
				auditlog.SetDetail(c, map[string]any{"binding": map[string]any{"totpSecret": "synthetic-mfa-secret"}})
				c.Status(status)
			})
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"username":"mfa-test","password":"test-only-password","totp_code":"654321"}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			var record model.UserAuditLog
			if err := db.Last(&record).Error; err != nil {
				t.Fatal(err)
			}
			if strings.Contains(record.Detail, "654321") || strings.Contains(record.Detail, "synthetic-mfa-secret") || strings.Contains(record.Detail, "test-only-password") {
				t.Fatal("成功和失败的认证请求均不得写入 MFA 明文")
			}
			var detail map[string]any
			if err := json.Unmarshal([]byte(record.Detail), &detail); err != nil || detail["totp_code"] != "***" || detail["username"] != "mfa-test" {
				t.Fatal("行为日志应保留用户名和完整打码的 MFA 字段")
			}
			if record.StatusCode != status || record.Success != (status < 400) {
				t.Fatal("脱敏不得改变日志中的操作结果")
			}
		}
	}
}
