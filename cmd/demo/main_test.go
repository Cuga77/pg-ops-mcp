package main

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestOfflineDemo(t *testing.T) {
	page, err := os.ReadFile("../../demo/index.html")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := bytes.Cut(page, []byte(snapshotTag))
	if !ok {
		t.Fatal("snapshot missing")
	}
	raw, _, ok := bytes.Cut(rest, []byte("</script>"))
	if !ok {
		t.Fatal("unterminated snapshot")
	}
	var s snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if s.SQL != query || s.DDL != createIndex || s.Rows != 50000 || s.DeniedSQL != rejected || s.DeniedError == "" || s.Warmups != warmups {
		t.Fatal("the recorded example needs to be regenerated")
	}
	for node, plans := range map[string][]json.RawMessage{"Seq Scan": s.Before, "Index Only Scan": s.After} {
		if len(plans) != samples {
			t.Fatalf("%s: %d samples", node, len(plans))
		}
		for _, plan := range plans {
			var result []struct{ Plan map[string]any }
			if json.Unmarshal(plan, &result) != nil || len(result) != 1 || result[0].Plan["Node Type"] != node || result[0].Plan["Actual Rows"] != float64(10) {
				t.Fatalf("unexpected %s result", node)
			}
		}
	}
}

func TestRender(t *testing.T) {
	raw := []byte(snapshotTag + "old</script><script>start()</script>")
	out, err := render(raw, snapshot{SQL: "</script>"})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("old")) || bytes.Count(out, []byte("</script>")) != 2 || !bytes.HasSuffix(out, []byte("<script>start()</script>")) {
		t.Fatal("unsafe or corrupted snapshot")
	}
	if _, err := render([]byte(snapshotTag), snapshot{}); err == nil {
		t.Fatal("expected invalid template to fail")
	}
}
