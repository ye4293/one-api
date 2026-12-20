package controller

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/common/config"
	"github.com/songquanpeng/one-api/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type socialSecurityTransport func(*http.Request) (*http.Response, error)

func (f socialSecurityTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func socialSecurityDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	old := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = old; _ = conn.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.Option{}, &model.UserSession{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func socialSecurityRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(sessions.Sessions("security-test", cookie.NewStore([]byte("test-only-security-signing-key-1234"))))
	r.Use(func(c *gin.Context) {
		auditlog.Init(c)
		c.Next()
		ev := auditlog.Get(c)
		if ev.Success != nil && !*ev.Success {
			c.Writer.Header().Set("X-Test-Audit-Failed", "true")
		}
	})
	r.GET("/state", func(c *gin.Context) {
		s := sessions.Default(c)
		s.Set("oauth_state", "test-state")
		_ = s.Save()
		c.Status(200)
	})
	r.POST("/github/login", GitHubLogin)
	r.POST("/google/login", GoogleLogin)
	r.POST("/register", Register)
	r.GET("/github/callback", GithubOAuthCallback)
	r.GET("/google/callback", GoogleOAuthCallback)
	r.GET("/wechat", WeChatAuth)
	return r
}

func TestLegacySocialLoginRejected(t *testing.T) {
	db := socialSecurityDB(t)
	original := model.User{Id: 1, Username: "root", Email: "root@example.com", Role: 100, Status: 1, AccessToken: "unchanged-token"}
	if err := db.Create(&original).Error; err != nil {
		t.Fatal(err)
	}
	r := socialSecurityRouter()
	for _, path := range []string{"/github/login", "/google/login"} {
		for _, body := range []string{`{"email":"root@example.com","name":"attacker","id":"forged"}`, `{"email":"new@example.com","name":"new","id":"new"}`, `{}`} {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("POST", path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			if w.Code != http.StatusGone || len(w.Result().Cookies()) != 0 || w.Header().Get("X-Test-Audit-Failed") != "true" {
				t.Fatalf("旧入口必须拒绝且不创建会话: %s %d %s", path, w.Code, w.Body.String())
			}
		}
	}
	var got model.User
	if err := db.First(&got, 1).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&model.User{}).Count(&count)
	if count != 1 || got.Username != original.Username || got.AccessToken != original.AccessToken || got.GitHubId != "" || got.GoogleId != "" {
		t.Fatal("旧入口修改或创建了账号")
	}
}

func TestSelfRegistrationClosedAcrossProviders(t *testing.T) {
	for _, optionState := range []string{"false", "missing", "database_error"} {
		t.Run(optionState, func(t *testing.T) {
			db := socialSecurityDB(t)
			if optionState == "false" {
				if err := db.Create(&model.Option{Key: "RegisterEnabled", Value: "false"}).Error; err != nil {
					t.Fatal(err)
				}
			}
			oldRegister, oldGithub, oldGoogle, oldWechat := config.RegisterEnabled, config.GitHubOAuthEnabled, config.GoogleOAuthEnabled, config.WeChatAuthEnabled
			config.RegisterEnabled = true
			config.GitHubOAuthEnabled = true
			config.GoogleOAuthEnabled = true
			config.WeChatAuthEnabled = true
			t.Cleanup(func() {
				config.RegisterEnabled = oldRegister
				config.GitHubOAuthEnabled = oldGithub
				config.GoogleOAuthEnabled = oldGoogle
				config.WeChatAuthEnabled = oldWechat
			})
			oldTransport := http.DefaultTransport
			http.DefaultTransport = socialSecurityTransport(func(req *http.Request) (*http.Response, error) {
				body := `{"access_token":"verified-test-token"}`
				switch req.URL.Path {
				case "/user":
					body = `{"login":"verified-new-user"}`
				case "/oauth2/v1/userinfo":
					body = `{"id":"verified-new-id","email":"new@example.com"}`
				case "/api/wechat/user":
					body = `{"success":true,"data":"verified-wechat-id"}`
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
			})
			t.Cleanup(func() { http.DefaultTransport = oldTransport })
			oldWechatURL := config.WeChatServerAddress
			config.WeChatServerAddress = "https://wechat.example.com"
			t.Cleanup(func() { config.WeChatServerAddress = oldWechatURL })
			r := socialSecurityRouter()
			state := httptest.NewRecorder()
			r.ServeHTTP(state, httptest.NewRequest("GET", "/state", nil))
			cookies := state.Result().Cookies()
			if len(cookies) == 0 {
				t.Fatal("未生成 OAuth state")
			}
			if optionState == "database_error" {
				conn, _ := db.DB()
				_ = conn.Close()
			}
			for _, path := range []string{"/register", "/github/callback?state=test-state&code=valid", "/google/callback?state=test-state&code=valid", "/wechat?code=valid"} {
				method := "GET"
				if path == "/register" {
					method = "POST"
				}
				req := httptest.NewRequest(method, path, strings.NewReader(`{"username":"new-user","password":"Test123456"}`))
				req.Header.Set("Content-Type", "application/json")
				req.AddCookie(cookies[0])
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				var response struct{ Success bool }
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if response.Success || len(w.Result().Cookies()) != 0 || w.Header().Get("X-Test-Audit-Failed") != "true" {
					t.Fatalf("注册关闭后仍放行: %s %s", path, w.Body.String())
				}
			}
			if optionState != "database_error" {
				var count int64
				db.Model(&model.User{}).Count(&count)
				if count != 0 {
					t.Fatal("注册关闭后新增了账号")
				}
			}
		})
	}
}

func TestStandardOAuthExistingAccountWithRegistrationClosed(t *testing.T) {
	for _, provider := range []string{"github", "google"} {
		for _, status := range []int{1, 2, 3} {
			t.Run(provider+"/"+string(rune('0'+status)), func(t *testing.T) {
				db := socialSecurityDB(t)
				user := model.User{Id: 10, Username: "existing", Email: "existing@example.com", Role: 1, Status: status, AccessToken: "existing-token", GitHubId: "verified-login", GoogleId: "verified-id"}
				if err := db.Create(&user).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Create(&model.Option{Key: "RegisterEnabled", Value: "false"}).Error; err != nil {
					t.Fatal(err)
				}
				oldGithub, oldGoogle := config.GitHubOAuthEnabled, config.GoogleOAuthEnabled
				config.GitHubOAuthEnabled = true
				config.GoogleOAuthEnabled = true
				t.Cleanup(func() { config.GitHubOAuthEnabled = oldGithub; config.GoogleOAuthEnabled = oldGoogle })
				oldTransport := http.DefaultTransport
				http.DefaultTransport = socialSecurityTransport(func(req *http.Request) (*http.Response, error) {
					body := `{"access_token":"verified-test-token"}`
					if req.URL.Path == "/user" {
						body = `{"login":"verified-login","email":"existing@example.com"}`
					}
					if req.URL.Path == "/oauth2/v1/userinfo" {
						body = `{"id":"verified-id","email":"existing@example.com"}`
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
				})
				t.Cleanup(func() { http.DefaultTransport = oldTransport })
				r := socialSecurityRouter()
				state := httptest.NewRecorder()
				r.ServeHTTP(state, httptest.NewRequest("GET", "/state", nil))
				cookies := state.Result().Cookies()
				if len(cookies) == 0 {
					t.Fatal("未生成 OAuth state")
				}
				req := httptest.NewRequest("GET", "/"+provider+"/callback?state=test-state&code=valid", nil)
				req.AddCookie(cookies[0])
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				var response struct{ Success bool }
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if response.Success != (status == 1) {
					t.Fatalf("账号状态校验失败: %s", w.Body.String())
				}
				if status == 1 && len(w.Result().Cookies()) == 0 {
					t.Fatal("启用账号未建立会话")
				}
				if status != 1 && len(w.Result().Cookies()) != 0 {
					t.Fatal("失效账号建立了会话")
				}
				var count int64
				db.Model(&model.User{}).Count(&count)
				if count != 1 {
					t.Fatal("标准登录意外新增账号")
				}
			})
		}
	}
}

func TestOAuthProviderInvalidResponseRejected(t *testing.T) {
	for _, provider := range []string{"github", "google"} {
		for _, failure := range []string{"token_status", "empty_token", "identity_status", "empty_identity"} {
			t.Run(provider+"/"+failure, func(t *testing.T) {
				oldTransport := http.DefaultTransport
				http.DefaultTransport = socialSecurityTransport(func(req *http.Request) (*http.Response, error) {
					status := 200
					body := `{"access_token":"test-token"}`
					isIdentity := req.URL.Path == "/user" || req.URL.Path == "/oauth2/v1/userinfo"
					if isIdentity {
						body = `{"login":"verified-login","id":"verified-id"}`
					}
					if failure == "token_status" && !isIdentity || failure == "identity_status" && isIdentity {
						status = 401
					}
					if failure == "empty_token" && !isIdentity || failure == "empty_identity" && isIdentity {
						body = `{}`
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
				})
				t.Cleanup(func() { http.DefaultTransport = oldTransport })
				req := httptest.NewRequest("GET", "/", nil)
				if provider == "github" {
					if _, err := getGitHubUserInfoByCode(req.Context(), "test-code"); err == nil {
						t.Fatal("接受了无效的 GitHub 响应")
					}
				} else {
					token, err := GetTokenByCode(req.Context(), "test-code")
					if err == nil {
						_, err = GetGoogleUserInfoByToken(req.Context(), token.AccessToken)
					}
					if err == nil {
						t.Fatal("接受了无效的 Google 响应")
					}
				}
			})
		}
	}
}
