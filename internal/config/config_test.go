package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	for _, key := range []string{"PG_STATEMENT_TIMEOUT", "MCP_HTTP_TOKEN", "MCP_TRANSPORT", "MCP_TOOL_TIMEOUT", "MCP_MAX_OUTPUT_CHARS", "MCP_MAX_CONCURRENT_EXPLAINS"} {
		t.Setenv(key, "")
	}
	t.Setenv("DATABASE_URL", "postgres://example")
	cfg, err := Load()
	if err != nil || cfg.StatementTimeout != 3*time.Second || cfg.Transport != "stdio" {
		t.Fatal(cfg, err)
	}
	for k, v := range map[string]string{"PG_STATEMENT_TIMEOUT": "500us", "MCP_TOOL_TIMEOUT": "0s", "MCP_MAX_OUTPUT_CHARS": "511", "MCP_MAX_CONCURRENT_EXPLAINS": "11", "MCP_TRANSPORT": "sse", "DATABASE_URL": " "} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, v)
			if _, err := Load(); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
	t.Setenv("MCP_TRANSPORT", "sse")
	t.Setenv("MCP_HTTP_TOKEN", strings.Repeat("x", 32))
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
}
