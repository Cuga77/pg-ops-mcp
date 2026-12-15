package postgres

import (
	"context"
	"fmt"
	"time"

	"pg-ops-mcp/internal/domain"
)

func (a *Client) SchemaOverview(ctx context.Context) (domain.SchemaOverview, error) {
	overview := domain.SchemaOverview{
		Database:    a.database,
		CollectedAt: time.Now().UTC(),
		Tables:      make([]domain.TableOverview, 0),
	}

	const q = `
		SELECT
			t.schemaname,
			t.relname,
			t.n_live_tup,
			COALESCE(
				(array_agg(i.indexname::text ORDER BY i.indexname) FILTER (WHERE i.indexname IS NOT NULL))[1:64],
				ARRAY[]::text[]
			) AS indexes
		FROM pg_stat_user_tables t
		LEFT JOIN pg_indexes i
			ON i.schemaname = t.schemaname AND i.tablename = t.relname
		GROUP BY t.schemaname, t.relname, t.n_live_tup
		ORDER BY t.n_live_tup DESC, t.schemaname, t.relname
		LIMIT 100;
	`

	rows, err := a.pool.Query(ctx, q)
	if err != nil {
		return overview, fmt.Errorf("query schema overview: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var tbl domain.TableOverview
		if err := rows.Scan(&tbl.SchemaName, &tbl.TableName, &tbl.ApproxRows, &tbl.Indexes); err != nil {
			return overview, fmt.Errorf("scan schema overview row: %w", err)
		}
		overview.Tables = append(overview.Tables, tbl)
	}

	return overview, rows.Err()
}
