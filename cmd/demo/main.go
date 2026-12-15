// Command demo records a reproducible experiment against a disposable database.
// Only this process holds the credentials needed for the DDL. The MCP server
// runs in a separate process as ops_reader, just as it does in stdio clients.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

const (
	snapshotTag = `<script type="application/json" id="snapshot">`
	query       = "SELECT id, amount_cents FROM orders WHERE user_id = 42"
	createIndex = "CREATE INDEX orders_user_idx ON orders (user_id) INCLUDE (id, amount_cents)"
	rejected    = "DELETE FROM orders WHERE user_id = 42"
	warmups     = 2
	samples     = 9
)

type snapshot struct {
	SQL         string            `json:"sql"`
	DDL         string            `json:"ddl"`
	Version     string            `json:"version"`
	Rows        int               `json:"rows"`
	Warmups     int               `json:"warmups"`
	Before      []json.RawMessage `json:"before"`
	After       []json.RawMessage `json:"after"`
	DeniedSQL   string            `json:"deniedSQL"`
	DeniedError string            `json:"deniedError"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()

	readerPass := rand.Text()
	container, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("opsdb"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword(rand.Text()),
		postgres.WithInitScripts("deploy/init.sql"),
		testcontainers.WithEnv(map[string]string{"DIAGNOSTIC_PASSWORD": readerPass, "LOAD_PASSWORD": rand.Text()}),
		testcontainers.WithCmdArgs("-c", "shared_preload_libraries=pg_stat_statements"),
		postgres.BasicWaitStrategies())
	if container != nil {
		defer func() {
			if err := container.Terminate(context.Background()); err != nil {
				log.Print(err)
			}
		}()
	}
	if err != nil {
		return err
	}
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return err
	}
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer db.Close(context.Background())
	if _, err := db.Exec(ctx, "VACUUM ANALYZE orders"); err != nil {
		return err
	}
	record := snapshot{SQL: query, DDL: createIndex, DeniedSQL: rejected, Warmups: warmups}
	if err := db.QueryRow(ctx, "SELECT split_part(current_setting('server_version'), ' ', 1), count(*) FROM orders").Scan(&record.Version, &record.Rows); err != nil {
		return err
	}

	u, err := url.Parse(dsn)
	if err != nil {
		return err
	}
	u.User = url.UserPassword("ops_reader", readerPass)
	cli, err := client.NewStdioMCPClient("./bin/pg-ops-mcp", []string{
		"DATABASE_URL=" + u.String(),
		"MCP_TRANSPORT=stdio",
		"NATS_URL=",
		"MCP_MAX_OUTPUT_CHARS=16000",
	})
	if err != nil {
		return err
	}
	defer cli.Close()
	var init mcp.InitializeRequest
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "orders-demo", Version: "1"}
	if _, err = cli.Initialize(ctx, init); err != nil {
		return err
	}
	record.Before, err = measure(ctx, cli)
	if err != nil {
		return err
	}
	if _, err = db.Exec(ctx, createIndex); err != nil {
		return err
	}
	record.After, err = measure(ctx, cli)
	if err != nil {
		return err
	}
	// Request only a plan for the negative example. Even if validation regresses,
	// the reader has no DELETE grant, and ANALYZE is disabled.
	msg, denied, err := explain(ctx, cli, rejected, false)
	if err != nil {
		return err
	}
	if !denied || msg != "only SELECT queries are supported" {
		return errors.New("unexpected SQL policy response")
	}
	record.DeniedError = msg
	page, err := os.ReadFile("demo/index.html")
	if err != nil {
		return err
	}
	out, err := render(page, record)
	if err != nil {
		return err
	}
	if err := os.WriteFile("bin/demo.html", out, 0644); err != nil {
		return err
	}
	fmt.Println("Готово. Откройте bin/demo.html в браузере.")
	return nil
}

func explain(ctx context.Context, cli *client.Client, sql string, analyze bool) (string, bool, error) {
	var req mcp.CallToolRequest
	req.Params.Name = "explain_query"
	req.Params.Arguments = map[string]any{"sql": sql, "analyze": analyze}
	result, err := cli.CallTool(ctx, req)
	if err != nil {
		return "", false, err
	}
	if len(result.Content) != 1 {
		return "", false, errors.New("expected a single tool result")
	}
	text, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		return "", false, errors.New("expected a text result")
	}
	return text.Text, result.IsError, nil
}

// Preserve the actual plan from each execution, in chronological order.
func measure(ctx context.Context, cli *client.Client) ([]json.RawMessage, error) {
	var plans []json.RawMessage
	var times []float64
	for i := 0; i < warmups+samples; i++ {
		raw, failed, err := explain(ctx, cli, query, true)
		if err != nil {
			return nil, err
		}
		if failed {
			return nil, fmt.Errorf("explain_query: %s", raw)
		}
		var result []struct {
			Execution float64 `json:"Execution Time"`
			Plan      struct {
				Rows int    `json:"Actual Rows"`
				Node string `json:"Node Type"`
			}
		}
		if json.Unmarshal([]byte(raw), &result) != nil || len(result) != 1 || result[0].Execution <= 0 || result[0].Plan.Rows != 10 {
			return nil, errors.New("expected a measured plan for ten orders")
		}
		if i < warmups {
			continue
		}
		times = append(times, result[0].Execution)
		plans = append(plans, json.RawMessage(raw))
		if len(times) == samples {
			slices.Sort(times)
			fmt.Printf("%s · %d замеров · медиана %.3f мс\n", result[0].Plan.Node, samples, times[samples/2])
		}
	}
	return plans, nil
}

func render(page []byte, record snapshot) ([]byte, error) {
	start := bytes.Index(page, []byte(snapshotTag))
	if start < 0 {
		return nil, errors.New("missing snapshot marker")
	}
	start += len(snapshotTag)
	end := bytes.Index(page[start:], []byte("</script>"))
	if end < 0 {
		return nil, errors.New("unterminated snapshot")
	}
	data, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	return bytes.Join([][]byte{page[:start], data, page[start+end:]}, nil), nil
}
