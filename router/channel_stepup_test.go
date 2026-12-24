package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 渠道查看/测试接口无需 MFA step-up，编辑类写操作仍需 step-up。
func TestChannelTestRoutesDoNotRequireStepUpButEditsDo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.UserAuditLog{}); err != nil {
		t.Fatal(err)
	}
	oldRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = oldRedisEnabled })

	user := model.User{Id: 901, Username: "channel-admin", Role: common.RoleAdminUser, Status: common.UserStatusEnabled}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	// 普通登录会话，未完成 step-up（StepUpAt=0）。
	token, _, err := model.CreateUserSession(&user, "127.0.0.1", "test", false, false)
	if err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	SetApiRouter(r)

	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 无 step-up 也能调用渠道模型测试接口：不应返回 403 reauth_needed。
	for _, tc := range []struct {
		name, method, path, body string
	}{
		{"单渠道测试", http.MethodPost, "/api/channel/test/1", `{}`},
		{"模型渠道测试", http.MethodPost, "/api/channel/model_channel_test", `{"channel_id":1,"model":"gpt-test"}`},
		{"渠道详情", http.MethodGet, "/api/channel/1", ""},
		{"渠道列表", http.MethodGet, "/api/channel/", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := call(tc.method, tc.path, tc.body)
			if w.Code == http.StatusForbidden && strings.Contains(w.Body.String(), "reauth_needed") {
				t.Fatalf("查看/测试接口不应要求 step-up，得到 403: %s", w.Body.String())
			}
		})
	}

	// 编辑类写操作仍需 step-up：无 step-up 必须 403 reauth_needed。
	for _, tc := range []struct {
		name, method, path, body string
	}{
		{"更新渠道", http.MethodPut, "/api/channel/", `{"id":1,"name":"x"}`},
		{"删除渠道", http.MethodDelete, "/api/channel/1", ""},
		{"拉取上游模型", http.MethodPost, "/api/channel/fetch_models", `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := call(tc.method, tc.path, tc.body)
			if w.Code != http.StatusForbidden {
				t.Fatalf("写操作无 step-up 应返回 403，得到 %d: %s", w.Code, w.Body.String())
			}
			var resp map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp["reauth_needed"] != true {
				t.Fatalf("写操作无 step-up 应返回 reauth_needed，得到: %s", w.Body.String())
			}
		})
	}
}
