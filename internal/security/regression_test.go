package security

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRedactionBoundaries(t *testing.T) {
	r := NewRegexRedactor()
	for _, s := range []string{
		`Authorization: Basic SensitiveTest==`,
		`SELECT * FROM accounts WHERE password='foo''SensitiveTest'`,
		`SELECT * FROM accounts WHERE "token" = 'SensitiveTest'`,
		`{"token":"abc\"SensitiveTest"}`,
		`{"Filter":"(token = 'one''SensitiveTest'::text)"}`,
		`{"query":"SELECT $$SensitiveTest$$" }`,
		`{"blocked_query":"SELECT 1 /* SensitiveTest */"}`,
		`{"query":"SELECT 'SensitiveTest"}`,
		`{"query":"SELECT 'SensitiveTest'"}`,
	} {
		got := r.Redact(s)
		if strings.Contains(got, "SensitiveTest") {
			t.Errorf("unmasked: %s", got)
		}
		if json.Valid([]byte(s)) && !json.Valid([]byte(got)) {
			t.Errorf("broken JSON: %s", got)
		}
	}
}

func TestKeepSections(t *testing.T) {
	tr := NewCharTruncator(512)
	text := strings.Repeat("ж", 600)
	input := fmt.Sprintf(`{"active_locks":[{"query":%q}],"long_transactions":[{"pid":7}],"dead_tuple_stats":[]}`, text)
	got := tr.Truncate(input)
	for _, part := range []string{`"active_locks":[]`, `"pid":7`, `"dead_tuple_stats":[]`, `"truncated":true`} {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %s: %s", part, got)
		}
	}
	got = tr.Truncate(text)
	omitted := 600 - strings.Count(got, "ж")
	if !strings.Contains(got, fmt.Sprintf("%d chars omitted", omitted)) {
		t.Errorf("wrong omission notice: %s", got)
	}
}

func TestSQLPolicy(t *testing.T) {
	g := NewSQLGuard()
	for _, sql := range []string{
		"SELECT NOW() /* nested /* ; */ comment */; -- end",
		"SELECT 'one''two;three'::text",
		"WITH recent AS (SELECT id FROM items) SELECT count(*) FROM recent",
	} {
		if err := g.ValidateReadOnlySelect(sql); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}
	for _, sql := range []string{
		"SELECT 'unfinished", "SELECT 1 /* unclosed", "SELECT 1 FOR KEY SHARE",
		"SELECT external.custom_function(1)", "SELECT (SELECT unknown_func())", "SELECT 1; SELECT 2",
		"SELECT " + strings.Repeat("1", MaxSQLBytes),
	} {
		if err := g.ValidateReadOnlySelect(sql); err == nil {
			t.Error("expected rejection")
		}
	}
}

func FuzzGuard(f *testing.F) {
	f.Add("SELECT 1")
	f.Add("SELECT 1::int")
	f.Add("SELECT /*")
	f.Add("SELECT $1")
	g := NewSQLGuard()
	f.Fuzz(func(t *testing.T, s string) { _ = g.ValidateReadOnlySelect(s) })
}

func FuzzOutput(f *testing.F) {
	f.Add("проверка", uint16(4))
	f.Add(strings.Repeat("😃", 500), uint16(50))
	r := NewRegexRedactor()
	f.Fuzz(func(t *testing.T, s string, extra uint16) {
		if len(s) > 32768 {
			t.Skip()
		}
		input, err := json.Marshal(map[string]any{"active_locks": []any{map[string]string{"blocked_query": s}}, "token": s})
		if err != nil {
			t.Fatal(err)
		}
		limit := 512 + int(extra)
		clean, err := r.RedactJSON(string(input))
		if err != nil {
			t.Fatal(err)
		}
		got := NewCharTruncator(limit).Truncate(clean)
		if !json.Valid([]byte(got)) || utf8.RuneCountInString(got) > limit {
			t.Fatalf("invalid result %q", got)
		}
	})
}

func TestPlanSummary(t *testing.T) {
	raw := fmt.Sprintf(`[{"Plan":{"Node Type":"Seq Scan","Plan Rows":1000000000000000,"Plans":[{"Filter":%q}]},"Execution Time":12}]`, strings.Repeat("x", 700))
	got := NewCharTruncator(512).Truncate(raw)
	if !strings.Contains(got, "1000000000000000") || !strings.Contains(got, "Seq Scan") || !strings.Contains(got, `"truncated":true`) || !json.Valid([]byte(got)) {
		t.Fatal(got)
	}
}
