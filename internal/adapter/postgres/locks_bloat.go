package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"pg-ops-mcp/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (a *Client) LocksAndBloat(ctx context.Context, minTxSec float64, limit int) (domain.LocksAndBloatReport, error) {
	if limit <= 0 {
		limit = 20
	} else if limit > 100 {
		limit = 100
	}
	if minTxSec < 0 {
		minTxSec = 5
	}

	report := domain.LocksAndBloatReport{
		Database:         a.database,
		CollectedAt:      time.Now().UTC(),
		ActiveLocks:      make([]domain.LockInfo, 0),
		LongTransactions: make([]domain.LongTransaction, 0),
		DeadTupleStats:   make([]domain.DeadTupleStat, 0),
	}

	locks, err := a.fetchActiveLocks(ctx, limit)
	if err != nil {
		return report, err
	}
	report.ActiveLocks = locks

	longTxs, err := a.fetchLongTransactions(ctx, minTxSec, limit)
	if err != nil {
		return report, err
	}
	report.LongTransactions = longTxs

	stats, err := a.fetchDeadTupleStats(ctx, limit)
	if err != nil {
		if ctx.Err() != nil {
			return report, err
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "55P03" {
			// Only degrade gracefully on lock_timeout (55P03) so AccessExclusiveLock
			// incidents still return ActiveLocks and LongTransactions.
			report.Warnings = append(report.Warnings, "dead_tuple_stats skipped due to lock timeout")
			return report, nil
		}
		return report, err
	}
	report.DeadTupleStats = stats

	return report, nil
}

func (a *Client) fetchActiveLocks(ctx context.Context, limit int) ([]domain.LockInfo, error) {
	const q = `
		SELECT
			blocked.pid AS blocked_pid,
			COALESCE(blocked.usename, '') AS blocked_user,
			COALESCE(left(blocked.query,4096), '') AS blocked_query,
			EXTRACT(EPOCH FROM (clock_timestamp() - waiting.waitstart))::float8 AS blocked_wait_sec,
			bp.pid AS blocking_pid,
			COALESCE(blocking.usename, '') AS blocking_user,
			COALESCE(left(blocking.query,4096), '') AS blocking_query,
			CASE WHEN bp.pid=0 THEN 'prepared transaction' ELSE COALESCE(blocking.state, 'unknown') END AS blocking_state
		FROM pg_catalog.pg_stat_activity blocked
		CROSS JOIN LATERAL (SELECT DISTINCT unnest(pg_catalog.pg_blocking_pids(blocked.pid))) AS bp(pid)
		LEFT JOIN pg_catalog.pg_locks waiting ON waiting.pid=blocked.pid AND NOT waiting.granted
		LEFT JOIN pg_catalog.pg_stat_activity blocking ON blocking.pid = bp.pid AND blocking.datname=current_database()
		WHERE blocked.datname=current_database() AND blocked.pid <> pg_backend_pid()
		ORDER BY blocked_wait_sec DESC NULLS LAST
		LIMIT $1;
	`
	rows, err := a.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("query active locks: %w", err)
	}
	defer rows.Close()

	out := make([]domain.LockInfo, 0)
	for rows.Next() {
		var l domain.LockInfo
		if err := rows.Scan(
			&l.BlockedPID,
			&l.BlockedUser,
			&l.BlockedQuery,
			&l.BlockedWaitSec,
			&l.BlockingPID,
			&l.BlockingUser,
			&l.BlockingQuery,
			&l.BlockingState,
		); err != nil {
			return nil, fmt.Errorf("scan lock row: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (a *Client) fetchLongTransactions(ctx context.Context, minTxSec float64, limit int) ([]domain.LongTransaction, error) {
	const q = `
		SELECT
			pid,
			COALESCE(usename, '') AS username,
			COALESCE(state, '') AS state,
			COALESCE(EXTRACT(EPOCH FROM (now() - xact_start)), 0)::float8 AS duration_sec,
			COALESCE(left(query,4096), '') AS query
		FROM pg_catalog.pg_stat_activity
		WHERE datname=current_database() AND xact_start IS NOT NULL
			AND pid <> pg_backend_pid()
			AND EXTRACT(EPOCH FROM (now() - xact_start))::float8 >= $1
		ORDER BY duration_sec DESC
		LIMIT $2;
	`
	rows, err := a.pool.Query(ctx, q, minTxSec, limit)
	if err != nil {
		return nil, fmt.Errorf("query long transactions: %w", err)
	}
	defer rows.Close()

	out := make([]domain.LongTransaction, 0)
	for rows.Next() {
		var t domain.LongTransaction
		if err := rows.Scan(&t.PID, &t.Username, &t.State, &t.DurationSec, &t.Query); err != nil {
			return nil, fmt.Errorf("scan long tx row: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (a *Client) fetchDeadTupleStats(ctx context.Context, limit int) ([]domain.DeadTupleStat, error) {
	tx, err := a.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("begin read-only tx for dead tuple check: %w", err)
	}
	defer func() {
		rbCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = tx.Rollback(rbCtx)
	}()

	// Prevent pg_total_relation_size from hanging on AccessExclusiveLock
	if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '200ms'"); err != nil {
		return nil, fmt.Errorf("set lock_timeout: %w", err)
	}

	const q = `
		SELECT
			schemaname,
			relname,
			n_live_tup,
			n_dead_tup,
			CASE
				WHEN (n_live_tup + n_dead_tup) > 0
				THEN ROUND((n_dead_tup::numeric / (n_live_tup + n_dead_tup)) * 100, 2)::float8
				ELSE 0
			END AS dead_ratio_pct,
			last_autovacuum,
			pg_total_relation_size(relid) AS total_size_bytes
		FROM pg_stat_user_tables
		WHERE n_dead_tup > 0
		ORDER BY dead_ratio_pct DESC, n_dead_tup DESC
		LIMIT $1;
	`
	rows, err := tx.Query(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("query dead tuple statistics: %w", err)
	}
	defer rows.Close()

	out := make([]domain.DeadTupleStat, 0)
	for rows.Next() {
		var b domain.DeadTupleStat
		if err := rows.Scan(
			&b.SchemaName,
			&b.TableName,
			&b.LiveTuples,
			&b.DeadTuples,
			&b.DeadRatioPct,
			&b.LastAutoVac,
			&b.TotalSizeBytes,
		); err != nil {
			return nil, fmt.Errorf("scan dead tuple statistics: %w", err)
		}
		if b.LastAutoVac != nil {
			utc := b.LastAutoVac.UTC()
			b.LastAutoVac = &utc
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
