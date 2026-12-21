package config

import (
	"strings"
	"testing"
)

func TestMCPConfigFromEnv(t *testing.T) {
	t.Setenv("MCP_ENABLED", "true")
	t.Setenv("MCP_ADDR", "127.0.0.1:8091")
	t.Setenv("MCP_SERVER_KEY", "fake-mcp-key")

	cfg := mcpFromEnv()
	if !cfg.Enabled || cfg.Addr != "127.0.0.1:8091" || cfg.ServerKey != "fake-mcp-key" {
		t.Fatalf("MCP config = %+v", cfg)
	}
}

func TestMCPDisabledIgnoresServerKey(t *testing.T) {
	t.Setenv("MCP_ENABLED", "false")
	t.Setenv("MCP_SERVER_KEY", "")

	cfg := mcpFromEnv()
	if cfg.Enabled || cfg.ServerKey != "" {
		t.Fatalf("MCP config = %+v", cfg)
	}
}

func TestMCPConfigLoadsBrevoAPIKey(t *testing.T) {
	t.Setenv("BREVO_API_KEY", "fake-brevo-key")
	if got := mcpFromEnv().BrevoAPIKey; got != "fake-brevo-key" {
		t.Fatalf("Brevo API key = %q, want configured value", got)
	}
}

func TestMCPEnabledRequiresLongServerKey(t *testing.T) {
	cfg := validConfig()
	cfg.MCP = MCP{Enabled: true, Addr: "127.0.0.1:8081", ServerKey: "short-key"}
	problems := cfg.validateMCP()
	if len(problems) != 1 || !strings.Contains(problems[0], "MCP_SERVER_KEY") {
		t.Fatalf("validateMCP = %v, want MCP_SERVER_KEY length error", problems)
	}
}

func TestMCPServerKeyPlaceholderRejectedOutsideDevelopment(t *testing.T) {
	cfg := validConfig()
	cfg.App.Env = "production"
	cfg.MCP = MCP{Enabled: true, Addr: "127.0.0.1:8081", ServerKey: "change_me_" + strings.Repeat("x", 32)}
	problems := cfg.validatePlaceholders()
	if len(problems) != 1 || !strings.Contains(problems[0], "MCP_SERVER_KEY") {
		t.Fatalf("validatePlaceholders = %v, want MCP_SERVER_KEY placeholder error", problems)
	}
}
