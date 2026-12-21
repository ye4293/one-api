package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/common/config"
	"github.com/songquanpeng/one-api/common/helper"
	"github.com/songquanpeng/one-api/common/logger"
	"github.com/songquanpeng/one-api/middleware"
	"github.com/songquanpeng/one-api/model"
)

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	TotpCode string `json:"totp_code"`
}

func Login(c *gin.Context) {
	if !config.PasswordLoginEnabled {
		c.JSON(http.StatusOK, gin.H{
			"message": "The administrator has turned off password login",
			"success": false,
		})
		return
	}
	var loginRequest LoginRequest
	err := json.NewDecoder(c.Request.Body).Decode(&loginRequest)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"message": "Invalid parameter",
			"success": false,
		})
		return
	}
	username := loginRequest.Username
	password := loginRequest.Password
	if username == "" || password == "" {
		c.JSON(http.StatusOK, gin.H{
			"message": "Invalid parameter",
			"success": false,
		})
		return
	}
	user := model.User{
		Username: username,
		Password: password,
	}
	err = user.ValidateAndFill()
	if err != nil {
		auditlog.SetAction(c, "auth.login_failed")
		auditlog.SetActor(c, 0, username)
		auditlog.SetSuccess(c, false)
		auditlog.SetDetail(c, map[string]any{"reason": err.Error()})
		c.JSON(http.StatusOK, gin.H{
			"message": err.Error(),
			"success": false,
		})
		return
	}
	// 管理员或已启用 MFA 的账号：先完成 TOTP 校验再建立正式会话。
	// 管理员尚未绑定 MFA 时，允许密码通过后进入受限的待绑定会话（setupLogin 会标记 pending）。
	requireMFA := user.Role >= common.RoleAdminUser || user.TotpEnabled
	if requireMFA && user.TotpEnabled {
		if loginRequest.TotpCode == "" {
			auditlog.SetAction(c, "auth.login_mfa_required")
			auditlog.SetActor(c, user.Id, user.Username)
			auditlog.SetSuccess(c, false)
			c.JSON(http.StatusOK, gin.H{
				"success":      false,
				"message":      "请输入 MFA 验证码",
				"mfa_required": true,
			})
			return
		}
		if !common.VerifyTOTP(user.TotpSecret, loginRequest.TotpCode) {
			auditlog.SetAction(c, "auth.login_failed")
			auditlog.SetActor(c, user.Id, user.Username)
			auditlog.SetSuccess(c, false)
			auditlog.SetDetail(c, map[string]any{"reason": "mfa_failed"})
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "MFA 验证码错误"})
			return
		}
	}
	c.Set("mfa_verified", true)
	auditlog.SetAction(c, "auth.login")
	auditlog.SetActor(c, user.Id, user.Username)
	auditlog.SetSuccess(c, true)
	setupLogin(&user, c)
}

// sessionCookieAge 是 Cookie 的 Max-Age；实际有效性仍由服务端会话表的空闲/绝对超时决定。
const sessionCookieAge = model.SessionAbsSecondsUser

// setSessionCookie 写入 HttpOnly + SameSite=Lax 的会话 Cookie（生产环境加 Secure）。
func setSessionCookie(c *gin.Context, token string, admin bool) {
	age := sessionCookieAge
	if admin {
		age = model.SessionAbsSecondsAdmin
	}
	secure := c.Request.TLS != nil || config.ServerAddress[:min(8, len(config.ServerAddress))] == "https://" || os.Getenv("COOKIE_SECURE") == "true"
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(middleware.SessionCookieName, token, age, "/api", "", secure, true)
}

func clearSessionCookie(c *gin.Context) {
	secure := c.Request.TLS != nil || os.Getenv("COOKIE_SECURE") == "true"
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(middleware.SessionCookieName, "", -1, "/api", "", secure, true)
}

// currentSessionToken 提取当前请求携带的会话 token。
func currentSessionToken(c *gin.Context) string {
	if auth := c.GetHeader("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	if token, err := c.Cookie(middleware.SessionCookieName); err == nil {
		return token
	}
	return ""
}

// setupLogin 完成登录：管理员必须已启用 MFA，否则返回 pending 会话等待绑定/验证。
func setupLogin(user *model.User, c *gin.Context) {
	// 清理旧的 Cookie 会话
	if old := sessions.Default(c); old.Get("username") != nil {
		old.Clear()
		_ = old.Save()
	}
	isAdmin := user.Role >= common.RoleAdminUser
	// 管理员未绑定 TOTP 时必须先完成绑定；已启用 TOTP 的账号若经 OAuth 登录也需补验。
	pendingMFA := (isAdmin && !user.TotpEnabled) || (user.TotpEnabled && !c.GetBool("mfa_verified"))
	// 本次登录已完成密码 + TOTP 强认证时直接开启 step-up 窗口，避免登录后首个敏感操作立刻被要求再次验证。
	stepUp := !pendingMFA && c.GetBool("mfa_verified")
	token, _, err := model.CreateUserSession(user, c.ClientIP(), c.Request.UserAgent(), pendingMFA, stepUp)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "会话创建失败"})
		return
	}
	setSessionCookie(c, token, isAdmin)
	auditlog.SetAction(c, "auth.login")
	auditlog.SetActor(c, user.Id, user.Username)
	auditlog.SetSuccess(c, true)
	auditlog.SetDetail(c, map[string]any{"login_user_id": user.Id, "role": user.Role, "mfa_pending": pendingMFA})
	if pendingMFA {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
			"data": gin.H{
				"id":                 user.Id,
				"username":           user.Username,
				"display_name":       user.DisplayName,
				"email":              user.Email,
				"role":               user.Role,
				"session_token":      token,
				"mfa_required":       true,
				"mfa_setup_required": !user.TotpEnabled,
			},
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "",
		"success": true,
		"data": gin.H{
			"id":            user.Id,
			"username":      user.Username,
			"display_name":  user.DisplayName,
			"email":         user.Email,
			"role":          user.Role,
			"session_token": token,
		},
	})
}

// Logout 吊销服务端会话并清除 Cookie。无有效会话时直接返回 success。
func Logout(c *gin.Context) {
	auditlog.SetAction(c, "auth.logout")
	if token := currentSessionToken(c); token != "" {
		if sess, user, err := model.ValidateUserSession(token, true); err == nil {
			auditlog.SetActor(c, user.Id, user.Username)
			_ = model.RevokeSession(sess.Id)
		}
	}
	clearSessionCookie(c)
	auditlog.SetSuccess(c, true)
	c.JSON(http.StatusOK, gin.H{
		"message": "",
		"success": true,
	})
}

func Register(c *gin.Context) {
	if !selfRegistrationAllowed(c) {
		c.JSON(http.StatusOK, gin.H{
			"message": "The administrator has closed new user registration",
			"success": false,
		})
		return
	}
	if !config.PasswordRegisterEnabled {
		c.JSON(http.StatusOK, gin.H{
			"message": "The administrator has turned off registration through password. Please use third-party account verification to register.",
			"success": false,
		})
		return
	}
	var user model.User
	err := json.NewDecoder(c.Request.Body).Decode(&user)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid parameter",
		})
		return
	}
	if err := common.Validate.Struct(&user); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Input is illegal " + err.Error(),
		})
		return
	}
	if config.EmailVerificationEnabled {
		if user.Email == "" || user.VerificationCode == "" {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "The administrator has enabled email verification. Please enter your email address and verification code.",
			})
			return
		}
		if !common.VerifyCodeWithKey(user.Email, user.VerificationCode, common.EmailVerificationPurpose) {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "The verification code is wrong or expired",
			})
			return
		}
	}
	affCode := user.AffCode // this code is the inviter's code, not the user's own code
	inviterId, _ := model.GetUserIdByAffCode(affCode)
	cleanUser := model.User{
		Username:    user.Username,
		Password:    user.Password,
		DisplayName: user.Username,
		InviterId:   inviterId,
		AccessToken: helper.GetUUID(),
	}
	if config.EmailVerificationEnabled {
		cleanUser.Email = user.Email
	}
	if err := cleanUser.Insert(inviterId); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func GetAllUsers(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	if page < 0 {
		page = 0
	}
	pagesize, _ := strconv.Atoi(c.Query("pagesize"))
	currentPage := page
	users, total, err := model.GetCurrentPageUsersAndCount(page, pagesize)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"list":        users,
			"currentPage": currentPage,
			"pageSize":    pagesize,
			"total":       total,
		},
	})
	return
}

func SearchUsers(c *gin.Context) {
	keyword := c.Query("keyword")
	pageStr := c.Query("page")
	pageSizeStr := c.Query("pagesize")
	statusStr := c.Query("status") // 获取状态参数

	page, err := strconv.Atoi(pageStr)
	if err != nil || page < 1 {
		page = 1
	}

	pagesize, err := strconv.Atoi(pageSizeStr)
	if err != nil || pagesize <= 0 {
		pagesize = 10
	}

	var status *int
	if statusStr != "" {
		statusInt, err := strconv.Atoi(statusStr)
		if err == nil && (statusInt == 1 || statusInt == 2) {
			status = &statusInt
		}
	}

	currentPage := page
	users, total, err := model.SearchUsersAndCount(keyword, page, pagesize, status) // 将状态参数传递给函数
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"list":        users,
			"currentPage": currentPage,
			"pageSize":    pagesize,
			"total":       total,
		},
	})
	return
}

func GetUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	myRole := c.GetInt("role")
	if myRole <= user.Role && myRole != common.RoleRootUser {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Do not have the right to obtain information about users of the same level or higher",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    user,
	})
	return
}

// func GetUserDashboard(c *gin.Context) {
// 	id := c.GetInt("id")
// 	now := time.Now()
// 	startOfDay := now.Truncate(24*time.Hour).AddDate(0, 0, -6).Unix()
// 	endOfDay := now.Truncate(24 * time.Hour).Add(24*time.Hour - time.Second).Unix()

// 	dashboards, err := model.SearchLogsByDayAndModel(id, int(startOfDay), int(endOfDay))
// 	if err != nil {
// 		c.JSON(http.StatusOK, gin.H{
// 			"success": false,
// 			"message": "无法获取统计信息",
// 			"data":    nil,
// 		})
// 		return
// 	}
// 	c.JSON(http.StatusOK, gin.H{
// 		"success": true,
// 		"message": "",
// 		"data":    dashboards,
// 	})
// 	return
// }

func GenerateAccessToken(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id := c.GetInt("id")
	user, err := model.GetUserById(id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	auditlog.SetAction(c, "user.access_token_regenerate")
	auditlog.SetResource(c, "user", strconv.Itoa(user.Id))
	auditlog.SetDetail(c, map[string]any{"username": user.Username})
	token, session, err := model.RotateManagementSession(user, c.GetInt("session_id"), c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	auditlog.SetSuccess(c, true)
	c.JSON(http.StatusOK, gin.H{
		"success":              true,
		"message":              "管理令牌已生成，旧管理令牌已失效",
		"data":                 token,
		"expires_at":           session.ExpiresAt,
		"idle_timeout_seconds": session.IdleUntil - session.CreatedAt,
		"step_up_seconds":      model.SessionStepUpWindowSecs,
	})
	return
}

func GetAffCode(c *gin.Context) {
	id := c.GetInt("id")
	user, err := model.GetUserById(id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	if user.AffCode == "" {
		user.AffCode = helper.GetRandomString(4)
		if err := user.Update(false); err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    user.AffCode,
	})
	return
}

func GetSelf(c *gin.Context) {
	id := c.GetInt("id")
	user, err := model.GetUserById(id, false)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    user,
	})
	return
}

func UpdateUser(c *gin.Context) {
	var updatedUser model.User
	err := json.NewDecoder(c.Request.Body).Decode(&updatedUser)
	if err != nil || updatedUser.Id == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid parameter",
		})
		return
	}
	if updatedUser.Password == "" {
		updatedUser.Password = "$I_LOVE_U" // make Validator happy :)
	}
	if err := common.Validate.Struct(&updatedUser); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "输入不合法 " + err.Error(),
		})
		return
	}
	originUser, err := model.GetUserById(updatedUser.Id, false)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	myRole := c.GetInt("role")
	if myRole <= originUser.Role && myRole != common.RoleRootUser {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无权更新同权限等级或更高权限等级的用户信息",
		})
		return
	}
	if myRole <= updatedUser.Role && myRole != common.RoleRootUser {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无权将其他用户权限等级提升到大于等于自己的权限等级",
		})
		return
	}
	if updatedUser.Password == "$I_LOVE_U" {
		updatedUser.Password = "" // rollback to what it should be
	}
	updatePassword := updatedUser.Password != ""
	auditlog.SetAction(c, "user.update")
	auditlog.SetResource(c, "user", strconv.Itoa(updatedUser.Id))
	auditlog.SetDetail(c, map[string]any{
		"target_username":  originUser.Username,
		"role":             updatedUser.Role,
		"status":           updatedUser.Status,
		"quota":            updatedUser.Quota,
		"group":            updatedUser.Group,
		"password_changed": updatePassword,
	})
	if err := updatedUser.Update(updatePassword); err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	// 密码变更：吊销目标用户全部会话；管理员改自己时保留当前会话。
	if updatePassword {
		except := 0
		if updatedUser.Id == c.GetInt("id") {
			except = c.GetInt("session_id")
		}
		_ = model.RevokeUserSessions(updatedUser.Id, except)
		_ = model.DB.Model(&model.User{}).Where("id = ?", updatedUser.Id).Update("access_token", helper.GetUUID()).Error
	}
	// ChannelRatios 可能需要清空（''），GORM Updates(struct) 会跳过零值字段，
	// 所以若前后值不同则直接按列更新一次。
	if updatedUser.ChannelRatios != originUser.ChannelRatios {
		if err := model.DB.Model(&model.User{}).Where("id = ?", updatedUser.Id).Update("channel_ratios", updatedUser.ChannelRatios).Error; err != nil {
			logger.Error(c.Request.Context(), "failed to update channel_ratios: "+err.Error())
		}
		model.InvalidateUserChannelRatiosCache(updatedUser.Id)
	}
	if originUser.Quota != updatedUser.Quota {
		model.RecordLog(originUser.Id, model.LogTypeManage, fmt.Sprintf("管理员将用户额度从 %s修改为 %s", common.LogQuota(originUser.Quota), common.LogQuota(updatedUser.Quota)))
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func UpdateSelf(c *gin.Context) {
	// body, err := io.ReadAll(c.Request.Body)
	// logger.SysLog(fmt.Sprintf("body:%s", string(body)))
	var req struct {
		model.User
		OldPassword string `json:"old_password"`
	}
	err := json.NewDecoder(c.Request.Body).Decode(&req)
	if err != nil {
		logger.Info(c.Request.Context(), fmt.Sprintf("err:%s", err))
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid parameter",
		})
		return
	}
	user := req.User
	if user.Password != "" {
		if !sessionWithinStepUp(c) {
			c.JSON(http.StatusForbidden, gin.H{
				"success":       false,
				"message":       "修改密码需要重新验证，请先完成密码与 MFA 验证",
				"reauth_needed": true,
			})
			return
		}
		current, err := model.GetUserById(c.GetInt("id"), true)
		if err != nil || req.OldPassword == "" || !common.ValidatePasswordAndHash(req.OldPassword, current.Password) {
			c.JSON(http.StatusOK, gin.H{"success": false, "message": "旧密码错误"})
			return
		}
	}
	if user.Password == "" {
		user.Password = "$I_LOVE_U" // make Validator happy :)
	}
	if err := common.Validate.Struct(&user); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "输入不合法 " + err.Error(),
		})
		return
	}

	cleanUser := model.User{
		Id:                  c.GetInt("id"),
		Username:            user.Username,
		Password:            user.Password,
		DisplayName:         user.DisplayName,
		UserRemindThreshold: user.UserRemindThreshold,
	}
	if user.Password == "$I_LOVE_U" {
		user.Password = "" // rollback to what it should be
		cleanUser.Password = ""
	}
	updatePassword := user.Password != ""
	auditlog.SetAction(c, "user.update_self")
	auditlog.SetResource(c, "user", strconv.Itoa(cleanUser.Id))
	auditlog.SetDetail(c, map[string]any{"username": cleanUser.Username, "password_changed": updatePassword})
	if err := cleanUser.Update(updatePassword); err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	if updatePassword {
		_ = model.RevokeUserSessions(cleanUser.Id, c.GetInt("session_id"))
		_ = model.DB.Model(&model.User{}).Where("id = ?", cleanUser.Id).Update("access_token", helper.GetUUID()).Error
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func BatchDelteUser(c *gin.Context) {
	var request struct {
		Ids []int `json:"ids"`
	}

	if err := c.BindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid request body",
		})
		return
	}
	if len(request.Ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "No IDs provided for deletion",
		})
		return
	}
	auditlog.SetAction(c, "user.batch_delete")
	auditlog.SetResource(c, "user", "")
	auditlog.SetDetail(c, map[string]any{"ids": request.Ids})
	myRole := c.GetInt("role")

	// 对于每个ID，检查当前用户是否有权限删除
	for _, id := range request.Ids {
		originUser, err := model.GetUserById(id, false)
		if err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
		if myRole <= originUser.Role {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "无权删除同权限等级或更高权限等级的用户",
			})
			return
		}
	}

	// 如果所有检查都通过，则执行批量删除
	err := model.DeleteUsersByIds(request.Ids)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "用户删除成功",
	})
}

func DeleteUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	originUser, err := model.GetUserById(id, false)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	myRole := c.GetInt("role")
	if myRole <= originUser.Role {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无权删除同权限等级或更高权限等级的用户",
		})
		return
	}
	err = model.DeleteUserById(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func DeleteSelf(c *gin.Context) {
	id := c.GetInt("id")
	user, _ := model.GetUserById(id, false)

	if user.Role == common.RoleRootUser {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "不能删除超级管理员账户",
		})
		return
	}

	auditlog.SetAction(c, "user.delete_self")
	auditlog.SetResource(c, "user", strconv.Itoa(id))
	err := model.DeleteUserById(id)
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func CreateUser(c *gin.Context) {
	var user model.User
	err := json.NewDecoder(c.Request.Body).Decode(&user)
	if err != nil || user.Username == "" || user.Password == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid parameter",
		})
		return
	}
	if err := common.Validate.Struct(&user); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "输入不合法 " + err.Error(),
		})
		return
	}
	if user.DisplayName == "" {
		user.DisplayName = user.Username
	}
	myRole := c.GetInt("role")
	if user.Role >= myRole {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无法创建权限大于等于自己的用户",
		})
		return
	}
	// Even for admin users, we cannot fully trust them!
	cleanUser := model.User{
		Username:    user.Username,
		Password:    user.Password,
		DisplayName: user.DisplayName,
	}
	auditlog.SetAction(c, "user.create")
	auditlog.SetDetail(c, map[string]any{"username": cleanUser.Username, "display_name": cleanUser.DisplayName})
	if err := cleanUser.Insert(0); err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	auditlog.SetResource(c, "user", strconv.Itoa(cleanUser.Id))
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

type ManageRequest struct {
	Username string `json:"username"`
	Action   string `json:"action"`
}

// ManageUser Only admin user can do this
func ManageUser(c *gin.Context) {
	var req ManageRequest
	err := json.NewDecoder(c.Request.Body).Decode(&req)

	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid parameter",
		})
		return
	}
	user := model.User{
		Username: req.Username,
	}
	// Fill attributes
	model.DB.Where(&user).First(&user)
	if user.Id == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "用户不存在",
		})
		return
	}
	myRole := c.GetInt("role")
	if myRole <= user.Role && myRole != common.RoleRootUser {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无权更新同权限等级或更高权限等级的用户信息",
		})
		return
	}
	switch req.Action {
	case "disable":
		user.Status = common.UserStatusDisabled
		if user.Role == common.RoleRootUser {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "无法禁用超级管理员用户",
			})
			return
		}
	case "enable":
		user.Status = common.UserStatusEnabled
	case "delete":
		if user.Role == common.RoleRootUser {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "无法删除超级管理员用户",
			})
			return
		}
		if err := user.Delete(); err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": err.Error(),
			})
			return
		}
	case "promote":
		if myRole != common.RoleRootUser {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "普通管理员用户无法提升其他用户为管理员",
			})
			return
		}
		if user.Role >= common.RoleAdminUser {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "该用户已经是管理员",
			})
			return
		}
		user.Role = common.RoleAdminUser
	case "demote":
		if user.Role == common.RoleRootUser {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "无法降级超级管理员用户",
			})
			return
		}
		if user.Role == common.RoleCommonUser {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "该用户已经是普通用户",
			})
			return
		}
		user.Role = common.RoleCommonUser
	}

	auditlog.SetAction(c, "user.manage")
	auditlog.SetResource(c, "user", strconv.Itoa(user.Id))
	auditlog.SetDetail(c, map[string]any{"target_username": user.Username, "manage_action": req.Action, "role": user.Role, "status": user.Status})
	if err := user.Update(false); err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	clearUser := model.User{
		Role:   user.Role,
		Status: user.Status,
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    clearUser,
	})
	return
}

func EmailBind(c *gin.Context) {
	email := c.Query("email")
	code := c.Query("code")
	if !common.VerifyCodeWithKey(email, code, common.EmailVerificationPurpose) {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "验证码错误或已过期",
		})
		return
	}
	id := c.GetInt("id")
	user := model.User{
		Id: id,
	}
	err := user.FillUserById()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	user.Email = email
	auditlog.SetAction(c, "user.email_bind")
	auditlog.SetResource(c, "user", strconv.Itoa(id))
	auditlog.SetDetail(c, map[string]any{"email": email})
	// no need to check if this email already taken, because we have used verification code to check it
	err = user.Update(false)
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	if user.Role == common.RoleRootUser {
		config.RootUserEmail = email
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Bind email successfuly",
	})
	return
}

type topUpRequest struct {
	Key string `json:"key"`
}

func TopUp(c *gin.Context) {
	req := topUpRequest{}
	err := c.ShouldBindJSON(&req)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	id := c.GetInt("id")
	quota, err := model.Redeem(req.Key, id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    quota,
	})
	return
}
