package router

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/middleware"
	"github.com/songquanpeng/one-api/model"
)

// 访问密钥路由白名单必须与真实注册的路由一致，防止路径改名后白名单静默失效或误放行。
func TestApiAccessKeyRoutesExist(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	SetApiRouter(r)
	registered := map[string]bool{}
	for _, rt := range r.Routes() {
		registered[rt.Method+" "+rt.Path] = true
	}
	for route := range middleware.ApiAccessKeyRoutes() {
		if !registered[route] {
			t.Errorf("访问密钥白名单中的路由未注册: %s", route)
		}
	}
	// 用户确认的边界：不能删除渠道、不能批量启用、不能管理用户/选项/凭据。
	for _, forbidden := range []string{
		"DELETE /api/channel/:id", "POST /api/channel/batchdelete", "DELETE /api/channel/disabled",
		"POST /api/user/api_keys", "POST /api/user/token", "PUT /api/option/", "POST /api/user/",
	} {
		if _, ok := middleware.ApiAccessKeyRoutes()[forbidden]; ok {
			t.Errorf("访问密钥白名单不得包含 %s", forbidden)
		}
	}
	for route, scope := range middleware.ApiAccessKeyRoutes() {
		switch scope {
		case model.ScopeChannelRead, model.ScopeChannelWrite, model.ScopeUsageRead:
		default:
			t.Errorf("%s 使用了未知 scope %s", route, scope)
		}
	}
}
