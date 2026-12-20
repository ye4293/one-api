package controller

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/common/config"
	"github.com/songquanpeng/one-api/middleware"
	"github.com/songquanpeng/one-api/model"
)

// testTOTPCode 与 common.VerifyTOTP 相同的 TOTP 算法，用于在测试中生成当前时间窗动态码。
func testTOTPCode(secret string) string {
	s := strings.ToUpper(strings.TrimSpace(secret))
	s = strings.TrimRight(s, "=")
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
	if err != nil {
		return ""
	}
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, uint64(time.Now().Unix()/30))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset])&0x7f)<<24 |
		(uint32(sum[offset+1])&0xff)<<16 |
		(uint32(sum[offset+2])&0xff)<<8 |
		(uint32(sum[offset+3]) & 0xff)
	return fmt.Sprintf("%06d", value%1000000)
}

func loginStepUpTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(sessions.Sessions("security-test", cookie.NewStore([]byte("test-only-security-signing-key-1234"))))
	r.Use(func(c *gin.Context) {
		auditlog.Init(c)
		c.Next()
	})
	r.POST("/login", Login)
	sensitive := r.Group("/sensitive")
	sensitive.Use(middleware.AdminAuth(), middleware.RequireStepUpForWrite())
	sensitive.DELETE("/:id", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"success": true})
	})
	return r
}

func postLogin(t *testing.T, r *gin.Engine, username, password, totpCode string) (*httptest.ResponseRecorder, struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		SessionToken string `json:"session_token"`
		MFARequired  bool   `json:"mfa_required"`
	} `json:"data"`
}) {
	t.Helper()
	body := fmt.Sprintf(`{"username":%q,"password":%q,"totp_code":%q}`, username, password, totpCode)
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var resp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    struct {
			SessionToken string `json:"session_token"`
			MFARequired  bool   `json:"mfa_required"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析登录响应失败: %v %s", err, w.Body.String())
	}
	return w, resp
}

// 已完成密码 + TOTP 强认证的正式登录会话应直接开启 step-up 窗口，
// 否则登录后第一个敏感写操作就会 403 reauth_needed。
func TestLoginOpensStepUpWindowAfterMFALogin(t *testing.T) {
	db := socialSecurityDB(t)
	oldPwdLogin := config.PasswordLoginEnabled
	config.PasswordLoginEnabled = true
	t.Cleanup(func() { config.PasswordLoginEnabled = oldPwdLogin })

	secret, err := common.GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	hash, err := common.Password2Hash("password123")
	if err != nil {
		t.Fatal(err)
	}
	admin := model.User{
		Id: 11, Username: "admin", Password: hash,
		Role: common.RoleAdminUser, Status: common.UserStatusEnabled,
		TotpSecret: secret, TotpEnabled: true,
	}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}

	r := loginStepUpTestRouter()
	_, resp := postLogin(t, r, "admin", "password123", testTOTPCode(secret))
	if !resp.Success || resp.Data.SessionToken == "" {
		t.Fatalf("管理员密码+TOTP 登录应成功: %+v", resp)
	}
	if resp.Data.MFARequired {
		t.Fatal("已通过 TOTP 校验的会话不应标记 mfa_required")
	}

	var sess model.UserSession
	if err := db.Where("user_id = ?", admin.Id).First(&sess).Error; err != nil {
		t.Fatal(err)
	}
	if sess.StepUpAt == 0 {
		t.Fatal("MFA 登录后的正式会话应开启 step-up 窗口")
	}

	del := httptest.NewRequest(http.MethodDelete, "/sensitive/1", nil)
	del.Header.Set("Authorization", "Bearer "+resp.Data.SessionToken)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, del)
	if w.Code != http.StatusOK {
		t.Fatalf("登录后首个敏感写操作应直接通过，得到 %d %s", w.Code, w.Body.String())
	}
}

// 管理员尚未绑定 MFA 时只能拿到 pending 会话，不开启 step-up 窗口。
func TestLoginPendingMFADoesNotOpenStepUpWindow(t *testing.T) {
	db := socialSecurityDB(t)
	oldPwdLogin := config.PasswordLoginEnabled
	config.PasswordLoginEnabled = true
	t.Cleanup(func() { config.PasswordLoginEnabled = oldPwdLogin })

	hash, err := common.Password2Hash("password123")
	if err != nil {
		t.Fatal(err)
	}
	admin := model.User{
		Id: 12, Username: "admin2", Password: hash,
		Role: common.RoleAdminUser, Status: common.UserStatusEnabled,
	}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}

	r := loginStepUpTestRouter()
	_, resp := postLogin(t, r, "admin2", "password123", "")
	if !resp.Success || !resp.Data.MFARequired {
		t.Fatalf("未绑定 MFA 的管理员应返回待绑定会话: %+v", resp)
	}
	var sess model.UserSession
	if err := db.Where("user_id = ?", admin.Id).First(&sess).Error; err != nil {
		t.Fatal(err)
	}
	if sess.StepUpAt != 0 || !sess.PendingMFA {
		t.Fatalf("pending 会话应为 PendingMFA 且 StepUpAt=0，得到 %+v", sess)
	}

	del := httptest.NewRequest(http.MethodDelete, "/sensitive/1", nil)
	del.Header.Set("Authorization", "Bearer "+resp.Data.SessionToken)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, del)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("pending 会话不能访问管理接口，得到 %d", w.Code)
	}
}

// 已启用 MFA 的普通用户凭密码 + TOTP 登录同样开启 step-up 窗口。
func TestLoginOpensStepUpWindowForMFACommonUser(t *testing.T) {
	db := socialSecurityDB(t)
	oldPwdLogin := config.PasswordLoginEnabled
	config.PasswordLoginEnabled = true
	t.Cleanup(func() { config.PasswordLoginEnabled = oldPwdLogin })

	secret, err := common.GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	hash, err := common.Password2Hash("password123")
	if err != nil {
		t.Fatal(err)
	}
	user := model.User{
		Id: 13, Username: "user1", Password: hash,
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled,
		TotpSecret: secret, TotpEnabled: true,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	r := loginStepUpTestRouter()
	_, resp := postLogin(t, r, "user1", "password123", testTOTPCode(secret))
	if !resp.Success || resp.Data.SessionToken == "" {
		t.Fatalf("普通用户密码+TOTP 登录应成功: %+v", resp)
	}
	var sess model.UserSession
	if err := db.Where("user_id = ?", user.Id).First(&sess).Error; err != nil {
		t.Fatal(err)
	}
	if sess.StepUpAt == 0 {
		t.Fatal("MFA 登录后的正式会话应开启 step-up 窗口")
	}
}
