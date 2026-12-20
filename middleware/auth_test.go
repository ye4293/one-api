package middleware

import (
	"testing"

	"github.com/gin-gonic/gin"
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
