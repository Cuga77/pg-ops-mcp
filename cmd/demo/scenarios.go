package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mark3labs/mcp-go/mcp"
)

const historySQL = "SELECT id, amount_cents FROM orders WHERE user_id = "
const drop = "DROP INDEX IF EXISTS orders_user_idx"
const createIndex = "CREATE INDEX IF NOT EXISTS orders_user_idx ON orders (user_id) INCLUDE (id, amount_cents)"
const batchLimit = 100

type request struct {
	Action string `json:"action"`
	ID     int    `json:"id"`
	Count  int    `json:"count"`
}

type call struct {
	Tool   string          `json:"tool"`
	Args   map[string]any  `json:"arguments"`
	Result json.RawMessage `json:"result"`
}

type order struct {
	ID     int64 `json:"id"`
	Amount int   `json:"amountCents"`
}

type report struct {
	Calls      []call  `json:"calls"`
	Version    string  `json:"version"`
	Rows       int     `json:"rows"`
	DDL        string  `json:"ddl,omitempty"`
	Orders     []order `json:"orders,omitempty"`
	LockedID   int     `json:"lockedID,omitempty"`
	ReleasedID int     `json:"releasedID,omitempty"`
	Updated    int64   `json:"updated,omitempty"`
}

var errInput = errors.New("Проверьте параметры эксперимента")
var errBatch = errors.New("В потоке уже есть партия. Обновите данные или сбросьте партию.")
var errLocked = errors.New("Сначала освободите заказ на вкладке «Оплата»")

func (l *lab) invoke(ctx context.Context, out *report, name string, args map[string]any) error {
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
	if res.IsError {
		return fmt.Errorf("%s failed: %s", name, text.Text)
	}
	raw := json.RawMessage(text.Text)
	if !json.Valid(raw) {
		return errors.New("invalid or truncated MCP response")
	}
	out.Calls = append(out.Calls, call{Tool: name, Args: args, Result: raw})
	return nil
}

func (l *lab) execute(ctx context.Context, r request) (*report, error) {
	out := &report{Version: l.version, Rows: l.rows}
	if l.lock != nil {
		select {
		case <-l.lock.done:
			l.lock = nil
		default:
		}
	}
	switch r.Action {
	case "reset":
		return nil, l.reset(ctx)
	case "incident":
		return nil, l.simulate(ctx)
	case "unlock":
		l.release()
		return nil, nil
	case "drain":
		if err := l.fetch(batchLimit); err != nil {
			return nil, err
		}
		return nil, l.queue(ctx, request{Action: "ack"})
	case "optimize":
		if l.lock != nil {
			return nil, errLocked
		}
		if _, err := l.admin.Exec(ctx, createIndex); err != nil {
			return nil, err
		}
		return nil, l.visits(ctx, request{ID: 42, Count: 20}, new(report))
	case "diagnose", "index":
		if r.ID < 1 || r.ID > 5000 || r.Count < 1 || r.Count > 50 {
			return out, errInput
		}
		if l.lock != nil {
			return out, errLocked
		}
		return out, l.history(ctx, r, out)
	case "block", "release", "locks":
		inspect := func() error {
			return l.invoke(ctx, out, "check_locks_and_bloat", map[string]any{"min_tx_sec": 0, "limit": 10})
		}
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
		} else if r.Action == "release" && l.lock != nil {
			if err := inspect(); err != nil {
				return out, err
			}
			c := l.lock
			l.release()
			out.ReleasedID = c.id
			out.Updated = c.updated
		}
		if l.lock != nil {
			out.LockedID = l.lock.id
		}
		return out, inspect()
	case "broker", "publish", "fetch", "ack", "purge":
		inspect := func() error {
			return l.invoke(ctx, out, "inspect_broker_lag", map[string]any{"stream_filter": "ORDERS"})
		}
		if r.Action == "fetch" || r.Action == "ack" {
			if err := inspect(); err != nil {
				return out, err
			}
		}
		if err := l.queue(ctx, r); err != nil {
			return out, err
		}
		return out, inspect()
	default:
		return out, errInput
	}
}

// Replay the same three reads on each visit. Only the private lab's workload
// role is measured. Reset between trials so cumulative totals are comparable.
func (l *lab) history(ctx context.Context, r request, out *report) (err error) {
	if _, err = l.admin.Exec(ctx, drop); err != nil {
		return err
	}
	if r.Action == "index" {
		defer func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, dropErr := l.admin.Exec(cleanup, drop)
			err = errors.Join(err, dropErr)
		}()
		if _, err = l.admin.Exec(ctx, createIndex); err != nil {
			return err
		}
		out.DDL = createIndex
	}
	if err = l.visits(ctx, r, out); err != nil {
		return err
	}
	if err = l.invoke(ctx, out, "inspect_slow_queries", map[string]any{"min_mean_ms": 0, "limit": 10}); err != nil {
		return err
	}
	return l.invoke(ctx, out, "explain_query", map[string]any{"sql": historySQL + fmt.Sprint(r.ID), "analyze": true})
}

func (l *lab) visits(ctx context.Context, r request, out *report) error {
	if _, err := l.admin.Exec(ctx, "SELECT pg_stat_statements_reset()"); err != nil {
		return err
	}
	// Keep the statement shape stable even after pg_stat_statements_reset
	// when pgx reuses a prepared plan from a previous experiment.
	const sql = historySQL + "$1"
	for range r.Count {
		if _, err := l.load.Exec(ctx, "SELECT tier FROM users WHERE id = $1", r.ID); err != nil {
			return err
		}
		rows, err := l.load.Query(ctx, sql, r.ID)
		if err != nil {
			return err
		}
		orders, err := pgx.CollectRows(rows, pgx.RowToStructByPos[order])
		if err != nil {
			return err
		}
		if len(orders) == 0 {
			return errors.New("missing orders for customer")
		}
		// Query the same order even if the plan changes the result order.
		slices.SortFunc(orders, func(a, b order) int { return cmp.Compare(a.ID, b.ID) })
		if _, err = l.load.Exec(ctx, "SELECT status FROM orders WHERE id = $1", orders[0].ID); err != nil {
			return err
		}
		out.Orders = orders
	}
	return nil
}

// No incident identifier or generated values leave the simulator. The reader
// must inspect the two services independently, including after a page reload.
func (l *lab) reset(ctx context.Context) error {
	l.release()
	if err := l.queue(ctx, request{Action: "purge"}); err != nil {
		return err
	}
	if _, err := l.admin.Exec(ctx, drop); err != nil {
		return err
	}
	if _, err := l.admin.Exec(ctx, "SELECT pg_stat_statements_reset()"); err != nil {
		return err
	}
	return nil
}

func (l *lab) simulate(ctx context.Context) error {
	if err := l.reset(ctx); err != nil {
		return err
	}
	switch rand.IntN(3) {
	case 0:
		return l.block(ctx, 1+rand.IntN(l.rows))
	case 1:
		// Deliver only a subset. The rest are pending delivery, not waiting for ACK.
		n := 10 + rand.IntN(batchLimit-9)
		if err := l.queue(ctx, request{Action: "publish", Count: n}); err != nil {
			return err
		}
		return l.fetch(1 + rand.IntN(n-1))
	default:
		return l.visits(ctx, request{ID: 42, Count: 20}, new(report))
	}
}

func (l *lab) fetch(n int) error {
	batch, err := l.worker.FetchNoWait(n)
	if err != nil {
		return err
	}
	for msg := range batch.Messages() {
		l.pending = append(l.pending, msg)
	}
	return batch.Error()
}

func (l *lab) queue(ctx context.Context, r request) error {
	switch r.Action {
	case "purge":
		if err := l.stream.Purge(ctx); err != nil {
			return err
		}
		l.pending = nil
	case "publish":
		if r.Count < 1 || r.Count > batchLimit {
			return errInput
		}
		info, err := l.stream.Info(ctx)
		if err != nil {
			return err
		}
		if info.State.Msgs != 0 {
			return errBatch
		}
		for i := range r.Count {
			body := fmt.Appendf(nil, `{"event":"order_created","order_id":%d}`, i+1)
			if _, err := l.js.Publish(ctx, "orders.created", body); err != nil {
				return err
			}
		}
	case "fetch":
		return l.fetch(batchLimit)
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
