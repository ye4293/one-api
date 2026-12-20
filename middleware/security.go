package middleware

import (
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

// SecurityHeaders 添加基础安全响应头。
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if c.Request.TLS != nil || os.Getenv("COOKIE_SECURE") == "true" {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	}
}

// allowedOrigins 读取 CORS_ALLOW_ORIGINS（逗号分隔），未配置时默认同源。
func allowedOrigins() map[string]struct{} {
	m := map[string]struct{}{}
	candidates := os.Getenv("CORS_ALLOW_ORIGINS")
	if front := os.Getenv("FRONTEND_ORIGIN"); front != "" {
		candidates += "," + front
	}
	for _, o := range strings.Split(candidates, ",") {
		o = strings.TrimSpace(strings.TrimRight(o, "/"))
		if o != "" && o != "*" {
			m[o] = struct{}{}
		}
	}
	return m
}

func sameOrigin(r *http.Request, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return u.Host == r.Host
}

// CSRFProtect 对携带 Cookie 的非安全请求校验 Origin/Referer；Bearer 认证天然免疫 CSRF。
func CSRFProtect() gin.HandlerFunc {
	return func(c *gin.Context) {
		m := c.Request.Method
		if m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions {
			c.Next()
			return
		}
		// Bearer 认证不依赖浏览器自动附带凭据
		if strings.HasPrefix(c.GetHeader("Authorization"), "Bearer ") {
			c.Next()
			return
		}
		origin := c.GetHeader("Origin")
		if origin == "" {
			if ref := c.GetHeader("Referer"); ref != "" {
				origin = ref
			}
		}
		if origin == "" {
			// 没有 Cookie 会话时不存在浏览器自动附带凭据的风险（例如服务端 Bearer 之外的内部调用）。
			if _, err := c.Cookie(SessionCookieName); err == nil {
				c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "缺少来源信息，请求被拒绝"})
				c.Abort()
				return
			}
			c.Next()
			return
		}
		if !sameOrigin(c.Request, origin) {
			if _, ok := allowedOrigins()[strings.TrimRight(origin, "/")]; !ok {
				c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "跨站请求被拒绝"})
				c.Abort()
				return
			}
		}
		c.Next()
	}
}
