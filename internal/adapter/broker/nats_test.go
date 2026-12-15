package broker

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestJetStream(t *testing.T) {
	inspector, err := NewNATSInspector("nats://observer:example@localhost")
	if err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- serveExample(server) }()
	report, err := inspector.inspect(ctx, client, "ORDER")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(report.Streams) != 1 || report.Streams[0].Messages != 25 || len(report.Streams[0].Consumers) != 1 {
		t.Fatalf("bad report: %+v", report)
	}
	c := report.Streams[0].Consumers[0]
	if c.Stream != "ORDERS" || c.Consumer != "worker" || c.NumPending != 25 || c.NumAckPending != 2 {
		t.Fatalf("wrong consumer: %+v", c)
	}
}

func serveExample(c net.Conn) error {
	defer c.Close()
	fmt.Fprint(c, "INFO {}\r\n")
	r := bufio.NewReader(c)
	line, _ := r.ReadString('\n')
	if !strings.Contains(line, `"user":"observer"`) {
		return fmt.Errorf("missing credentials")
	}
	for _, p := range []struct {
		subject string
		offset  int
		data    string
	}{
		{"STREAM.LIST", 0, `{"offset":0,"total":2,"streams":[{"config":{"name":"OTHER"}}]}`},
		{"STREAM.LIST", 1, `{"offset":1,"total":2,"streams":[{"config":{"name":"ORDERS"},"state":{"messages":25}}]}`},
		{"CONSUMER.LIST.ORDERS", 0, `{"total":1,"consumers":[{"name":"worker","num_pending":25,"num_ack_pending":2}]}`},
	} {
		sub, _ := r.ReadString('\n')
		unsub, _ := r.ReadString('\n')
		pub, _ := r.ReadString('\n')
		body, _ := r.ReadString('\n')
		f := strings.Fields(pub)
		if len(f) != 4 || f[1] != "$JS.API."+p.subject || sub != "SUB "+f[2]+" 1\r\n" || unsub != "UNSUB 1 1\r\n" || body != fmt.Sprintf("{\"offset\":%d}\r\n", p.offset) {
			return fmt.Errorf("wrong request %q %q", pub, body)
		}
		fmt.Fprint(c, "PING\r\n")
		if pong, _ := r.ReadString('\n'); pong != "PONG\r\n" {
			return fmt.Errorf("missing PONG")
		}
		fmt.Fprintf(c, "MSG %s 1 %d\r\n%s\r\n", f[2], len(p.data), p.data)
	}
	return nil
}

func TestUnavailable(t *testing.T) {
	if _, err := NewNATSInspector("http://example"); err == nil {
		t.Fatal("unexpected URL")
	}
	n, _ := NewNATSInspector("nats://localhost")
	client, server := net.Pipe()
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := n.inspect(ctx, client, ""); err == nil {
		t.Fatal("expected timeout")
	}
}
