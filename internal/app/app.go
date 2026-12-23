package app

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zazhedho/logus"
	"gorm.io/gorm"

	"service-sender/internal/config"
	"service-sender/internal/infrastructure/database"
	"service-sender/internal/infrastructure/mcpserver"
	"service-sender/internal/infrastructure/rabbitmq"
	"service-sender/internal/router"
	"service-sender/internal/router/module"
)

type App struct {
	cfg         config.Config
	db          *gorm.DB
	sqlDB       *sql.DB
	publisher   *rabbitmq.Publisher
	mcp         *mcpsdk.Server
	mcpHTTP     *http.Server
	mcpListener net.Listener
	engine      *gin.Engine
	server      *http.Server
	lifecycle   *module.Lifecycle
	routes      func(*gin.Engine)
	listener    net.Listener
	migrate     func(context.Context) error
	closeMu     sync.Mutex
	closed      bool
}

type deps struct {
	openDB   func(config.Database, string) (*gorm.DB, *sql.DB, error)
	listener net.Listener
	listen   func(context.Context, string, string) (net.Listener, error)
	routes   func(*gin.Engine)
	migrate  func(context.Context) error
}

func Run(ctx context.Context, args []string) error {
	if err := setServerIPEnv(); err != nil {
		return err
	}
	cfg, err := loadConfig(args)
	if err != nil {
		return err
	}
	logus.Logf(logus.LevelInfo, "APP: %s; PORT: %s", cfg.App.Name, cfg.App.Port)
	return execute(ctx, cfg, deps{})
}

func loadConfig(args []string) (config.Config, error) {
	if err := config.LoadDotEnv(".env"); err != nil {
		return config.Config{}, fmt.Errorf("load environment: %w", err)
	}
	cfg := config.FromEnv()
	if err := applyFlags(&cfg, args); err != nil {
		return config.Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return config.Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

func applyFlags(cfg *config.Config, args []string) error {
	flags := flag.NewFlagSet("api", flag.ContinueOnError)
	flags.StringVar(&cfg.App.Port, "port", cfg.App.Port, "port of the service")
	flags.StringVar(&cfg.App.Name, "appname", cfg.App.Name, "service name")
	flags.BoolVar(&cfg.Migrate.Run, "migrate", cfg.Migrate.Run, "run database migration before starting server")
	flags.BoolVar(&cfg.Migrate.Only, "migrate-only", false, "run database migration, then exit without serving")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	return nil
}

func execute(ctx context.Context, cfg config.Config, d deps) (err error) {
	a, err := newApp(ctx, cfg, d)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := a.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if cfg.Migrate.Run || cfg.Migrate.Only {
		if err := a.Migrate(ctx); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	if cfg.Migrate.Only {
		logus.Log(logus.LevelInfo, "Migration finished; not serving (migrate-only)")
		return nil
	}
	if err := a.buildRoutes(); err != nil {
		return err
	}
	return a.Serve(ctx)
}

func New(ctx context.Context, cfg config.Config) (*App, error) {
	return newApp(ctx, cfg, deps{})
}

func newApp(ctx context.Context, cfg config.Config, d deps) (*App, error) {
	loc, err := time.LoadLocation(cfg.App.Timezone)
	if err != nil {
		return nil, fmt.Errorf("load time zone: %w", err)
	}
	if loc.String() != time.Local.String() {
		time.Local = loc
	}
	openDB := d.openDB
	if openDB == nil {
		openDB = database.Open
	}
	a := &App{cfg: cfg, listener: d.listener, migrate: d.migrate, routes: d.routes, lifecycle: &module.Lifecycle{}}
	if a.db, a.sqlDB, err = openDB(cfg.Database, cfg.App.Timezone); err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if !cfg.Migrate.Only {
		queues := make([]rabbitmq.QueueSpec, 0, len(cfg.RabbitMQ.Queues))
		for _, queue := range cfg.RabbitMQ.Queues {
			queues = append(queues, rabbitmq.QueueSpec{Queue: queue.Name, RoutingKey: queue.RoutingKey})
		}
		a.publisher = rabbitmq.New(cfg.RabbitMQ.URL, queues)
	}
	if cfg.MCP.Enabled {
		mcp, handler := mcpserver.New(cfg.MCP)
		a.mcp = mcp
		a.mcpHTTP = &http.Server{
			Addr: cfg.MCP.Addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout: 35 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second,
		}
		listen := d.listen
		if listen == nil {
			listen = (&net.ListenConfig{}).Listen
		}
		if a.mcpListener, err = listen(ctx, "tcp", cfg.MCP.Addr); err != nil {
			_ = a.Close()
			return nil, fmt.Errorf("bind MCP listener: %w", err)
		}
	}
	return a, nil
}

func (a *App) ModuleDeps() module.Deps {
	return module.Deps{Config: a.cfg, DB: a.db, SQLDB: a.sqlDB, MCP: a.mcp, Publisher: a.publisher, Lifecycle: a.lifecycle}
}

func (a *App) buildRoutes() error {
	if a.engine != nil {
		return nil
	}
	engine, err := router.New(a.ModuleDeps())
	if err != nil {
		return fmt.Errorf("initialize routes: %w", err)
	}
	if a.routes != nil {
		a.routes(engine)
	}
	a.engine = engine
	a.server = &http.Server{
		Addr: ":" + a.cfg.App.Port, Handler: engine,
		ReadHeaderTimeout: a.cfg.HTTP.ReadHeaderTimeout, ReadTimeout: a.cfg.HTTP.ReadTimeout,
		WriteTimeout: a.cfg.HTTP.WriteTimeout, IdleTimeout: a.cfg.HTTP.IdleTimeout,
	}
	return nil
}

func (a *App) Handler() http.Handler {
	return a.engine
}

func (a *App) Close() error {
	return a.closeBy(time.Now().Add(a.cfg.HTTP.ShutdownTimeout))
}

func (a *App) closeBy(deadline time.Time) error {
	a.closeMu.Lock()
	defer a.closeMu.Unlock()
	if a.closed {
		return nil
	}
	a.closed = true
	var errs []error
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	if a.lifecycle != nil {
		if err := a.lifecycle.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("stop background work: %w", err))
		}
	}
	if a.publisher != nil {
		if err := a.publisher.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("close RabbitMQ publisher: %w", err))
		}
	}
	if a.mcpHTTP != nil {
		if err := a.mcpHTTP.Close(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs = append(errs, fmt.Errorf("close MCP server: %w", err))
		}
	}
	if a.mcpListener != nil {
		if err := a.mcpListener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			errs = append(errs, fmt.Errorf("close MCP listener: %w", err))
		}
	}
	if a.sqlDB != nil {
		if err := a.sqlDB.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close database: %w", err))
		}
	}
	return errors.Join(errs...)
}

func setServerIPEnv() error {
	serverIP := "unknown"
	addresses, _ := net.InterfaceAddrs()
	for _, address := range addresses {
		if ipNet, ok := address.(*net.IPNet); ok && !ipNet.IP.IsLoopback() && ipNet.IP.To4() != nil {
			serverIP = ipNet.IP.String()
			break
		}
	}
	if err := os.Setenv("SERVER_IP", fmt.Sprintf("%-15s", serverIP)); err != nil {
		return fmt.Errorf("set server IP: %w", err)
	}
	return nil
}
