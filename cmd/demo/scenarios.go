package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"pg-ops-mcp/internal/security"

	"github.com/mark3labs/mcp-go/mcp"
)

const createIndex = "CREATE INDEX orders_user_idx ON orders (user_id) INCLUDE (id, amount_cents)"
const samples = 5

type request struct {
	Action string  `json:"action"`
	ID     int     `json:"id"`
	Range  bool    `json:"range"`
	SQL    string  `json:"sql"`
	MinMS  float64 `json:"minMS"`
	Count  int     `json:"count"`
}

type call struct {
	Tool   string          `json:"tool"`
	Args   map[string]any  `json:"arguments"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}
type report struct {
	Calls    []call `json:"calls"`
	Version  string `json:"version"`
	Rows     int    `json:"rows"`
	DDL      string `json:"ddl,omitempty"`
	LockedID int    `json:"lockedID,omitempty"`
}

var errInput = errors.New("Проверьте параметры эксперимента")
var errLocked = errors.New("Сначала снимите блокировку в разделе «Блокировки»")

func (l *lab) execute(ctx context.Context, r request) (*report, error) {
	out := &report{Version: l.version, Rows: l.rows}
	invoke := func(name string, args map[string]any) error {
		var req mcp.CallToolRequest
		req.Params.Name = name
		req.Params.Arguments = args
		res, err := l.cli.CallTool(ctx, req)
		if err != nil {
			return err
		}
		if len(res.Content) != 1 {
			return errors.New("unexpected MCP content")
		}
		text, ok := res.Content[0].(mcp.TextContent)
		if !ok {
			return errors.New("expected MCP text")
		}
		c := call{Tool: name, Args: args}
		if res.IsError {
			if r.Action != "sql" {
				return fmt.Errorf("%s failed: %s", name, text.Text)
			}
			c.Error = text.Text
		} else if json.Valid([]byte(text.Text)) {
			c.Result = json.RawMessage(text.Text)
		} else {
			return errors.New("invalid or truncated MCP response")
		}
		out.Calls = append(out.Calls, c)
		return nil
	}
	if l.lock != nil {
		select {
		case <-l.lock.done:
			l.lock = nil
		default:
		}
	}
	switch r.Action {
	case "compare":
		if r.ID < 1 || r.ID > 5000 {
			return out, errInput
		}
		if l.lock != nil {
			return out, errLocked
		}
		op := "="
		if r.Range {
			op = "<="
		}
		query := fmt.Sprintf("SELECT id, amount_cents FROM orders WHERE user_id %s %d", op, r.ID)
		out.DDL = createIndex
		measure := func() error {
			for range samples {
				if err := invoke("explain_query", map[string]any{"sql": query, "analyze": true}); err != nil {
					return err
				}
			}
			return nil
		}
		return out, l.compare(ctx, measure)
	case "sql":
		if len(r.SQL) == 0 || len(r.SQL) > security.MaxSQLBytes {
			return out, errInput
		}
		return out, invoke("explain_query", map[string]any{"sql": r.SQL, "analyze": false})
	case "load", "slow", "clear":
		if r.MinMS < 0 || r.MinMS > 60000 {
			return out, errInput
		}
		if r.Action == "load" {
			if r.Count < 1 || r.Count > 50 {
				return out, errInput
			}
			for i := range r.Count {
				for _, q := range []struct {
					sql  string
					args []any
				}{
					{"SELECT count(*) FROM orders WHERE payload LIKE '%missing%'", nil},
					{"SELECT tier, sum(amount_cents) FROM orders JOIN users ON users.id = orders.user_id GROUP BY tier", nil},
					{"SELECT status FROM orders WHERE id = $1", []any{i + 1}},
				} {
					if _, err := l.load.Exec(ctx, q.sql, q.args...); err != nil {
						return out, err
					}
				}
			}
		} else if r.Action == "clear" {
			if _, err := l.admin.Exec(ctx, "SELECT pg_stat_statements_reset()"); err != nil {
				return out, err
			}
		}
		return out, invoke("inspect_slow_queries", map[string]any{"min_mean_ms": r.MinMS, "limit": 10})
	case "block", "release", "locks":
		if r.Action == "block" {
			if r.ID < 1 || r.ID > l.rows {
				return out, errInput
			}
			if l.lock != nil {
				return out, errLocked
			}
			if err := l.block(ctx, r.ID); err != nil {
				return out, err
			}
		} else if r.Action == "release" {
			l.release()
		}
		if l.lock != nil {
			out.LockedID = l.lock.id
		}
		return out, invoke("check_locks_and_bloat", map[string]any{"min_tx_sec": 0, "limit": 10})
	case "broker", "publish", "fetch", "ack", "purge":
		if err := l.queue(ctx, r); err != nil {
			return out, err
		}
		return out, invoke("inspect_broker_lag", map[string]any{"stream_filter": "ORDERS"})
	default:
		return out, errInput
	}
}

// Each comparison leaves the schema in its original state, even on disconnect.
func (l *lab) compare(ctx context.Context, measure func() error) (err error) {
	const drop = "DROP INDEX IF EXISTS orders_user_idx"
	if _, err = l.admin.Exec(ctx, drop); err != nil {
		return err
	}
	if err = measure(); err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, dropErr := l.admin.Exec(cleanup, drop)
		err = errors.Join(err, dropErr)
	}()
	if _, err = l.admin.Exec(ctx, createIndex); err != nil {
		return err
	}
	return measure()
}

func (l *lab) queue(ctx context.Context, r request) error {
	if (r.Action == "publish" || r.Action == "fetch") && (r.Count < 1 || r.Count > 100) {
		return errInput
	}
	switch r.Action {
	case "purge":
		if err := l.stream.Purge(ctx); err != nil {
			return err
		}
		l.pending = nil
	case "publish":
		for range r.Count {
			if _, err := l.js.Publish(ctx, "orders.created", []byte(`{"event":"order_created"}`)); err != nil {
				return err
			}
		}
	case "fetch":
		batch, err := l.worker.FetchNoWait(r.Count)
		if err != nil {
			return err
		}
		for msg := range batch.Messages() {
			l.pending = append(l.pending, msg)
		}
		return batch.Error()
	case "ack":
		for len(l.pending) > 0 {
			if err := l.pending[0].DoubleAck(ctx); err != nil {
				return err
			}
			l.pending = l.pending[1:]
		}
	}
	return nil
}
