// Command demo serves a local lab backed by disposable PostgreSQL and NATS
// instances. Only the lab controls the workload. MCP runs as a separate reader.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

type lab struct {
	admin   *pgxpool.Pool
	load    *pgxpool.Pool
	cli     *client.Client
	js      jetstream.JetStream
	stream  jetstream.Stream
	worker  jetstream.Consumer
	pending []jetstream.Msg
	lock    *conflict
	version string
	rows    int
}

func main() {
	port := flag.Uint("port", 8787, "HTTP port on 127.0.0.1")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *port); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, port uint) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer ln.Close()
	addr := ln.Addr().String()
	return withLab(ctx, func(l *lab) error {
		srv := &http.Server{Handler: handler(l, addr), ReadTimeout: 5 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 60 * time.Second}
		done := make(chan error, 1)
		go func() { done <- srv.Serve(ln) }()
		fmt.Printf("\nОткройте http://%s  ·  Ctrl+C завершает демо и удаляет контейнеры\n", addr)
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 22*time.Second)
			defer cancel()
			return srv.Shutdown(stop)
		}
	})
}

func localPort(port string) testcontainers.CustomizeRequestOption {
	return testcontainers.WithHostConfigModifier(func(cfg *container.HostConfig) {
		cfg.PortBindings = network.PortMap{network.MustParsePort(port): {{HostIP: netip.MustParseAddr("127.0.0.1")}}}
	})
}

func remove(c testcontainers.Container) {
	if err := c.Terminate(context.Background()); err != nil {
		log.Print(err)
	}
}

func withLab(parent context.Context, serve func(*lab) error) error {
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	reader, loader := rand.Text(), rand.Text()
	// NATS parses environment substitutions as configuration literals.
	seed, observer := "seed"+rand.Text(), "reader"+rand.Text()
	pg, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("opsdb"), postgres.WithUsername("postgres"), postgres.WithPassword(rand.Text()),
		postgres.WithInitScripts("deploy/init.sql"),
		testcontainers.WithLabels(map[string]string{"pg-ops-mcp.lab": "postgres"}),
		testcontainers.WithEnv(map[string]string{"DIAGNOSTIC_PASSWORD": reader, "LOAD_PASSWORD": loader}),
		testcontainers.WithCmdArgs("-c", "shared_preload_libraries=pg_stat_statements"), localPort("5432/tcp"),
		postgres.BasicWaitStrategies())
	if pg != nil {
		defer remove(pg)
	}
	if err != nil {
		return err
	}
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return err
	}
	pgURL, err := url.Parse(dsn)
	if err != nil {
		return err
	}
	l := new(lab)
	l.admin, err = pgxpool.New(ctx, dsn+"&options=-c%20pg_stat_statements.track%3Dnone")
	if err != nil {
		return err
	}
	defer l.admin.Close()
	if _, err = l.admin.Exec(ctx, "VACUUM ANALYZE orders"); err != nil {
		return err
	}
	if err = l.admin.QueryRow(ctx, "SELECT split_part(current_setting('server_version'), ' ', 1), count(*) FROM orders").Scan(&l.version, &l.rows); err != nil {
		return err
	}
	if _, err = l.admin.Exec(ctx, "SELECT pg_stat_statements_reset()"); err != nil {
		return err
	}
	pgURL.User = url.UserPassword("ops_load", loader)
	l.load, err = pgxpool.New(ctx, pgURL.String())
	if err != nil {
		return err
	}
	defer l.load.Close()
	defer l.release()

	broker, err := testcontainers.Run(ctx, "nats:2.10-alpine",
		testcontainers.WithEnv(map[string]string{"NATS_ADMIN_PASSWORD": seed, "NATS_READ_PASSWORD": observer}),
		testcontainers.WithFiles(testcontainers.ContainerFile{HostFilePath: "deploy/nats.conf", ContainerFilePath: "/etc/nats/local.conf", FileMode: 0644}),
		testcontainers.WithCmd("-c", "/etc/nats/local.conf"),
		testcontainers.WithExposedPorts("4222/tcp"), localPort("4222/tcp"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("4222/tcp")))
	if broker != nil {
		defer remove(broker)
	}
	if err != nil {
		return err
	}
	host, err := broker.PortEndpoint(ctx, "4222/tcp", "")
	if err != nil {
		return err
	}
	nc, err := nats.Connect("nats://"+host, nats.UserInfo("seed", seed))
	if err != nil {
		return err
	}
	defer nc.Close()
	l.js, err = jetstream.New(nc)
	if err != nil {
		return err
	}
	l.stream, err = l.js.CreateStream(ctx, jetstream.StreamConfig{Name: "ORDERS", Subjects: []string{"orders.created"}, Storage: jetstream.MemoryStorage, MaxMsgs: 10000, Discard: jetstream.DiscardNew})
	if err != nil {
		return err
	}
	l.worker, err = l.stream.CreateConsumer(ctx, jetstream.ConsumerConfig{Durable: "orders_worker", AckPolicy: jetstream.AckExplicitPolicy, AckWait: 24 * time.Hour})
	if err != nil {
		return err
	}

	pgURL.User = url.UserPassword("ops_reader", reader)
	natsURL := url.URL{Scheme: "nats", Host: host, User: url.UserPassword("observer", observer)}
	stdio := transport.NewStdio("./bin/pg-ops-mcp", []string{
		"DATABASE_URL=" + pgURL.String(), "MCP_TRANSPORT=stdio", "NATS_URL=" + natsURL.String(),
		"MCP_MAX_OUTPUT_CHARS=65536", "LOG_LEVEL=error",
	})
	l.cli = client.NewClient(&tracedStdio{stdio})
	// The child must outlive the container setup deadline.
	if err = l.cli.Start(parent); err != nil {
		return err
	}
	defer l.cli.Close()
	var init mcp.InitializeRequest
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "orders-demo", Version: "2"}
	if _, err = l.cli.Initialize(ctx, init); err != nil {
		return errors.New("MCP initialization failed")
	}
	cancel()
	return serve(l)
}
