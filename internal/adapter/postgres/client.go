package postgres

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Client struct {
	pool             *pgxpool.Pool
	statementTimeout time.Duration
	database         string
}

func NewClient(ctx context.Context, dsn string, statementTimeout time.Duration) (*Client, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse postgres dsn: %w", err)
	}
	if statementTimeout < time.Millisecond || statementTimeout.Milliseconds() > 2147483647 {
		return nil, fmt.Errorf("statement timeout outside PostgreSQL range")
	}
	cfg.MaxConns = 10
	cfg.MinConns = 1
	cfg.MaxConnLifetime = 30 * time.Minute

	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = make(map[string]string)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "pg_catalog, public"
	cfg.ConnConfig.RuntimeParams["standard_conforming_strings"] = "on"
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(statementTimeout.Milliseconds(), 10)

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var database string
	var privileged bool
	const roleCheck = `
  SELECT current_database(), rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls
  FROM pg_catalog.pg_roles
  WHERE rolname=current_user`
	err = pool.QueryRow(pingCtx, roleCheck).Scan(&database, &privileged)
	if err != nil || privileged {
		pool.Close()
		if err != nil {
			return nil, fmt.Errorf("check postgres role: %w", err)
		}
		return nil, fmt.Errorf("a non-administrative PostgreSQL role is required")
	}
	return &Client{pool: pool, statementTimeout: statementTimeout, database: database}, nil
}

func (c *Client) Close() {
	if c.pool != nil {
		c.pool.Close()
	}
}
