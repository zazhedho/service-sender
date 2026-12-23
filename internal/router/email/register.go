package email

import (
	"github.com/gin-gonic/gin"

	httpshared "service-sender/internal/handlers/http/shared"
	"service-sender/internal/router/module"
)

func Register(r gin.IRouter, d module.Deps) error {
	w := wire(d)
	group := r.Group("/email", httpshared.RequireAPIKey(d.Config.API.Key))
	group.POST("/send", w.handler.Send)
	group.POST("/otp", w.handler.SendOTP)
	group.POST("/password-reset", w.handler.SendPasswordReset)
	return nil
}
