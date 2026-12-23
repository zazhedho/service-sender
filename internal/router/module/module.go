package module

import (
	"database/sql"

	"github.com/gin-gonic/gin"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"

	"service-sender/internal/config"
	"service-sender/internal/infrastructure/rabbitmq"
)

type Deps struct {
	Config    config.Config
	DB        *gorm.DB
	SQLDB     *sql.DB
	MCP       *mcpsdk.Server
	Publisher *rabbitmq.Publisher
	Lifecycle *Lifecycle
}

type Entry struct {
	Name     string
	Register func(gin.IRouter, Deps) error
}
