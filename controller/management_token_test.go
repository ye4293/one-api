package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/middleware"
	"github.com/songquanpeng/one-api/model"
	"gorm.io/gorm"
)

type managementTokenResponse struct {
	Success            bool   `json:"success"`
	Message            string `json:"message"`
	Data               string `json:"data"`
	ExpiresAt          int64  `json:"expires_at"`
	IdleTimeoutSeconds int64  `json:"idle_timeout_seconds"`
	StepUpSeconds      int64  `json:"step_up_seconds"`
}

func managementTokenRouter() *gin.Engine {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		auditlog.Init(c)
		c.Next()
	})
	r.POST("/api/user/token", middleware.UserAuth(), middleware.RequireStepUp(), GenerateAccessToken)
	r.GET("/api/user/self", middleware.UserAuth(), GetSelf)
	r.GET("/api/admin", middleware.AdminAuth(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"success": true})
	})
	r.POST("/api/admin", middleware.AdminAuth(), middleware.RequireStepUp(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"success": true})
	})
	return r
}

func requestManagementToken(r http.Handler, method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func issueManagementToken(t *testing.T, r http.Handler, token string) managementTokenResponse {
	t.Helper()
	w := requestManagementToken(r, http.MethodPost, "/api/user/token", token)
	var response managementTokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || !response.Success || len(response.Data) != 64 {
		t.Fatalf("管理令牌签发失败: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("管理令牌响应不得缓存")
	}
	return response
}

func TestManagementTokenRotationAndBearerAuth(t *testing.T) {
	for _, role := range []int{common.RoleAdminUser, common.RoleCommonUser} {
		t.Run(map[int]string{common.RoleAdminUser: "管理员", common.RoleCommonUser: "普通用户"}[role], func(t *testing.T) {
			db := socialSecurityDB(t)
			user := model.User{Id: 51, Username: "token-owner", Role: role, Status: common.UserStatusEnabled, AccessToken: "legacy-token", AffCode: "owner-aff"}
			if err := db.Create(&user).Error; err != nil {
				t.Fatal(err)
			}
			browserToken, browserSession, err := model.CreateUserSession(&user, "", "", false, true)
			if err != nil {
				t.Fatal(err)
			}
			browserSession.StepUpAt = time.Now().Unix() - 60
			if err := db.Model(browserSession).Update("step_up_at", browserSession.StepUpAt).Error; err != nil {
				t.Fatal(err)
			}
			otherBrowserToken, _, err := model.CreateUserSession(&user, "", "", false, false)
			if err != nil {
				t.Fatal(err)
			}
			otherUser := model.User{Id: 52, Username: "other-user", Role: role, Status: common.UserStatusEnabled, AccessToken: "other-legacy", AffCode: "other-aff"}
			if err := db.Create(&otherUser).Error; err != nil {
				t.Fatal(err)
			}
			_, otherSession, err := model.CreateUserSession(&otherUser, "", "", false, true)
			if err != nil {
				t.Fatal(err)
			}
			otherManagementToken, _, err := model.RotateManagementSession(&otherUser, otherSession.Id, "", "")
			if err != nil {
				t.Fatal(err)
			}
			r := managementTokenRouter()
			first := issueManagementToken(t, r, browserToken)
			session, _, err := model.ValidateUserSession(first.Data, false)
			if err != nil {
				t.Fatal(err)
			}
			idle, absolute := int64(model.SessionIdleSecondsUser), int64(model.SessionAbsSecondsUser)
			if role >= common.RoleAdminUser {
				idle, absolute = model.SessionIdleSecondsAdmin, model.SessionAbsSecondsAdmin
			}
			if !session.ManagementToken || session.TokenHash == first.Data || session.PendingMFA || session.StepUpAt != browserSession.StepUpAt ||
				first.IdleTimeoutSeconds != idle || first.ExpiresAt-session.CreatedAt != absolute || first.StepUpSeconds != model.SessionStepUpWindowSecs {
				t.Fatalf("管理令牌未继承会话安全规则: %+v %+v", first, session)
			}
			if w := requestManagementToken(r, http.MethodGet, "/api/user/self", first.Data); w.Code != http.StatusOK {
				t.Fatalf("新令牌应能调用管理接口: %d %s", w.Code, w.Body.String())
			}
			if role == common.RoleCommonUser {
				if w := requestManagementToken(r, http.MethodGet, "/api/admin", first.Data); w.Code != http.StatusUnauthorized {
					t.Fatal("普通用户管理令牌不能获得管理员权限")
				}
			} else if w := requestManagementToken(r, http.MethodPost, "/api/admin", first.Data); w.Code != http.StatusOK {
				t.Fatal("刚完成强认证签发的管理令牌应能执行敏感操作")
			}
			// 使用管理令牌自身轮换也应成功，随后旧令牌立即失效。
			second := issueManagementToken(t, r, first.Data)
			if first.Data == second.Data {
				t.Fatal("轮换必须签发新的随机令牌")
			}
			if w := requestManagementToken(r, http.MethodGet, "/api/user/self", first.Data); w.Code != http.StatusUnauthorized {
				t.Fatal("旧管理令牌必须立即失效")
			}
			for _, token := range []string{second.Data, browserToken, otherBrowserToken, otherManagementToken} {
				if _, _, err := model.ValidateUserSession(token, false); err != nil {
					t.Fatalf("轮换不能吊销新令牌、浏览器会话或其他用户令牌: %v", err)
				}
			}
			if w := requestManagementToken(r, http.MethodGet, "/api/user/self", user.AccessToken); w.Code != http.StatusUnauthorized {
				t.Fatal("遗留静态令牌不得恢复管理认证")
			}
			secondSession, _, err := model.ValidateUserSession(second.Data, false)
			if err != nil {
				t.Fatal(err)
			}
			if secondSession.StepUpAt != browserSession.StepUpAt {
				t.Fatal("反复轮换不能延长强认证窗口")
			}
			if err := db.Model(secondSession).Update("step_up_at", time.Now().Unix()-model.SessionStepUpWindowSecs-1).Error; err != nil {
				t.Fatal(err)
			}
			if w := requestManagementToken(r, http.MethodPost, "/api/user/token", second.Data); w.Code != http.StatusForbidden {
				t.Fatal("管理令牌不能绕过二次验证轮换自身")
			}
			if err := db.Model(secondSession).Update("expires_at", time.Now().Unix()-1).Error; err != nil {
				t.Fatal(err)
			}
			if w := requestManagementToken(r, http.MethodGet, "/api/user/self", second.Data); w.Code != http.StatusUnauthorized {
				t.Fatal("过期管理令牌必须失效")
			}
		})
	}
}

func TestManagementTokenIssueRequiresStrongSession(t *testing.T) {
	db := socialSecurityDB(t)
	user := model.User{Id: 53, Username: "no-stepup", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AccessToken: "legacy-token"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	plainToken, _, err := model.CreateUserSession(&user, "", "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	pendingToken, _, err := model.CreateUserSession(&user, "", "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	r := managementTokenRouter()
	for _, tc := range []struct {
		token  string
		status int
	}{{"", http.StatusUnauthorized}, {user.AccessToken, http.StatusUnauthorized}, {pendingToken, http.StatusUnauthorized}, {plainToken, http.StatusForbidden}} {
		if w := requestManagementToken(r, http.MethodPost, "/api/user/token", tc.token); w.Code != tc.status {
			t.Fatalf("未完成强认证不得签发令牌: %d %s", w.Code, w.Body.String())
		}
	}
	var count int64
	if err := db.Model(&model.UserSession{}).Where("management_token = ?", true).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("认证失败不应签发管理令牌: %d %v", count, err)
	}
}

func TestManagementTokenRotationRollback(t *testing.T) {
	db := socialSecurityDB(t)
	user := model.User{Id: 54, Username: "rollback", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AccessToken: "legacy-token"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	browserToken, _, err := model.CreateUserSession(&user, "", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	r := managementTokenRouter()
	first := issueManagementToken(t, r, browserToken)
	var before model.User
	if err := db.First(&before, user.Id).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Create().Before("gorm:create").Register("test:fail_management_session", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "user_sessions" {
			tx.AddError(errors.New("模拟会话写入失败"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	w := requestManagementToken(r, http.MethodPost, "/api/user/token", browserToken)
	var response managementTokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Success || response.Data != "" {
		t.Fatalf("写入失败不得返回新令牌: %s %v", w.Body.String(), err)
	}
	for _, token := range []string{first.Data, browserToken} {
		if _, _, err := model.ValidateUserSession(token, false); err != nil {
			t.Fatalf("轮换失败必须保留旧令牌和浏览器会话: %v", err)
		}
	}
	var after model.User
	if err := db.First(&after, user.Id).Error; err != nil || after.AccessToken != before.AccessToken {
		t.Fatal("轮换失败必须回滚用户凭据更新")
	}
}
