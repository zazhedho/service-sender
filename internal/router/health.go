package router

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/zazhedho/logus"

	"service-sender/internal/router/module"
)

const readyTimeout = 2 * time.Second

func registerHealth(r gin.IRouter, d module.Deps) {
	r.GET("/healthcheck", func(ctx *gin.Context) {
		logus.LogContext(ctx, logus.LevelDebug, "ClientIP:", ctx.ClientIP())
		ctx.JSON(http.StatusOK, gin.H{"message": "OK!!"})
	})
	r.GET("/readyz", func(ctx *gin.Context) {
		if d.Lifecycle.Draining() {
			ctx.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
			return
		}
		pingCtx, cancel := context.WithTimeout(ctx.Request.Context(), readyTimeout)
		defer cancel()
		if err := d.SQLDB.PingContext(pingCtx); err != nil {
			logus.LogContext(ctx, logus.LevelWarn, "readyz; database ping failed:", err)
			ctx.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable"})
			return
		}
		ctx.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
}
