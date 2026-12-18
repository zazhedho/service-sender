package config

import "testing"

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
