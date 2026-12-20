package middleware

import (
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	cors "github.com/rs/cors/wrapper/gin"
)

func CORS() gin.HandlerFunc {
	options := cors.Options{
		AllowOriginFunc: func(origin string) bool {
			if origin == "" {
				return false
			}
			if origin == os.Getenv("FRONTEND_ORIGIN") {
				return true
			}
			_, ok := allowedOrigins()[strings.TrimRight(origin, "/")]
			return ok
		},
		AllowCredentials: true,
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
	}
	return cors.New(options)
}
