package router

import (
	"net/http"

	"github.com/gin-gonic/gin"

	emailHandler "service-sender/internal/handlers/http/email"
	emailService "service-sender/internal/services/email"
	"service-sender/middlewares"
	"service-sender/pkg/logger"
	"service-sender/pkg/mailer"
)

type Routes struct {
	App *gin.Engine
}

func (r *Routes) EmailRoutes() {
	var sender mailer.EmailSender
	configuredSender, err := mailer.NewBrevoSenderFromEnv()
	if err != nil {
		logger.WriteLog(logger.LogLevelError, "Email sender not configured: "+err.Error())
	} else {
		sender = configuredSender
	}

	svc := emailService.NewEmailService(sender)
	h := emailHandler.NewEmailHandler(svc)
	group := r.App.Group("/api/email")
	group.POST("/send", middlewares.APIKeyMiddleware("EMAIL_API_KEY"), h.SendEmail)
}

func NewRoutes() *Routes {
	app := gin.Default()

	app.Use(middlewares.CORS())
	app.Use(gin.CustomRecovery(middlewares.ErrorHandler))
	app.Use(middlewares.SetContextId())
	app.Use(middlewares.RequestLogger())

	app.GET("/healthcheck", func(ctx *gin.Context) {
		logger.WriteLogWithContext(ctx, logger.LogLevelDebug, "ClientIP: "+ctx.ClientIP())
		ctx.JSON(http.StatusOK, gin.H{"message": "OK!!"})
	})

	return &Routes{App: app}
}
