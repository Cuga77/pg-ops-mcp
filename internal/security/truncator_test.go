package security

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCharTruncator_Truncate(t *testing.T) {
	tr := NewCharTruncator(500)

	short := "short output"
	if got := tr.Truncate(short); got != short {
		t.Fatalf("expected unchanged short output, got %q", got)
	}

	longText := strings.Repeat("a", 800)
	gotText := tr.Truncate(longText)
	if !strings.Contains(gotText, "[TRUNCATED:") {
		t.Fatalf("expected truncation notice in %q", gotText)
	}

	longJSON := `{"items":["` + strings.Repeat("x", 800) + `"]}`
	gotJSON := tr.Truncate(longJSON)
	if !json.Valid([]byte(gotJSON)) {
		t.Fatalf("expected truncated JSON to remain valid JSON, got: %s", gotJSON)
	}
	if !strings.Contains(gotJSON, `"truncated": true`) {
		t.Fatalf("expected truncated flag in JSON, got: %s", gotJSON)
	}
	if n := utf8.RuneCountInString(gotJSON); n > 500 {
		t.Fatalf("expected truncated JSON <= 500 runes, got %d", n)
	}

	// Heavily escaped JSON must still strictly respect maxChars and avoid HTML escaping (<, >, &).
	escapedJSON := `{"q":"` + strings.Repeat(`\n\"<tag>\"`, 150) + `"}`
	gotEscaped := tr.Truncate(escapedJSON)
	if !json.Valid([]byte(gotEscaped)) {
		t.Fatalf("expected escaped truncated JSON to remain valid JSON, got: %s", gotEscaped)
	}
	if strings.Contains(gotEscaped, `\u003c`) {
		t.Fatalf("expected HTML characters not to be escaped in %s", gotEscaped)
	}
	if n := utf8.RuneCountInString(gotEscaped); n > 500 {
		t.Fatalf("expected escaped truncated JSON <= 500 runes, got %d", n)
	}
}
