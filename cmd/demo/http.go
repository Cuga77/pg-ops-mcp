package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"
)

func handler(l *lab, addr string) http.Handler {
	mux := http.NewServeMux()
	for _, file := range []string{"index.html", "practice.html", "style.css", "fonts.css", "app.js", "probe.js", "probe.css"} {
		path := "/" + file
		if file == "index.html" {
			path = "/{$}"
		}
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, "demo/"+file) })
	}
	// One shared experiment at a time. Never interleave DDL or ACK batches.
	busy := make(chan struct{}, 1)
	handle := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Origin") != "http://"+addr {
			http.Error(w, "Откройте демо на локальном сервере", http.StatusForbidden)
			return
		}
		var req request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, errInput.Error(), http.StatusBadRequest)
			return
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			http.Error(w, "Идёт другой эксперимент. Повторите через секунду.", http.StatusConflict)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		var result any
		var err error
		if r.URL.Path == "/api/mcp" {
			result, err = probe(ctx, l.cli, req.Action)
		} else {
			result, err = l.execute(ctx, req)
		}
		switch {
		case errors.Is(err, errInput), errors.Is(err, errLocked), errors.Is(err, errBatch):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case err != nil:
			log.Printf("experiment failed (%T)", err)
			http.Error(w, "Эксперимент не завершён. Проверьте контейнеры и повторите запуск.", http.StatusInternalServerError)
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(result)
		}
	}
	mux.HandleFunc("POST /api/mcp", handle)
	mux.HandleFunc("POST /api/run", handle)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr {
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; font-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}
