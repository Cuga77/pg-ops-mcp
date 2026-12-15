//go:build compose

package integration

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
)

// Exercises both the authenticated SSE connection and its POST endpoint.
func TestCompose(t *testing.T) {
	token := os.Getenv("MCP_HTTP_TOKEN")
	if token == "" {
		t.Fatal("MCP_HTTP_TOKEN missing")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cli, err := client.NewSSEMCPClient("http://127.0.0.1:8080/sse", client.WithHeaders(map[string]string{"Authorization": "Bearer " + token}))
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if err := cli.Start(ctx); err != nil {
		t.Fatal(err)
	}
	var init mcp.InitializeRequest
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "compose-test", Version: "1"}
	if _, err := cli.Initialize(ctx, init); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, expected string
		args           map[string]any
	}{
		{"explain_query", "Node Type", map[string]any{"sql": "SELECT id FROM orders LIMIT 1"}},
		{"inspect_slow_queries", "opsdb", map[string]any{"min_mean_ms": 0}},
		{"check_locks_and_bloat", "dead_tuple_stats", map[string]any{}},
		{"inspect_broker_lag", "orders_worker", map[string]any{"stream_filter": "ORDERS"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var req mcp.CallToolRequest
			req.Params.Name = tc.name
			req.Params.Arguments = tc.args
			res, err := cli.CallTool(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			if res.IsError || len(res.Content) != 1 {
				t.Fatalf("tool failed: %v", res.Content)
			}
			text, ok := res.Content[0].(mcp.TextContent)
			if !ok || !json.Valid([]byte(text.Text)) || !strings.Contains(text.Text, tc.expected) {
				t.Fatalf("missing %s in response", tc.expected)
			}
		})
	}
}
