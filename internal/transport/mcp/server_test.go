package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"pg-ops-mcp/internal/domain"
	"pg-ops-mcp/internal/security"
	"pg-ops-mcp/internal/service"
)

type stubDB struct {
	domain.DBInspector
	flags []bool
}

func (d *stubDB) ExplainJSON(_ context.Context, _ string, analyze bool) (string, error) {
	d.flags = append(d.flags, analyze)
	return `[{"Plan":{"Plan Rows":1000000000000000,"Filter":"(password = 'one''two'::text)"}}]`, nil
}

func (d *stubDB) SchemaOverview(context.Context) (domain.SchemaOverview, error) {
	return domain.SchemaOverview{}, errors.New("synthetic private data")
}

func (d *stubDB) SlowQueries(context.Context, float64, int) ([]domain.SlowQuery, error) {
	return nil, errors.New("synthetic private data")
}

func TestToolValidation(t *testing.T) {
	db := &stubDB{}
	s := NewServer(service.NewDiagnosticsService(security.NewSQLGuard(), db, nil, 1), time.Second, 512)
	for _, tc := range []struct {
		arg      string
		ok, flag bool
	}{
		{"", true, false}, {`,"analyze":false`, true, false}, {`,"analyze":true`, true, true},
		{`,"analyze":"no"`, false, false}, {`,"analyze":null`, false, false}, {`,"analyse":false`, false, false}, {`,"analyze":1`, false, false},
	} {
		t.Run(tc.arg, func(t *testing.T) {
			db.flags = nil
			msg := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"explain_query","arguments":{"sql":"SELECT 1"%s}}}`, tc.arg)
			res, _ := json.Marshal(s.HandleMessage(t.Context(), json.RawMessage(msg)))
			var rpc struct {
				Result struct {
					Content []struct{ Text string }
					IsError bool
				}
			}
			if err := json.Unmarshal(res, &rpc); err != nil {
				t.Fatal(err)
			}
			if !tc.ok {
				if len(db.flags) != 0 || !rpc.Result.IsError {
					t.Fatalf("invalid input accepted: %s", res)
				}
				return
			}
			if len(db.flags) != 1 || db.flags[0] != tc.flag || len(rpc.Result.Content) != 1 {
				t.Fatalf("wrong execution: %s", res)
			}
			payload := rpc.Result.Content[0].Text
			if !json.Valid([]byte(payload)) || !strings.Contains(payload, "1000000000000000") || strings.Contains(payload, "two") {
				t.Fatalf("unsafe plan: %s", payload)
			}
		})
	}
}

func TestPublicResponses(t *testing.T) {
	s := NewServer(service.NewDiagnosticsService(security.NewSQLGuard(), &stubDB{}, nil, 1), time.Second, 512)
	for _, method := range []string{
		`"method":"resources/read","params":{"uri":"pg://schema/overview"}`,
		`"method":"tools/call","params":{"name":"inspect_slow_queries","arguments":{}}`,
	} {
		payload, _ := json.Marshal(s.HandleMessage(t.Context(), json.RawMessage(`{"jsonrpc":"2.0","id":1,`+method+`}`)))
		if strings.Contains(string(payload), "private") || !strings.Contains(string(payload), "diagnostic failed") {
			t.Errorf("unexpected response %s", payload)
		}
	}
	if s.GetTool("inspect_broker_lag") != nil {
		t.Error("unexpected broker")
	}
}

func TestPrompt(t *testing.T) {
	arg := sanitizePromptArg(" a\n\tбвгд", 5)
	if arg != "a  бв" {
		t.Errorf("prompt %q", arg)
	}
}
