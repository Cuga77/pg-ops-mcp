//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"pg-ops-mcp/internal/domain"
)

func TestLiveDemo(t *testing.T) {
	t.Chdir("../..")
	err := withLab(t.Context(), func(l *lab) error {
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
		read := func(input request, target any) {
			t.Helper()
			c := run(input).Calls[0]
			if err := json.Unmarshal(c.Result, target); err != nil {
				t.Fatalf("%s: %s %v", input.Action, c.Error, err)
			}
		}

		for _, many := range []bool{false, true} {
			res := run(request{Action: "compare", ID: 37, Range: many})
			if len(res.Calls) != 2*samples {
				t.Fatalf("missing measurements: %d", len(res.Calls))
			}
			want := 10
			if many {
				want *= 37
			}
			for _, c := range res.Calls {
				var plans []struct {
					Plan struct {
						Rows int `json:"Actual Rows"`
					}
				}
				if json.Unmarshal(c.Result, &plans) != nil || len(plans) != 1 || plans[0].Plan.Rows != want {
					t.Fatalf("invalid measurement %s", c.Result)
				}
			}
			var removed bool
			if err := l.admin.QueryRow(t.Context(), "SELECT to_regclass('orders_user_idx') IS NULL").Scan(&removed); err != nil || !removed {
				t.Fatal("temporary index left behind", err)
			}
		}
		c := run(request{Action: "sql", SQL: "DELETE FROM orders"}).Calls[0]
		if c.Error != "only SELECT queries are supported" || c.Args["analyze"] != false {
			t.Fatalf("expected policy rejection: %+v", c)
		}
		c = run(request{Action: "sql", SQL: "SELECT id FROM users WHERE id = 13"}).Calls[0]
		if c.Error != "" || bytes.Contains(c.Result, []byte("Actual Rows")) {
			t.Fatal("expected a non-executing plan")
		}

		var slow []domain.SlowQuery
		read(request{Action: "clear"}, &slow)
		read(request{Action: "load", Count: 3}, &slow)
		if len(slow) != 3 || slow[0].Calls != 3 {
			t.Fatalf("unexpected statements: %+v", slow)
		}
		read(request{Action: "clear"}, &slow)
		if len(slow) > 0 {
			t.Fatal("statistics not reset")
		}

		var locks domain.LocksAndBloatReport
		read(request{Action: "block", ID: 17}, &locks)
		if len(locks.ActiveLocks) != 1 || locks.ActiveLocks[0].BlockedPID == locks.ActiveLocks[0].BlockingPID {
			t.Fatalf("expected two sessions: %+v", locks)
		}
		read(request{Action: "release"}, &locks)
		if len(locks.ActiveLocks) > 0 || len(locks.LongTransactions) > 0 {
			t.Fatal("lock or transaction left behind")
		}

		for _, step := range []struct {
			action  string
			pending uint64
			ack     int
		}{{"publish", 7, 0}, {"fetch", 4, 3}, {"ack", 4, 0}, {"purge", 0, 0}} {
			count := 3
			if step.action == "publish" {
				count = 7
			}
			var b domain.BrokerLagReport
			read(request{Action: step.action, Count: count}, &b)
			if len(b.Streams) != 1 || len(b.Streams[0].Consumers) != 1 {
				t.Fatalf("missing consumer: %+v", b)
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
