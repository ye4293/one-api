package model

import (
	"testing"
	"time"

	"github.com/songquanpeng/one-api/common"
)

func TestActivatePendingSessionResetsLifetime(t *testing.T) {
	for _, role := range []int{common.RoleAdminUser, common.RoleCommonUser} {
		t.Run(map[int]string{common.RoleAdminUser: "管理员", common.RoleCommonUser: "普通用户"}[role], func(t *testing.T) {
			setupUsageJudgeDB(t)
			if err := DB.AutoMigrate(&User{}, &UserSession{}); err != nil {
				t.Fatal(err)
			}
			user := User{Username: "mfa-test", Role: role, Status: common.UserStatusEnabled}
			if err := DB.Create(&user).Error; err != nil {
				t.Fatal(err)
			}
			token, session, err := CreateUserSession(&user, "", "", true, false)
			if err != nil {
				t.Fatal(err)
			}
			before := time.Now().Unix()
			if err := ActivatePendingSession(session.Id); err != nil {
				t.Fatal(err)
			}
			if err := DB.First(session, session.Id).Error; err != nil {
				t.Fatal(err)
			}
			idle, abs := int64(SessionIdleSecondsUser), int64(SessionAbsSecondsUser)
			if role == common.RoleAdminUser {
				idle, abs = SessionIdleSecondsAdmin, SessionAbsSecondsAdmin
			}
			if session.PendingMFA || session.StepUpAt < before || session.ExpiresAt < before+abs || session.IdleUntil < before+idle {
				t.Fatalf("MFA 激活后未设置正式会话期限: %+v", session)
			}
			if _, _, err := ValidateUserSession(token, false); err != nil {
				t.Fatal(err)
			}
			if err := ActivatePendingSession(session.Id); err == nil {
				t.Fatal("不能重复激活正式会话")
			}
		})
	}
}

func TestActivatePendingSessionRejectsInvalidSession(t *testing.T) {
	setupUsageJudgeDB(t)
	if err := DB.AutoMigrate(&User{}, &UserSession{}); err != nil {
		t.Fatal(err)
	}
	user := User{Username: "mfa-invalid", Role: common.RoleAdminUser, Status: common.UserStatusEnabled}
	if err := DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"expires_at", "idle_until", "revoked_at"} {
		_, session, err := CreateUserSession(&user, "", "", true, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := DB.Model(session).Update(field, time.Now().Unix()-1).Error; err != nil {
			t.Fatal(err)
		}
		if err := ActivatePendingSession(session.Id); err == nil {
			t.Fatalf("不应激活 %s 无效的会话", field)
		}
	}
}
