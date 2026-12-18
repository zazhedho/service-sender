package message

import (
	"github.com/gin-gonic/gin"

	httpshared "service-sender/internal/handlers/http/shared"
	"service-sender/internal/router/module"
)

func Register(r gin.IRouter, d module.Deps) error {
	w, err := wire(d)
	if err != nil {
		return err
	}
	group := r.Group("/messages", httpshared.RequireAPIKey(d.Config.API.Key))
	group.GET("/:job_id", w.handler.Get)
	return nil
}
