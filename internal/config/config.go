package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL           string
	NATSURL               string
	Transport             string // "stdio" or "sse"
	HTTPAddr              string
	HTTPToken             string
	StatementTimeout      time.Duration
	ToolTimeout           time.Duration
	MaxOutputChars        int
	MaxConcurrentExplains int
	LogLevel              slog.Level
}

func Load() (Config, error) {
	stmtTimeout, err := getDurationOrDefault("PG_STATEMENT_TIMEOUT", 3*time.Second)
	if err != nil {
		return Config{}, err
	}
	toolTimeout, err := getDurationOrDefault("MCP_TOOL_TIMEOUT", 5*time.Second)
	if err != nil {
		return Config{}, err
	}
	maxOutputChars, err := getIntOrDefault("MCP_MAX_OUTPUT_CHARS", 16000)
	if err != nil {
		return Config{}, err
	}
	maxConcurrentExplains, err := getIntOrDefault("MCP_MAX_CONCURRENT_EXPLAINS", 3)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		DatabaseURL:           strings.TrimSpace(os.Getenv("DATABASE_URL")),
		NATSURL:               strings.TrimSpace(os.Getenv("NATS_URL")),
		Transport:             getEnvOrDefault("MCP_TRANSPORT", "stdio"),
		HTTPAddr:              getEnvOrDefault("MCP_HTTP_ADDR", "127.0.0.1:8080"),
		HTTPToken:             strings.TrimSpace(os.Getenv("MCP_HTTP_TOKEN")),
		StatementTimeout:      stmtTimeout,
		ToolTimeout:           toolTimeout,
		MaxOutputChars:        maxOutputChars,
		MaxConcurrentExplains: maxConcurrentExplains,
		LogLevel:              parseLogLevel(getEnvOrDefault("LOG_LEVEL", "info")),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.Transport != "stdio" && cfg.Transport != "sse" {
		return Config{}, fmt.Errorf("MCP_TRANSPORT must be stdio or sse")
	}
	if cfg.Transport == "sse" && (len(cfg.HTTPToken) < 32 || strings.ContainsAny(cfg.HTTPToken, " \r\n\t")) {
		return Config{}, fmt.Errorf("MCP_HTTP_TOKEN must contain at least 32 non-space bytes for SSE")
	}
	if cfg.StatementTimeout < time.Millisecond || cfg.StatementTimeout.Milliseconds() > 2147483647 {
		return Config{}, fmt.Errorf("PG_STATEMENT_TIMEOUT must be between 1ms and 2147483647ms")
	}
	if cfg.ToolTimeout <= 0 {
		return Config{}, fmt.Errorf("MCP_TOOL_TIMEOUT must be positive")
	}
	if cfg.MaxOutputChars < 512 {
		return Config{}, fmt.Errorf("MCP_MAX_OUTPUT_CHARS must be >= 512")
	}
	if cfg.MaxConcurrentExplains < 1 || cfg.MaxConcurrentExplains > 10 {
		return Config{}, fmt.Errorf("MCP_MAX_CONCURRENT_EXPLAINS must be between 1 and 10")
	}

	return cfg, nil
}

func getEnvOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func getDurationOrDefault(key string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("invalid duration for %s", key)
	}
	return d, nil
}

func getIntOrDefault(key string, def int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("invalid integer for %s", key)
	}
	return n, nil
}

func parseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
