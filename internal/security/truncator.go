package security

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

type CharTruncator struct{ maxChars int }

func NewCharTruncator(limit int) *CharTruncator {
	if limit <= 0 {
		limit = 16000
	}
	return &CharTruncator{limit}
}

func (t *CharTruncator) Truncate(input string) string {
	total := utf8.RuneCountInString(input)
	if total <= t.maxChars {
		return input
	}
	trimmed := strings.TrimSpace(input)
	if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid([]byte(trimmed)) {
		return t.trimJSON(trimmed)
	}
	keep := t.maxChars
	for {
		notice := fmt.Sprintf("\n\n[TRUNCATED: %d chars omitted out of %d total]", total-keep, total)
		if len(notice) > t.maxChars {
			return notice[:t.maxChars]
		}
		if keep+len(notice) <= t.maxChars {
			end := 0
			for range keep {
				_, size := utf8.DecodeRuneInString(input[end:])
				end += size
			}
			return input[:end] + notice
		}
		keep = t.maxChars - len(notice)
	}
}

// Keep complete rows. Round-robin allocation gives each report section a
// chance to fit, even if an earlier section contains an oversized first row.
func (t *CharTruncator) trimJSON(s string) string {
	const marker = `{"truncated": true}`
	fallback := marker
	if len(fallback) > t.maxChars {
		fallback = "0"
	}
	if s[0] == '[' {
		var rows []json.RawMessage
		if json.Unmarshal([]byte(s), &rows) != nil || t.maxChars < len(marker)+2 {
			return fallback
		}
		if len(rows) == 1 {
			if summary, ok := t.planSummary(rows[0]); ok {
				return summary
			}
		}
		var b strings.Builder
		b.WriteByte('[')
		remaining := t.maxChars - len(marker) - 2
		for _, row := range rows {
			cost := utf8.RuneCount(row) + 1
			if cost > remaining {
				break
			}
			remaining -= cost
			b.Write(row)
			b.WriteByte(',')
		}
		b.WriteString(marker)
		b.WriteByte(']')
		return b.String()
	}
	var report map[string]json.RawMessage
	if json.Unmarshal([]byte(s), &report) != nil {
		return fallback
	}
	type section struct {
		key  string
		rows []json.RawMessage
		kept []json.RawMessage
	}
	var sections []section
	for _, key := range []string{"active_locks", "long_transactions", "dead_tuple_stats", "tables", "streams"} {
		if raw, ok := report[key]; ok {
			sec := section{key: key, kept: []json.RawMessage{}}
			if json.Unmarshal(raw, &sec.rows) != nil {
				return fallback
			}
			sections = append(sections, sec)
			report[key] = json.RawMessage("[]")
		}
	}
	if len(sections) == 0 {
		return fallback
	}
	report["truncated"] = json.RawMessage("true")
	base, _ := json.Marshal(report)
	remaining := t.maxChars - utf8.RuneCount(base)
	if remaining < 0 {
		return fallback
	}
	for {
		more := false
		for i := range sections {
			sec := &sections[i]
			if len(sec.rows) == 0 {
				continue
			}
			more = true
			row := sec.rows[0]
			sec.rows = sec.rows[1:]
			cost := utf8.RuneCount(row)
			if len(sec.kept) > 0 {
				cost++
			}
			if cost <= remaining {
				sec.kept = append(sec.kept, row)
				remaining -= cost
			}
		}
		if !more {
			break
		}
	}
	for _, sec := range sections {
		report[sec.key], _ = json.Marshal(sec.kept)
	}
	out, err := json.Marshal(report)
	if err != nil || utf8.RuneCount(out) > t.maxChars {
		return fallback
	}
	return string(out)
}

// Large PostgreSQL plans are one-element arrays. Keep the root and timing
// metrics even when the child plans cannot fit in the response.
func (t *CharTruncator) planSummary(raw json.RawMessage) (string, bool) {
	var root map[string]json.RawMessage
	var plan map[string]json.RawMessage
	if json.Unmarshal(raw, &root) != nil || json.Unmarshal(root["Plan"], &plan) != nil || plan == nil {
		return "", false
	}
	keep := make(map[string]json.RawMessage)
	for _, key := range []string{"Node Type", "Relation Name", "Index Name", "Plan Rows", "Actual Rows", "Total Cost", "Actual Total Time", "Actual Loops", "Shared Hit Blocks", "Shared Read Blocks"} {
		if value, ok := plan[key]; ok {
			keep[key] = value
		}
	}
	summary := map[string]any{"truncated": true, "Plan": keep}
	for _, key := range []string{"Execution Time", "Planning Time"} {
		if v, ok := root[key]; ok {
			summary[key] = v
		}
	}
	encoded, err := json.Marshal([]any{summary})
	return string(encoded), err == nil && utf8.RuneCount(encoded) <= t.maxChars
}
