package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const addr = "127.0.0.1:8787"

func TestLocalAPI(t *testing.T) {
	const origin = "http://" + addr
	h := handler(new(lab), addr)
	for _, tc := range []struct {
		host, source, body string
		want               int
	}{
		{"example.org", origin, "{}", 403},
		{addr, "https://other.invalid", "{}", 403},
		{addr, "", "{}", 403},
		{addr, origin, `{"action":"exec","sql":"DELETE FROM orders"}`, 400},
		{addr, origin, `{"action":"diagnose","id":5001,"count":3}`, 400},
		{addr, origin, `{"action":"index","id":1,"count":-1}`, 400},
		{addr, origin, `{"action":"publish","count":101}`, 400},
		{addr, origin, `{"action":"broker","admin":true}`, 400},
		{addr, origin, `{"action":"broker"}{}`, 400},
		{addr, origin, strings.Repeat(" ", 65536) + "{}", 400},
	} {
		r := httptest.NewRequest(http.MethodPost, origin+"/api/run", strings.NewReader(tc.body))
		r.Host = tc.host
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", tc.source)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s %.80s: got %d, want %d", tc.host, tc.source, tc.body, w.Code, tc.want)
		}
	}
}

func TestProbeRejectsLabActions(t *testing.T) {
	for _, name := range []string{"incident", "drain", "optimize", "unlock", "reset"} {
		if _, err := probe(t.Context(), nil, name); err != errInput {
			t.Errorf("probe accepted %q", name)
		}
	}
}
