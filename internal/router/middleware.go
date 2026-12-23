package router

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/zazhedho/gokit"
	"github.com/zazhedho/logus"
)

func requestLogger() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		started := time.Now()
		ctx.Next()
		level := logus.LevelInfo
		if ctx.Writer.Status() >= http.StatusInternalServerError {
			level = logus.LevelError
		} else if ctx.Writer.Status() >= http.StatusBadRequest {
			level = logus.LevelWarn
		}
		logus.LogContext(ctx, level, "HTTP", ctx.Request.Method, ctx.Request.URL.Path,
			"status", ctx.Writer.Status(), "latency", time.Since(started), "client_ip", ctx.ClientIP())
	}
}

func bodyLimit(maxBytes int64) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if ctx.Request.ContentLength > maxBytes {
			logID := gokit.RequestID(ctx)
			ctx.AbortWithStatusJSON(http.StatusRequestEntityTooLarge,
				gokit.ErrorResponse(http.StatusRequestEntityTooLarge, gokit.MsgInvalidRequest, logID, "request body too large"))
			return
		}
		ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, maxBytes)
		ctx.Next()
	}
}
