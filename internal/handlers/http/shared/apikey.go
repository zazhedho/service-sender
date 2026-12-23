package shared

import (
	"crypto/subtle"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/zazhedho/gokit"
)

func RequireAPIKey(key string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		provided := ctx.GetHeader("X-API-Key")
		if key == "" || len(provided) != len(key) || subtle.ConstantTimeCompare([]byte(provided), []byte(key)) != 1 {
			logID := gokit.RequestID(ctx)
			ctx.AbortWithStatusJSON(http.StatusUnauthorized, gokit.ErrorResponse(http.StatusUnauthorized, gokit.MsgInvalidRequest, logID, "Invalid API key"))
			return
		}
		ctx.Next()
	}
}
