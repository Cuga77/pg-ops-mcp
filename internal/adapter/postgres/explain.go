package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

func (a *Client) ExplainJSON(ctx context.Context, validatedSelectSQL string, analyze bool) (string, error) {
	tx, err := a.pool.BeginTx(ctx, pgx.TxOptions{
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return "", fmt.Errorf("begin read-only tx: %w", err)
	}
	defer func() {
		rbCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = tx.Rollback(rbCtx)
	}()

	timeoutMS := a.statementTimeout.Milliseconds()
	if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL statement_timeout = '%dms'", timeoutMS)); err != nil {
		return "", fmt.Errorf("set statement_timeout: %w", err)
	}

	explainPrefix := "EXPLAIN (FORMAT JSON) "
	if analyze {
		explainPrefix = "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "
	}

	var planJSON string
	if err := tx.QueryRow(ctx, explainPrefix+validatedSelectSQL, pgx.QueryExecModeDescribeExec).Scan(&planJSON); err != nil {
		return "", fmt.Errorf("execute explain: %w", err)
	}

	return planJSON, nil
}
