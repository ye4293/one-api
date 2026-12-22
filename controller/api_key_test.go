package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/middleware"
	"github.com/songquanpeng/one-api/model"
)

func apiKeyRouter() *gin.Engine {
	r := gin.New()
	r.Use(func(c *gin.Context) { auditlog.Init(c); c.Next() })
	g := r.Group("/api/user/api_keys", middleware.AdminAuth())
	g.GET("", ListApiAccessKeys)
	g.POST("", middleware.RequireStepUp(), CreateApiAccessKey)
	g.DELETE("/:id", RevokeApiAccessKey)
	return r
}

func apiKeyCall(r http.Handler, method, path, bearer, body string) (*httptest.ResponseRecorder, map[string]any) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.10:1"
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func TestApiAccessKeyManagementEndpoints(t *testing.T) {
	db := socialSecurityDB(t)
	if err := db.AutoMigrate(&model.ApiAccessKey{}); err != nil {
		t.Fatal(err)
	}
	admin := model.User{Id: 61, Username: "key-admin", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AccessToken: "a61"}
	if err := db.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	strong, _, err := model.CreateUserSession(&admin, "", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	weak, _, err := model.CreateUserSession(&admin, "", "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	r := apiKeyRouter()
	body := `{"name":"渠道脚本","scopes":["channel:write","usage:read"],"ip_allowlist":["203.0.113.10"],"expires_in_days":30}`

	if w, _ := apiKeyCall(r, http.MethodPost, "/api/user/api_keys", weak, body); w.Code != http.StatusForbidden {
		t.Fatalf("未完成二次验证不得签发，得到 %d", w.Code)
	}
	w, out := apiKeyCall(r, http.MethodPost, "/api/user/api_keys", strong, body)
	data, _ := out["data"].(map[string]any)
	plain, _ := data["key"].(string)
	if w.Code != http.StatusOK || out["success"] != true || !strings.HasPrefix(plain, model.ApiAccessKeyPrefix) || len(plain) != 68 {
		t.Fatalf("签发失败: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("签发响应不得缓存")
	}
	if exp := int64(data["expires_at"].(float64)); exp-time.Now().Unix() > 30*86400+5 || exp-time.Now().Unix() < 30*86400-5 {
		t.Fatalf("有效期不符: %d", exp)
	}

	// 访问密钥不能管理访问密钥（即使路由通过，也不在白名单内）。
	if w, _ := apiKeyCall(r, http.MethodPost, "/api/user/api_keys", plain, body); w.Code != http.StatusForbidden {
		t.Fatalf("访问密钥不得签发新密钥，得到 %d", w.Code)
	}
	if w, _ := apiKeyCall(r, http.MethodGet, "/api/user/api_keys", plain, ""); w.Code != http.StatusForbidden {
		t.Fatalf("访问密钥不得列出密钥，得到 %d", w.Code)
	}

	// 列表不返回明文与哈希；吊销不要求二次验证。
	w, _ = apiKeyCall(r, http.MethodGet, "/api/user/api_keys", weak, "")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), plain) || strings.Contains(w.Body.String(), "key_hash") {
		t.Fatalf("列表不得泄露密钥: %s", w.Body.String())
	}

	id := int(data["id"].(float64))
	w, out = apiKeyCall(r, http.MethodDelete, "/api/user/api_keys/"+strconv.Itoa(id), weak, "")
	if w.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("吊销失败: %s", w.Body.String())
	}
	if _, _, err := model.ValidateApiAccessKey(plain); err == nil {
		t.Fatal("吊销后密钥必须失效")
	}
}
