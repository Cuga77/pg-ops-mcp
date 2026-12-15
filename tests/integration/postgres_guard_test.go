//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"pg-ops-mcp/internal/adapter/postgres"
	"pg-ops-mcp/internal/security"
	"pg-ops-mcp/internal/service"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestPostgresExplainAndGuardIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pgContainer, err := tcpostgres.Run(ctx,
		"postgres:16-alpine",
		tcpostgres.WithDatabase("ops_test"),
		tcpostgres.WithUsername("postgres"),
		tcpostgres.WithPassword("postgres"),
		testcontainers.CustomizeRequest(testcontainers.GenericContainerRequest{
			ContainerRequest: testcontainers.ContainerRequest{
				Cmd: []string{
					"postgres",
					"-c", "shared_preload_libraries=pg_stat_statements",
					"-c", "pg_stat_statements.track=all",
				},
			},
		}),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(30*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	defer func() {
		_ = pgContainer.Terminate(context.Background())
	}()

	dsn, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("get connection string: %v", err)
	}

	// Setup test table and pg_stat_statements with a separate writable pool.
	writePool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("new write pool: %v", err)
	}
	defer writePool.Close()

	if _, err := writePool.Exec(ctx, `
		CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
		CREATE ROLE reviewer LOGIN PASSWORD 'test-only';
		GRANT pg_read_all_stats TO reviewer;
		CREATE TABLE items (id INT PRIMARY KEY, val TEXT);
		GRANT SELECT ON items TO reviewer;
		INSERT INTO items (id, val) VALUES (1, 'a'), (2, 'b');
		SELECT count(*) FROM items;
	`); err != nil {
		t.Fatalf("seed test table: %v", err)
	}

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("reviewer", "test-only")
	client, err := postgres.NewClient(ctx, u.String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	svc := service.NewDiagnosticsService(security.NewSQLGuard(), client, nil, 2)

	t.Run("reject administrative role", func(t *testing.T) {
		admin, err := postgres.NewClient(ctx, dsn, time.Second)
		if err == nil {
			admin.Close()
			t.Fatal("administrative role accepted")
		}
	})
	for _, analyze := range []bool{false, true} {
		name := "cost"
		if analyze {
			name = "analyze"
		}
		t.Run(name, func(t *testing.T) {
			raw, err := svc.ExplainQuery(ctx, "SELECT id, val FROM items WHERE id = 1", analyze)
			if err != nil {
				t.Fatal(err)
			}
			var plans []struct{ Plan map[string]any }
			if err := json.Unmarshal(raw, &plans); err != nil || len(plans) != 1 || plans[0].Plan["Node Type"] == nil {
				t.Fatalf("invalid plan: %s", raw)
			}
			if _, ok := plans[0].Plan["Actual Rows"]; ok != analyze {
				t.Fatalf("wrong execution mode: %s", raw)
			}
		})
	}
	t.Run("mutating CTE", func(t *testing.T) {
		_, err := svc.ExplainQuery(ctx, "WITH x AS (DELETE FROM items RETURNING id) SELECT * FROM x", true)
		if !errors.Is(err, security.ErrMutatingCTE) {
			t.Fatalf("unexpected guard error: %v", err)
		}
	})
	t.Run("read only transaction", func(t *testing.T) {
		// Use a dedicated test relation with DML grants to isolate the transaction guard.
		if _, err := writePool.Exec(ctx, "CREATE TABLE writable(id int); GRANT SELECT, DELETE ON writable TO reviewer"); err != nil {
			t.Fatal(err)
		}
		_, err := client.ExplainJSON(ctx, "DELETE FROM writable", true)
		requireState(t, err, "25006")
	})
	t.Run("statement timeout", func(t *testing.T) {
		_, err := svc.ExplainQuery(ctx, "SELECT count(*) FROM generate_series(1, 500000) a CROSS JOIN generate_series(1, 500000) b", true)
		requireState(t, err, "57014")
		if ctx.Err() != nil || !strings.Contains(err.Error(), "statement timeout") {
			t.Fatalf("not statement timeout: %v", err)
		}
	})
	t.Run("slow queries", func(t *testing.T) {
		rows, err := svc.InspectSlowQueries(ctx, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range rows {
			if row.Database != "ops_test" {
				t.Fatal(row.Database)
			}
			if strings.Contains(row.Query, "count(*) FROM items") {
				found = true
			}
			if strings.Contains(row.Query, "generate_series") {
				t.Error("included diagnostic query")
			}
		}
		if !found {
			t.Fatal("seed query missing")
		}
	})
	t.Run("schema", func(t *testing.T) {
		schema, err := svc.GetSchemaOverview(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, tbl := range schema.Tables {
			if tbl.TableName == "items" && len(tbl.Indexes) == 1 && tbl.Indexes[0] == "items_pkey" {
				return
			}
		}
		t.Fatal("missing table or primary key")
	})
	t.Run("lock contention", func(t *testing.T) {
		tx1, err := writePool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx1.Rollback(context.Background())
		if _, err := tx1.Exec(ctx, "UPDATE items SET val='locked' WHERE id=1"); err != nil {
			t.Fatal(err)
		}
		tx2, err := writePool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		blocker, blocked := int32(tx1.Conn().PgConn().PID()), int32(tx2.Conn().PgConn().PID())
		done := make(chan error, 1)
		wait, cancelWait := context.WithTimeout(ctx, 6*time.Second)
		defer cancelWait()
		go func() {
			_, err := tx2.Exec(wait, "UPDATE items SET val='waiting' WHERE id=1")
			rbErr := tx2.Rollback(context.Background())
			done <- errors.Join(err, rbErr)
		}()
		defer func() {
			if err := tx1.Rollback(context.Background()); err != nil {
				t.Error(err)
			}
			if err := <-done; err != nil {
				t.Error(err)
			}
		}()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			report, err := svc.CheckLocksAndBloat(ctx, 0, 10)
			if err != nil {
				t.Fatal(err)
			}
			for _, lock := range report.ActiveLocks {
				if lock.BlockingPID == blocker && lock.BlockedPID == blocked && lock.BlockedWaitSec != nil && *lock.BlockedWaitSec >= 0 {
					return
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("expected waiter, blocker and wait time")
	})
}

func requireState(t *testing.T, err error, want string) {
	t.Helper()
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != want {
		t.Fatalf("expected SQLSTATE %s, got %v", want, err)
	}
}
