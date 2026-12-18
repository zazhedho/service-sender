package module

import (
	"database/sql"

	"github.com/gin-gonic/gin"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"

	"service-sender/internal/config"
)

type Deps struct {
	Config    config.Config
	DB        *gorm.DB
	SQLDB     *sql.DB
	MCP       *mcpsdk.Server
	Lifecycle *Lifecycle
}

type Entry struct {
	Name     string
	Register func(gin.IRouter, Deps) error
}
