package postgres

import (
	"context"
	"fmt"

	"pg-ops-mcp/internal/domain"
)

func (a *Client) SlowQueries(ctx context.Context, minMeanMs float64, limit int) ([]domain.SlowQuery, error) {
	if limit <= 0 {
		limit = 20
	} else if limit > 100 {
		limit = 100
	}
	if minMeanMs < 0 {
		minMeanMs = 0
	}

	const q = `
		SELECT
			COALESCE(queryid, 0) AS query_id,
			left(query, 4096),
			calls,
			total_exec_time,
			mean_exec_time,
			max_exec_time,
			rows,
			shared_blks_hit,
			shared_blks_read
		FROM pg_stat_statements
		WHERE mean_exec_time >= $1
			AND dbid = (SELECT oid FROM pg_database WHERE datname=current_database())
			AND userid <> (SELECT oid FROM pg_roles WHERE rolname=current_user)
			AND query IS NOT NULL
		ORDER BY total_exec_time DESC
		LIMIT $2;
	`

	rows, err := a.pool.Query(ctx, q, minMeanMs, limit)
	if err != nil {
		return nil, fmt.Errorf("query pg_stat_statements (ensure extension is enabled): %w", err)
	}
	defer rows.Close()

	result := make([]domain.SlowQuery, 0)
	for rows.Next() {
		sq := domain.SlowQuery{Database: a.database}
		if err := rows.Scan(
			&sq.QueryID,
			&sq.Query,
			&sq.Calls,
			&sq.TotalExecMs,
			&sq.MeanExecMs,
			&sq.MaxExecMs,
			&sq.Rows,
			&sq.SharedBlksHit,
			&sq.SharedBlksRead,
		); err != nil {
			return nil, fmt.Errorf("scan slow query row: %w", err)
		}
		result = append(result, sq)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate slow query rows: %w", err)
	}

	return result, nil
}
