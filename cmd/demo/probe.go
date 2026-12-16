package main

import (
	"context"
	"errors"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
)

// Capture the actual RPC envelopes at the transport boundary. Only an
// explicitly traced request is recorded, never process arguments or env.
type exchange struct {
	Request  transport.JSONRPCRequest   `json:"request"`
	Response *transport.JSONRPCResponse `json:"response"`
}
type traceKey struct{}
type tracedStdio struct{ *transport.Stdio }

func (t *tracedStdio) SendRequest(ctx context.Context, req transport.JSONRPCRequest) (*transport.JSONRPCResponse, error) {
	res, err := t.Stdio.SendRequest(ctx, req)
	if trace, ok := ctx.Value(traceKey{}).(*exchange); ok && err == nil {
		trace.Request = req
		trace.Response = res
	}
	return res, err
}

// This path has only a read-only MCP client. It cannot inspect lab state,
// run workload SQL, or discover which fault the simulator chose.
func probe(ctx context.Context, cli *client.Client, tool string) (*exchange, error) {
	var trace exchange
	ctx = context.WithValue(ctx, traceKey{}, &trace)
	if tool == "tools/list" {
		if _, err := cli.ListToolsByPage(ctx, mcp.ListToolsRequest{}); err != nil {
			return nil, err
		}
	} else {
		var req mcp.CallToolRequest
		req.Params.Name = tool
		switch tool {
		case "check_locks_and_bloat":
			req.Params.Arguments = map[string]any{"min_tx_sec": 0, "limit": 10}
		case "inspect_broker_lag":
			req.Params.Arguments = map[string]any{}
		case "inspect_slow_queries":
			req.Params.Arguments = map[string]any{"min_mean_ms": 0, "limit": 10}
		case "explain_query":
			req.Params.Arguments = map[string]any{"sql": historySQL + "42", "analyze": true}
		default:
			return nil, errInput
		}
		if _, err := cli.CallTool(ctx, req); err != nil {
			return nil, err
		}
	}
	if trace.Response == nil {
		return nil, errors.New("missing MCP response")
	}
	return &trace, nil
}
