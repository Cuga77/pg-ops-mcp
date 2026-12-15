package mcp

import (
	"context"

	"pg-ops-mcp/internal/security"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func (h handlers) registerTools(s *server.MCPServer) {
	add := func(tool mcp.Tool, run func(context.Context, mcp.CallToolRequest) (any, error)) {
		s.AddTool(tool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			result, err := h.call(ctx, tool.Name, func(ctx context.Context) (any, error) { return run(ctx, req) })
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultText(result), nil
		})
	}
	limit := mcp.WithInteger("limit", mcp.Min(1), mcp.Max(100), mcp.Description("Maximum rows per section (default 20)."))
	add(mcp.NewTool("explain_query",
		mcp.WithDescription("Plan one supported SELECT. Execution requires explicit analyze=true."),
		mcp.WithString("sql", mcp.Required(), mcp.MinLength(1), mcp.MaxLength(security.MaxSQLBytes), mcp.Description("SELECT with concrete, non-sensitive literals.")),
		mcp.WithBoolean("analyze", mcp.Description("Execute the query and collect buffer statistics (default false).")),
	), func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
		return h.svc.ExplainQuery(ctx, req.GetString("sql", ""), req.GetBool("analyze", false))
	})
	add(mcp.NewTool("inspect_slow_queries",
		mcp.WithDescription("Statements in this database ordered by total execution time, excluding the diagnostic role."),
		mcp.WithNumber("min_mean_ms", mcp.Min(0), mcp.Description("Minimum mean duration in milliseconds (default 10).")), limit,
	), func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
		return h.svc.InspectSlowQueries(ctx, req.GetFloat("min_mean_ms", 10), req.GetInt("limit", 20))
	})
	add(mcp.NewTool("check_locks_and_bloat",
		mcp.WithDescription("Current database lock waits, long transactions and dead tuple estimates. Physical bloat is not measured."),
		mcp.WithNumber("min_tx_sec", mcp.Min(0), mcp.Description("Minimum transaction duration in seconds (default 5).")), limit,
	), func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
		return h.svc.CheckLocksAndBloat(ctx, req.GetFloat("min_tx_sec", 5), req.GetInt("limit", 20))
	})
	if h.svc.HasBroker() {
		add(mcp.NewTool("inspect_broker_lag",
			mcp.WithDescription("Read NATS JetStream stream and consumer lag statistics."),
			mcp.WithString("stream_filter", mcp.MaxLength(128), mcp.Description("Optional substring of stream name.")),
		), func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
			return h.svc.InspectBrokerLag(ctx, req.GetString("stream_filter", ""))
		})
	}
}
