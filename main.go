package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	mcpHandler "service-sender/internal/handlers/mcp"
	"service-sender/internal/router"
	"service-sender/pkg/config"
	"service-sender/pkg/logger"
	"service-sender/pkg/mailer"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
)

func FailOnError(err error, msg string) {
	if err != nil {
		log.Fatalf("%s: initialization failed", msg)
	}
}

func main() {
	configureServerEnvironment()
	mcpConfig, err := config.LoadMCPConfig()
	FailOnError(err, "Invalid MCP configuration")

	var port, appName string
	flag.StringVar(&port, "port", os.Getenv("PORT"), "port of the service")
	flag.StringVar(&appName, "appname", os.Getenv("APP_NAME"), "service name")
	flag.Parse()
	logger.WriteLog(logger.LogLevelInfo, "APP: "+appName+"; PORT: "+port)

	routes := router.NewRoutes()
	routes.EmailRoutes()

	logger.WriteLog(logger.LogLevelInfo, "All routes registered successfully")

	var mcpServer *http.Server
	if mcpConfig.Enabled {
		sender, senderErr := mailer.NewBrevoSenderFromEnv()
		FailOnError(senderErr, "Failed to configure MCP email sender")
		emailAppName, nameErr := mcpEmailAppName()
		FailOnError(nameErr, "Invalid MCP email app name")
		mcpServer = &http.Server{
			Addr:              mcpConfig.Addr,
			Handler:           mcpHandler.NewHTTPHandler(mcpConfig, mcpEmailServices(mcpConfig, *sender), emailAppName),
			ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second,
			ReadTimeout: 35 * time.Second, WriteTimeout: 35 * time.Second,
		}
	}
	serverContext, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	err = serveHTTPServers(serverContext, &http.Server{Addr: fmt.Sprintf(":%s", port), Handler: routes.App, ReadHeaderTimeout: 10 * time.Second}, mcpServer)
	FailOnError(err, "Failed run service")
}

func configureServerEnvironment() {
	if timeZone, err := time.LoadLocation("Asia/Jakarta"); err != nil {
		logger.WriteLog(logger.LogLevelError, "time.LoadLocation - Error: "+err.Error())
	} else {
		time.Local = timeZone
	}

	if err := godotenv.Load(".env"); err != nil && os.Getenv("APP_ENV") == "" {
		log.Fatalf("Error app environment")
	}

	myAddr := "unknown"
	addrs, _ := net.InterfaceAddrs()
	for _, address := range addrs {
		if ipNet, ok := address.(*net.IPNet); ok && !ipNet.IP.IsLoopback() {
			if ipNet.IP.To4() != nil {
				myAddr = ipNet.IP.String()
				break
			}
		}
	}

	myAddr += strings.Repeat(" ", 15-len(myAddr))
	os.Setenv("ServerIP", myAddr)
	logger.WriteLog(logger.LogLevelInfo, "Server IP: "+myAddr)
}
