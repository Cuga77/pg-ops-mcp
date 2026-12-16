//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"pg-ops-mcp/internal/domain"
)

func TestLiveDemo(t *testing.T) {
	t.Chdir("../..")
	err := withLab(t.Context(), func(l *lab) error {
		// A query from a separate connection must be visible to MCP without
		// any simulator action or browser-provided metrics.
		if _, err := l.load.Exec(t.Context(), "SELECT count(*) FROM users WHERE tier = 'pro'"); err != nil {
			t.Fatal(err)
		}
		trace, err := probe(t.Context(), l.cli, "inspect_slow_queries")
		if err != nil {
			t.Fatal(err)
		}
		if trace.Request.ID.String() != trace.Response.ID.String() || !bytes.Contains(trace.Response.Result, []byte("SELECT count(*) FROM users WHERE tier")) {
			t.Fatalf("expected the independent query with matching JSON-RPC IDs: %+v", trace)
		}

		h := handler(l, addr)
		run := func(input request) *report {
			t.Helper()
			body, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+"/api/run", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "http://"+addr)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			var res report
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.Calls) == 0 {
				t.Fatalf("%s: %d %s", input.Action, w.Code, w.Body.String())
			}
			return &res
		}
		decode := func(c call, target any) {
			t.Helper()
			if err := json.Unmarshal(c.Result, target); err != nil {
				t.Fatalf("%s: %v", c.Tool, err)
			}
		}
		var orders []order
		for _, action := range []string{"diagnose", "index"} {
			res := run(request{Action: action, ID: 37, Count: 5})
			if len(res.Calls) != 2 || res.Calls[0].Tool != "inspect_slow_queries" || res.Calls[1].Tool != "explain_query" {
				t.Fatal("missing MCP evidence")
			}
			var stats []domain.SlowQuery
			decode(res.Calls[0], &stats)
			if len(stats) != 3 {
				t.Fatalf("expected 3 statements, got %+v", stats)
			}
			for _, row := range stats {
				if row.Calls != 5 {
					t.Fatalf("statistics leaked between trials: %+v", row)
				}
			}
			var plans []struct {
				Plan struct {
					Rows  int    `json:"Actual Rows"`
					Index string `json:"Index Name"`
				}
			}
			decode(res.Calls[1], &plans)
			if len(plans) != 1 || plans[0].Plan.Rows != 10 || len(res.Orders) != 10 {
				t.Fatal("unexpected customer history")
			}
			if action == "diagnose" {
				orders = res.Orders
			} else if !slices.Equal(orders, res.Orders) || plans[0].Plan.Index != "orders_user_idx" {
				t.Fatal("expected the indexed query to return the same orders")
			}
			var removed bool
			if err := l.admin.QueryRow(t.Context(), "SELECT to_regclass('orders_user_idx') IS NULL").Scan(&removed); err != nil || !removed {
				t.Fatal("temporary index left behind", err)
			}
		}

		var before, after domain.LocksAndBloatReport
		readStatus := func() string {
			var status string
			if err := l.admin.QueryRow(t.Context(), "SELECT status FROM orders WHERE id=12").Scan(&status); err != nil {
				t.Fatal(err)
			}
			return status
		}
		original := readStatus()
		started := run(request{Action: "block", ID: 12})
		decode(started.Calls[0], &before)
		if len(before.ActiveLocks) != 1 || before.ActiveLocks[0].BlockedPID == before.ActiveLocks[0].BlockingPID {
			t.Fatal("missing lock conflict")
		}
		released := run(request{Action: "release"})
		if len(released.Calls) != 2 || released.Updated != 1 || released.ReleasedID != 12 {
			t.Fatalf("release failed: %+v", released)
		}
		decode(released.Calls[0], &before)
		decode(released.Calls[1], &after)
		if len(before.ActiveLocks) != 1 || len(after.ActiveLocks) != 0 || len(after.LongTransactions) != 0 || readStatus() != original {
			t.Fatal("expected both transactions to roll back")
		}

		for _, step := range []struct {
			action   string
			pending  uint64
			ack      int
			messages uint64
		}{{"publish", 7, 0, 7}, {"fetch", 0, 7, 7}, {"ack", 0, 0, 7}, {"purge", 0, 0, 0}} {
			res := run(request{Action: step.action, Count: 7})
			var b domain.BrokerLagReport
			decode(res.Calls[len(res.Calls)-1], &b)
			if len(b.Streams) != 1 || len(b.Streams[0].Consumers) != 1 || b.Streams[0].Messages != step.messages {
				t.Fatalf("%s: %+v", step.action, b)
			}
			c := b.Streams[0].Consumers[0]
			if c.NumPending != step.pending || c.NumAckPending != step.ack {
				t.Fatalf("%s: %+v", step.action, c)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
