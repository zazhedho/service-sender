package config

import "github.com/zazhedho/gokit"

func mcpFromEnv() MCP {
	return MCP{
		Enabled:     gokit.GetEnv("MCP_ENABLED", false),
		Addr:        gokit.GetEnv("MCP_ADDR", "127.0.0.1:8081"),
		ServerKey:   gokit.GetEnv("MCP_SERVER_KEY", ""),
		BrevoAPIKey: gokit.GetEnv("BREVO_API_KEY", ""),
	}
}
