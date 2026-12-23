package router

import (
	"fmt"

	"github.com/gin-gonic/gin"
	"github.com/zazhedho/gokit"

	"service-sender/internal/router/module"
)

func validate(d module.Deps) error {
	var missing []string
	if d.DB == nil {
		missing = append(missing, "DB")
	}
	if d.SQLDB == nil {
		missing = append(missing, "SQLDB")
	}
	if d.Lifecycle == nil {
		missing = append(missing, "Lifecycle")
	}
	if len(missing) > 0 {
		return fmt.Errorf("router deps incomplete: %v", missing)
	}
	return nil
}

func New(d module.Deps) (*gin.Engine, error) {
	if err := validate(d); err != nil {
		return nil, err
	}
	engine := gin.New()
	if err := engine.SetTrustedProxies(d.Config.HTTP.TrustedProxies); err != nil {
		return nil, fmt.Errorf("set trusted proxies: %w", err)
	}
	engine.Use(gokit.RequestIDMiddleware())
	engine.Use(gokit.Recovery())
	engine.Use(gokit.CORS(gokit.CORSOptions{}))
	engine.Use(requestLogger())
	engine.Use(bodyLimit(d.Config.HTTP.MaxBodyBytes))
	registerHealth(engine, d)

	api := engine.Group("/api")
	for _, entry := range modules {
		if err := entry.Register(api, d); err != nil {
			return nil, fmt.Errorf("register %s routes: %w", entry.Name, err)
		}
	}
	return engine, nil
}
