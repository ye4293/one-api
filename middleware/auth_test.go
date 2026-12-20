package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestManagementAuthRevocation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, credential := range []string{"session", "token"} {
		for _, state := range []string{"enabled", "deleted", "disabled", "missing", "demoted", "database_error"} {
			t.Run(credential+"/"+state, func(t *testing.T) {
				db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
				if err != nil {
					t.Fatal(err)
				}
				sqlDB, err := db.DB()
				if err != nil {
					t.Fatal(err)
				}
				sqlDB.SetMaxOpenConns(1)
				t.Cleanup(func() { _ = sqlDB.Close() })
				oldDB := model.DB
				model.DB = db
				t.Cleanup(func() { model.DB = oldDB })
				if err := db.AutoMigrate(&model.User{}); err != nil {
					t.Fatal(err)
				}
				user := model.User{Id: 302, Username: "audit-test", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AccessToken: "test-management-token"}
				if err := db.Create(&user).Error; err != nil {
					t.Fatal(err)
				}

				r := gin.New()
				r.Use(sessions.Sessions("auth-test", cookie.NewStore([]byte("test-only-cookie-signing-key-1234"))))
				r.GET("/session", func(c *gin.Context) {
					session := sessions.Default(c)
					session.Set("id", user.Id)
					session.Set("username", user.Username)
					session.Set("role", user.Role)
					session.Set("status", user.Status)
					session.Set(sessionCredentialSigKey, model.SessionCredentialSig(&user))
					if err := session.Save(); err != nil {
						t.Error(err)
					}
					c.Status(http.StatusOK)
				})
				r.GET("/admin", AdminAuth(), func(c *gin.Context) { c.String(http.StatusOK, "授权成功") })
				r.GET("/optional", TryUserAuth(), func(c *gin.Context) { c.String(http.StatusOK, fmt.Sprintf("%d/%d", c.GetInt("id"), c.GetInt("role"))) })
				w := httptest.NewRecorder()
				r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/session", nil))
				cookies := w.Result().Cookies()
				if len(cookies) == 0 {
					t.Fatal("未生成测试会话")
				}

				// 直接更新数据库，模拟另一个实例执行操作，不能依赖本进程封禁名单。
				var mutationErr error
				switch state {
				case "deleted":
					mutationErr = db.Model(&model.User{}).Where("id = ?", user.Id).Updates(map[string]any{"status": common.UserStatusDeleted, "username": "deleted_test"}).Error
				case "disabled":
					mutationErr = db.Model(&model.User{}).Where("id = ?", user.Id).Update("status", common.UserStatusDisabled).Error
				case "missing":
					mutationErr = db.Where("id = ?", user.Id).Delete(&model.User{}).Error
				case "demoted":
					mutationErr = db.Model(&model.User{}).Where("id = ?", user.Id).Update("role", common.RoleCommonUser).Error
				case "database_error":
					mutationErr = sqlDB.Close()
				}
				if mutationErr != nil {
					t.Fatal(mutationErr)
				}
				for _, path := range []string{"/admin", "/optional"} {
					req := httptest.NewRequest(http.MethodGet, path, nil)
					if credential == "session" {
						req.AddCookie(cookies[0])
					} else {
						req.Header.Set("Authorization", "Bearer "+user.AccessToken)
					}
					result := httptest.NewRecorder()
					r.ServeHTTP(result, req)
					if path == "/admin" {
						want := http.StatusUnauthorized
						if state == "enabled" {
							want = http.StatusOK
						}
						if result.Code != want {
							t.Fatalf("管理认证状态码 = %d，期望 %d，响应 %s", result.Code, want, result.Body.String())
						}
					} else {
						want := "0/0"
						if state == "enabled" {
							want = "302/10"
						}
						if state == "demoted" {
							want = "302/1"
						}
						if result.Code != http.StatusOK || result.Body.String() != want {
							t.Fatalf("可选认证结果 = %d %s，期望 %s", result.Code, result.Body.String(), want)
						}
					}
					if credential == "session" && state != "enabled" && state != "demoted" && len(result.Result().Cookies()) == 0 {
						t.Fatal("失效会话未清理")
					}
				}
			})
		}
	}
}

func TestManagementSessionRevokedAfterCredentialChange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	user := model.User{Id: 303, Username: "sig-test", Password: "hash-old", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AccessToken: "sig-test-token"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.Use(sessions.Sessions("auth-sig-test", cookie.NewStore([]byte("test-only-cookie-signing-key-1234"))))
	r.GET("/session", func(c *gin.Context) {
		session := sessions.Default(c)
		session.Set("id", user.Id)
		session.Set("username", user.Username)
		session.Set("role", user.Role)
		session.Set("status", user.Status)
		session.Set(sessionCredentialSigKey, model.SessionCredentialSig(&user))
		if err := session.Save(); err != nil {
			t.Error(err)
		}
		c.Status(http.StatusOK)
	})
	r.GET("/admin", AdminAuth(), func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/session", nil))
	cookies := w.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("未生成测试会话")
	}
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.AddCookie(cookies[0])
	ok := httptest.NewRecorder()
	r.ServeHTTP(ok, req)
	if ok.Code != http.StatusOK {
		t.Fatalf("凭据未变更时会话应有效: %d", ok.Code)
	}
	// 模拟改密：会话指纹不再匹配
	if err := db.Model(&model.User{}).Where("id = ?", user.Id).Update("password", "hash-new").Error; err != nil {
		t.Fatal(err)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req2.AddCookie(cookies[0])
	revoked := httptest.NewRecorder()
	r.ServeHTTP(revoked, req2)
	if revoked.Code != http.StatusUnauthorized {
		t.Fatalf("凭据变更后旧会话应失效，得到 %d", revoked.Code)
	}
}
