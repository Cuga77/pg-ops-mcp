package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pg-ops-mcp/internal/adapter/broker"
	"pg-ops-mcp/internal/adapter/postgres"
	"pg-ops-mcp/internal/config"
	"pg-ops-mcp/internal/domain"
	"pg-ops-mcp/internal/security"
	"pg-ops-mcp/internal/service"
	mcptransport "pg-ops-mcp/internal/transport/mcp"

	"github.com/mark3labs/mcp-go/server"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		if !healthy() {
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func healthy() bool {
	client := http.Client{Timeout: 2 * time.Second}
	res, err := client.Get("http://127.0.0.1:8080/healthz")
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == http.StatusNoContent
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel})))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	pgClient, err := postgres.NewClient(ctx, cfg.DatabaseURL, cfg.StatementTimeout)
	if err != nil {
		return errors.New("postgres initialization failed, check connectivity and non-administrative role")
	}
	defer pgClient.Close()

	var inspector domain.BrokerInspector
	if cfg.NATSURL != "" {
		client, err := broker.NewNATSInspector(cfg.NATSURL)
		if err != nil {
			return errors.New("invalid NATS_URL")
		}
		inspector = client
	}
	svc := service.NewDiagnosticsService(security.NewSQLGuard(), pgClient, inspector, cfg.MaxConcurrentExplains)
	srv := mcptransport.NewServer(svc, cfg.ToolTimeout, cfg.MaxOutputChars)
	slog.Info("starting pg-ops-mcp", "transport", cfg.Transport)
	if cfg.Transport == "stdio" {
		err := server.NewStdioServer(srv).Listen(ctx, os.Stdin, os.Stdout)
		if err != nil && !errors.Is(err, context.Canceled) {
			return errors.New("stdio transport failed")
		}
		return nil
	}
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return errors.New("cannot listen on MCP_HTTP_ADDR")
	}
	return serveHTTP(ctx, listener, srv, cfg.HTTPToken)
}

func protected(next http.Handler, token string) http.Handler {
	expected := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" && r.Method == http.MethodGet {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), expected) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func serveHTTP(ctx context.Context, listener net.Listener, mcp *server.MCPServer, token string) error {
	sse := server.NewSSEServer(mcp, server.WithUseFullURLForMessageEndpoint(false), server.WithSSEMaxRequestBodyBytes(128<<10))
	srv := http.Server{
		Handler:           protected(sse, token),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	select {
	case <-done:
		return errors.New("SSE server failed")
	case <-ctx.Done():
		sse.CloseSessions()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			_ = srv.Close()
			return fmt.Errorf("SSE shutdown: %w", err)
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return errors.New("SSE listener failed")
		}
		return nil
	}
}
