package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"pg-ops-mcp/internal/security"
	"pg-ops-mcp/internal/service"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mark3labs/mcp-go/server"
)

type handlers struct {
	svc       *service.DiagnosticsService
	timeout   time.Duration
	redactor  *security.RegexRedactor
	truncator *security.CharTruncator
}

func NewServer(svc *service.DiagnosticsService, timeout time.Duration, maxChars int) *server.MCPServer {
	s := server.NewMCPServer("pg-ops-mcp", "0.3.0",
		server.WithToolCapabilities(false), server.WithPromptCapabilities(false),
		server.WithResourceCapabilities(false, false),
		server.WithStrictInputSchemaDefault(), server.WithInputSchemaValidation())
	h := handlers{svc, timeout, security.NewRegexRedactor(), security.NewCharTruncator(maxChars)}
	h.registerTools(s)
	h.registerResources(s)
	registerPrompts(s, svc.HasBroker())
	return s
}

// Never expose database messages, driver details or user input in responses or logs.
func publicError(err error) error {
	for _, safe := range []error{
		security.ErrEmptyQuery, security.ErrMultipleStmts, security.ErrNonSelectStmt,
		security.ErrMutatingCTE, security.ErrSelectInto, security.ErrLockingClause,
		security.ErrForbiddenFunc, security.ErrParameterizedQuery, security.ErrUnsupportedSQL,
		context.DeadlineExceeded, context.Canceled, service.ErrNoBroker,
	} {
		if errors.Is(err, safe) {
			return safe
		}
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "57014":
			return errors.New("database statement canceled or timed out")
		case "42501":
			return errors.New("insufficient database privileges")
		case "42601":
			return errors.New("invalid SQL syntax")
		case "42P01":
			return errors.New("relation or extension unavailable")
		}
	}
	return errors.New("diagnostic failed")
}

func (h handlers) format(value any) (string, error) {
	raw, ok := value.(json.RawMessage)
	if !ok {
		data, err := json.Marshal(value)
		if err != nil {
			return "", err
		}
		raw = data
	}
	clean, err := h.redactor.RedactJSON(string(raw))
	if err != nil {
		return "", err
	}
	return h.truncator.Truncate(clean), nil
}

func (h handlers) call(ctx context.Context, name string, run func(context.Context) (any, error)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	start := time.Now()
	value, err := run(ctx)
	var result string
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		result, err = h.format(value)
	}
	if err == nil {
		err = ctx.Err()
	}
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		safe := publicError(err)
		slog.Warn("diagnostic_failed", "name", name, "duration_ms", elapsed, "err", safe)
		return "", safe
	}
	slog.Info("diagnostic_ok", "name", name, "duration_ms", elapsed)
	return result, nil
}
