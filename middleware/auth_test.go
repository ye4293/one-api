package middleware

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupAuthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	old := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = old })
	if err := db.AutoMigrate(&model.User{}, &model.UserSession{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestLegacyAccessTokenRejected(t *testing.T) {
	db := setupAuthTestDB(t)
	user := model.User{Id: 301, Username: "legacy", Role: 10, Status: 1, AccessToken: "legacy-static-token"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.GET("/admin", AdminAuth(), func(c *gin.Context) { c.String(200, "ok") })
	w := newGetRequest(t, r, "/admin", "Authorization", "Bearer "+user.AccessToken)
	if w.Code != 401 {
		t.Fatalf("静态 AccessToken 应被拒绝，得到 %d", w.Code)
	}
}

func TestServerSessionLifecycle(t *testing.T) {
	db := setupAuthTestDB(t)
	user := model.User{Id: 302, Username: "admin", Role: 10, Status: 1, AccessToken: "x"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	token, sess, err := model.CreateUserSession(&user, "127.0.0.1", "test", false, false)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.GET("/admin", AdminAuth(), func(c *gin.Context) { c.String(200, "ok") })
	if w := newGetRequest(t, r, "/admin", "Authorization", "Bearer "+token); w.Code != 200 {
		t.Fatalf("有效会话应通过，得到 %d %s", w.Code, w.Body.String())
	}
	// 吊销后失效
	_ = model.RevokeSession(sess.Id)
	if w := newGetRequest(t, r, "/admin", "Authorization", "Bearer "+token); w.Code != 401 {
		t.Fatalf("吊销后应拒绝，得到 %d", w.Code)
	}
	if err := db.Model(&model.User{}).Where("id = ?", user.Id).Update("status", 2).Error; err != nil {
		t.Fatal(err)
	}
	token2, _, err := model.CreateUserSession(&user, "127.0.0.1", "test", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if w := newGetRequest(t, r, "/admin", "Authorization", "Bearer "+token2); w.Code != 401 {
		t.Fatalf("禁用账号应拒绝，得到 %d", w.Code)
	}
}

func TestStepUpRequired(t *testing.T) {
	db := setupAuthTestDB(t)
	user := model.User{Id: 303, Username: "admin2", Role: 10, Status: 1}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	token, sess, err := model.CreateUserSession(&user, "127.0.0.1", "test", false, false)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.POST("/sensitive", AdminAuth(), RequireStepUp(), func(c *gin.Context) { c.String(200, "ok") })
	if w := newRequest(t, r, "/sensitive", "Authorization", "Bearer "+token); w.Code != 403 {
		t.Fatalf("未 step-up 应返回 403，得到 %d", w.Code)
	}
	if err := model.MarkSessionStepUp(sess.Id); err != nil {
		t.Fatal(err)
	}
	if w := newRequest(t, r, "/sensitive", "Authorization", "Bearer "+token); w.Code != 200 {
		t.Fatalf("step-up 后应通过，得到 %d %s", w.Code, w.Body.String())
	}
}

func TestTokenAuthXApiKeyOnResponses(t *testing.T) {
	db := setupAuthTestDB(t)
	if err := db.AutoMigrate(&model.Token{}); err != nil {
		t.Fatal(err)
	}
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = oldRedis })
	user := model.User{Id: 304, Username: "relay", Role: 1, Status: 1}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	token := model.Token{
		UserId:         user.Id,
		Key:            "testkeyforresponsesxapikey1234567890abcdefghij",
		Status:         1,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
	}
	if err := db.Create(&token).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	ok := func(c *gin.Context) { c.String(200, "ok") }
	r.POST("/v1/responses", TokenAuth(), ok)
	r.POST("/v1/messages", TokenAuth(), ok)
	r.POST("/v1/chat/completions", TokenAuth(), ok)

	cases := []struct {
		name string
		path string
		kv   []string
		want int
	}{
		{"responses x-api-key", "/v1/responses", []string{"x-api-key", token.Key}, 200},
		{"responses Bearer", "/v1/responses", []string{"Authorization", "Bearer " + token.Key}, 200},
		{"responses Authorization 优先", "/v1/responses", []string{"Authorization", "Bearer " + token.Key, "x-api-key", "wrong"}, 200},
		{"responses 无效 Authorization 不回退", "/v1/responses", []string{"Authorization", "Bearer wrong", "x-api-key", token.Key}, 401},
		{"messages x-api-key 保持兼容", "/v1/messages", []string{"x-api-key", token.Key}, 200},
		{"chat completions 不支持 x-api-key", "/v1/chat/completions", []string{"x-api-key", token.Key}, 401},
	}
	for _, tc := range cases {
		w := newRequest(t, r, tc.path, tc.kv...)
		if w.Code != tc.want {
			t.Errorf("%s: 期望 %d，得到 %d %s", tc.name, tc.want, w.Code, w.Body.String())
		}
	}
}
