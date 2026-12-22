package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/model"
	"gorm.io/gorm"
)

func setTrustedProxiesForTest(t *testing.T, raw string) {
	t.Helper()
	trustedProxyOnce = sync.Once{}
	trustedProxyOnce.Do(func() { trustedProxyNets = parseTrustedProxies(raw) })
	t.Cleanup(func() {
		trustedProxyOnce = sync.Once{}
		trustedProxyNets = nil
	})
}

func setupApiKeyTest(t *testing.T) (*gorm.DB, *model.User, *gin.Engine) {
	t.Helper()
	db := setupAuthTestDB(t)
	if err := db.AutoMigrate(&model.ApiAccessKey{}); err != nil {
		t.Fatal(err)
	}
	user := &model.User{Id: 401, Username: "key-admin", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AccessToken: "ak-legacy"}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	ok := func(c *gin.Context) { c.String(http.StatusOK, "ok") }
	r := gin.New()
	ch := r.Group("/api/channel", AdminAuth(), RequireStepUpForWrite())
	ch.GET("/", ok)
	ch.POST("/", ok)
	ch.PUT("/", ok)
	ch.POST("/disabled", ok)
	ch.DELETE("/:id", ok)
	ch.POST("/batchdelete", ok)
	r.GET("/api/log/stat", AdminAuth(), ok)
	r.POST("/api/user/token", UserAuth(), RequireStepUp(), ok)
	r.GET("/api/public", TryUserAuth(), func(c *gin.Context) { c.String(http.StatusOK, "id=%d", c.GetInt("id")) })
	return db, user, r
}

func createKey(t *testing.T, user *model.User, scopes []string, allow []string) (string, *model.ApiAccessKey) {
	t.Helper()
	plain, key, err := model.CreateApiAccessKey(user, "script", scopes, allow, 0)
	if err != nil {
		t.Fatal(err)
	}
	return plain, key
}

func doKeyRequest(r http.Handler, method, path, remote, key string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.RemoteAddr = remote + ":40000"
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Add(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestApiAccessKeyAllowsScopedRoutesFromAllowlistedIP(t *testing.T) {
	_, user, r := setupApiKeyTest(t)
	setTrustedProxiesForTest(t, "")
	plain, _ := createKey(t, user, []string{model.ScopeChannelRead, model.ScopeChannelWrite, model.ScopeUsageRead}, []string{"203.0.113.10"})
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/channel/"},
		{http.MethodPost, "/api/channel/"},
		{http.MethodPut, "/api/channel/"},
		{http.MethodPost, "/api/channel/disabled"},
		{http.MethodGet, "/api/log/stat"},
	} {
		// 写操作无需二次验证：访问密钥以 IP 白名单 + scope 替代。
		if w := doKeyRequest(r, tc.method, tc.path, "203.0.113.10", plain); w.Code != http.StatusOK {
			t.Fatalf("%s %s 应放行，得到 %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestApiAccessKeyRejectsOutsideAllowlistAndForgedForwardedFor(t *testing.T) {
	_, user, r := setupApiKeyTest(t)
	plain, _ := createKey(t, user, []string{model.ScopeChannelWrite}, []string{"203.0.113.10"})

	setTrustedProxiesForTest(t, "")
	if w := doKeyRequest(r, http.MethodPost, "/api/channel/", "198.51.100.7", plain); w.Code != http.StatusUnauthorized {
		t.Fatalf("白名单外 IP 必须拒绝，得到 %d", w.Code)
	}
	// 未配置可信代理时，转发头一律忽略。
	if w := doKeyRequest(r, http.MethodPost, "/api/channel/", "198.51.100.7", plain, "X-Forwarded-For", "203.0.113.10", "X-Real-IP", "203.0.113.10"); w.Code != http.StatusUnauthorized {
		t.Fatalf("伪造转发头不得绕过白名单，得到 %d", w.Code)
	}

	setTrustedProxiesForTest(t, "172.31.0.0/16")
	// 直连（对端不在可信代理内）时同样忽略转发头。
	if w := doKeyRequest(r, http.MethodPost, "/api/channel/", "198.51.100.7", plain, "X-Forwarded-For", "203.0.113.10"); w.Code != http.StatusUnauthorized {
		t.Fatalf("非可信对端的转发头必须忽略，得到 %d", w.Code)
	}
	// 经可信代理（ALB）转发：客户端伪造的左侧条目被忽略，取最右侧不可信地址。
	if w := doKeyRequest(r, http.MethodPost, "/api/channel/", "172.31.5.5", plain, "X-Forwarded-For", "203.0.113.10, 198.51.100.7"); w.Code != http.StatusUnauthorized {
		t.Fatalf("XFF 左侧伪造条目不得生效，得到 %d", w.Code)
	}
	if w := doKeyRequest(r, http.MethodPost, "/api/channel/", "172.31.5.5", plain, "X-Forwarded-For", "203.0.113.10"); w.Code != http.StatusOK {
		t.Fatalf("经可信代理的真实白名单 IP 应放行，得到 %d %s", w.Code, w.Body.String())
	}
	if w := doKeyRequest(r, http.MethodPost, "/api/channel/", "172.31.5.5", plain, "X-Forwarded-For", "not-an-ip, 203.0.113.10"); w.Code != http.StatusOK {
		t.Fatalf("最右侧有效即应放行，得到 %d", w.Code)
	}
	if w := doKeyRequest(r, http.MethodPost, "/api/channel/", "172.31.5.5", plain, "X-Forwarded-For", "203.0.113.10, garbage"); w.Code != http.StatusUnauthorized {
		t.Fatalf("无法解析的转发条目必须拒绝，得到 %d", w.Code)
	}
}

func TestApiAccessKeyScopeAndRouteWhitelist(t *testing.T) {
	_, user, r := setupApiKeyTest(t)
	setTrustedProxiesForTest(t, "")
	usageOnly, _ := createKey(t, user, []string{model.ScopeUsageRead}, []string{"203.0.113.10"})
	full, _ := createKey(t, user, []string{model.ScopeChannelRead, model.ScopeChannelWrite, model.ScopeUsageRead}, []string{"203.0.113.10"})
	if w := doKeyRequest(r, http.MethodPost, "/api/channel/", "203.0.113.10", usageOnly); w.Code != http.StatusForbidden {
		t.Fatalf("缺少 scope 必须拒绝，得到 %d", w.Code)
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodDelete, "/api/channel/12"},
		{http.MethodPost, "/api/channel/batchdelete"},
		{http.MethodPost, "/api/user/token"},
	} {
		if w := doKeyRequest(r, tc.method, tc.path, "203.0.113.10", full); w.Code != http.StatusForbidden {
			t.Fatalf("%s %s 不在白名单内必须拒绝，得到 %d", tc.method, tc.path, w.Code)
		}
	}
	// 可选认证的公开接口不识别访问密钥。
	if w := doKeyRequest(r, http.MethodGet, "/api/public", "203.0.113.10", full); w.Body.String() != "id=0" {
		t.Fatalf("TryUserAuth 不应识别访问密钥: %s", w.Body.String())
	}
}

func TestApiAccessKeyLifecycle(t *testing.T) {
	db, user, r := setupApiKeyTest(t)
	setTrustedProxiesForTest(t, "")
	call := func(key string) int {
		return doKeyRequest(r, http.MethodGet, "/api/channel/", "203.0.113.10", key).Code
	}
	plain, key := createKey(t, user, []string{model.ScopeChannelRead}, []string{"203.0.113.0/24"})
	if call(plain) != http.StatusOK {
		t.Fatal("有效密钥应放行")
	}
	var stored model.ApiAccessKey
	if err := db.First(&stored, key.Id).Error; err != nil || stored.KeyHash == plain || strings.Contains(stored.KeyHash, plain) || stored.LastUsedIp != "203.0.113.10" {
		t.Fatalf("库中只能存哈希，并记录最近使用 IP: %+v %v", stored, err)
	}
	// 篡改一位、Cookie 携带均不能通过。
	tampered := plain[:len(plain)-1] + "0"
	if strings.HasSuffix(plain, "0") {
		tampered = plain[:len(plain)-1] + "1"
	}
	if call(tampered) != http.StatusUnauthorized {
		t.Fatal("篡改后的密钥不得通过")
	}
	req := httptest.NewRequest(http.MethodGet, "/api/channel/", nil)
	req.RemoteAddr = "203.0.113.10:1"
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: plain})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("Cookie 中的访问密钥不得被识别，得到 %d", w.Code)
	}
	// 降级为普通用户后立即失效。
	db.Model(&model.User{}).Where("id = ?", user.Id).Update("role", common.RoleCommonUser)
	if call(plain) != http.StatusUnauthorized {
		t.Fatal("所属用户不再是管理员时密钥必须失效")
	}
	db.Model(&model.User{}).Where("id = ?", user.Id).Update("role", common.RoleAdminUser)
	// 过期失效。
	db.Model(&model.ApiAccessKey{}).Where("id = ?", key.Id).Update("expires_at", 1)
	if call(plain) != http.StatusUnauthorized {
		t.Fatal("过期密钥必须失效")
	}
	// 吊销失效；禁用用户吊销全部密钥。
	plain2, key2 := createKey(t, user, []string{model.ScopeChannelRead}, []string{"203.0.113.10"})
	if err := model.RevokeApiAccessKey(key2.Id, 999, false); err == nil {
		t.Fatal("非 root 不能吊销他人密钥")
	}
	if err := model.RevokeApiAccessKey(key2.Id, user.Id, false); err != nil || call(plain2) != http.StatusUnauthorized {
		t.Fatalf("吊销后必须失效: %v", err)
	}
	plain3, _ := createKey(t, user, []string{model.ScopeChannelRead}, []string{"203.0.113.10"})
	u := *user
	u.Status = common.UserStatusDisabled
	if err := u.Update(false); err != nil {
		t.Fatal(err)
	}
	db.Model(&model.User{}).Where("id = ?", user.Id).Update("status", common.UserStatusEnabled)
	if call(plain3) != http.StatusUnauthorized {
		t.Fatal("禁用用户必须吊销其全部密钥，重新启用也不恢复")
	}
}

func TestApiAccessKeyCreationValidation(t *testing.T) {
	db, user, _ := setupApiKeyTest(t)
	readOnly := []string{model.ScopeChannelRead}
	for _, allow := range [][]string{nil, {""}, {"0.0.0.0/0"}, {"::/0"}, {"10.0.0.0/8"}, {"2001:db8::/32"}, {"bad"}, {"0.0.0.0"}} {
		if _, _, err := model.CreateApiAccessKey(user, "x", readOnly, allow, 0); err == nil {
			t.Fatalf("白名单 %v 应被拒绝", allow)
		}
	}
	for _, scopes := range [][]string{nil, {"channel:delete"}, {"admin"}} {
		if _, _, err := model.CreateApiAccessKey(user, "x", scopes, []string{"203.0.113.10"}, 0); err == nil {
			t.Fatalf("scope %v 应被拒绝", scopes)
		}
	}
	for _, ttl := range []int{-1, model.ApiAccessKeyMaxTTLDays + 1} {
		if _, _, err := model.CreateApiAccessKey(user, "x", readOnly, []string{"203.0.113.10"}, ttl); err == nil {
			t.Fatalf("有效期 %d 应被拒绝", ttl)
		}
	}
	commonUser := &model.User{Id: 402, Username: "plain", Role: common.RoleCommonUser, Status: 1}
	db.Create(commonUser)
	if _, _, err := model.CreateApiAccessKey(commonUser, "x", readOnly, []string{"203.0.113.10"}, 0); err == nil {
		t.Fatal("普通用户不能创建访问密钥")
	}
	for i := 0; i < model.ApiAccessKeyMaxActive; i++ {
		if _, _, err := model.CreateApiAccessKey(user, "x", readOnly, []string{"203.0.113.10"}, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := model.CreateApiAccessKey(user, "x", readOnly, []string{"203.0.113.10"}, 0); err == nil {
		t.Fatal("超过有效密钥上限必须拒绝")
	}
}
