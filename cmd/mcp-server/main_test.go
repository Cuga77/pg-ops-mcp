package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestProtected(t *testing.T) {
	h := protected(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }), "test")
	for _, tc := range []struct {
		path, header string
		want         int
	}{
		{"/healthz", "", 204}, {"/sse", "", 401}, {"/message", "Bearer bad", 401}, {"/sse", "Bearer test", 200},
	} {
		req := httptest.NewRequest("GET", tc.path, nil)
		req.Header.Set("Authorization", tc.header)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("response %d for %s", w.Code, tc.path)
		}
	}
}

type testListener struct {
	incoming chan net.Conn
	closed   chan struct{}
}

func (l testListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.incoming:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l testListener) Close() error { close(l.closed); return nil }

func (l testListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestShutdown(t *testing.T) {
	l := testListener{closed: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serveHTTP(ctx, l, server.NewMCPServer("test", "1"), "test") }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown timed out")
	}
	select {
	case <-l.closed:
	default:
		t.Fatal("listener still open")
	}
}

func TestAuthenticatedSSE(t *testing.T) {
	listener := testListener{incoming: make(chan net.Conn), closed: make(chan struct{})}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		a, b := net.Pipe()
		select {
		case listener.incoming <- a:
			return b, nil
		case <-ctx.Done():
			a.Close()
			b.Close()
			return nil, ctx.Err()
		}
	}}
	defer transport.CloseIdleConnections()
	ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- serveHTTP(ctx, listener, server.NewMCPServer("test", "1"), "test") }()
	defer func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	c, err := client.NewSSEMCPClient("http://127.0.0.1/sse", client.WithHTTPClient(&http.Client{Transport: transport}), client.WithHeaders(map[string]string{"Authorization": "Bearer test"}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	var req mcp.InitializeRequest
	req.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	req.Params.ClientInfo = mcp.Implementation{Name: "test-client", Version: "1"}
	if _, err := c.Initialize(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
}
