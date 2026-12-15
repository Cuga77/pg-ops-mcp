// Package broker reads the two paginated JetStream list endpoints. Each
// inspection owns its connection so cancellation cannot affect other calls.
package broker

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"pg-ops-mcp/internal/domain"
)

type NATSInspector struct{ endpoint *url.URL }

func NewNATSInspector(raw string) (*NATSInspector, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "nats" && u.Scheme != "tls") || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("invalid NATS URL")
	}
	return &NATSInspector{endpoint: u}, nil
}

type session struct {
	conn   net.Conn
	reader *bufio.Reader
}

var errProtocol = errors.New("invalid or unsupported NATS response")

func (s *session) line() (string, error) {
	b, err := s.reader.ReadSlice('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func (s *session) connect(ctx context.Context, u *url.URL) error {
	line, err := s.line()
	if err != nil {
		return err
	}
	var info struct {
		TLSRequired bool `json:"tls_required"`
	}
	if !strings.HasPrefix(line, "INFO ") || json.Unmarshal([]byte(line[5:]), &info) != nil {
		return errProtocol
	}
	if u.Scheme == "tls" || info.TLSRequired {
		conn := tls.Client(s.conn, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
		if err := conn.HandshakeContext(ctx); err != nil {
			return err
		}
		s.conn = conn
		s.reader.Reset(conn)
	}
	opts := map[string]any{"verbose": false, "pedantic": false, "name": "pg-ops-mcp", "lang": "go", "version": "0.3.0"}
	if u.User != nil {
		if password, ok := u.User.Password(); ok {
			opts["user"] = u.User.Username()
			opts["pass"] = password
		} else {
			opts["auth_token"] = u.User.Username()
		}
	}
	payload, err := json.Marshal(opts)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(s.conn, "CONNECT %s\r\n", payload)
	return err
}

type page struct {
	Total  int `json:"total"`
	Offset int `json:"offset"`
	Error  *struct {
		Code int `json:"code"`
	} `json:"error"`
	Streams []struct {
		Config struct {
			Name string `json:"name"`
		} `json:"config"`
		State struct {
			Messages uint64 `json:"messages"`
			Bytes    uint64 `json:"bytes"`
		} `json:"state"`
	} `json:"streams"`
	Consumers []struct {
		Name string `json:"name"`
		domain.ConsumerLag
	} `json:"consumers"`
}

func (s *session) request(subject string, offset int) (page, error) {
	var p page
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return p, err
	}
	inbox := fmt.Sprintf("_INBOX.%x", id)
	payload := fmt.Sprintf(`{"offset":%d}`, offset)
	if _, err := fmt.Fprintf(s.conn, "SUB %s 1\r\nUNSUB 1 1\r\nPUB %s %s %d\r\n%s\r\n", inbox, subject, inbox, len(payload), payload); err != nil {
		return p, err
	}
	for {
		line, err := s.line()
		if err != nil {
			return p, err
		}
		switch {
		case line == "PING":
			if _, err := io.WriteString(s.conn, "PONG\r\n"); err != nil {
				return p, err
			}
		case line == "+OK" || line == "PONG" || strings.HasPrefix(line, "INFO "):
			continue
		case strings.HasPrefix(line, "MSG "):
			f := strings.Fields(line)
			if (len(f) != 4 && len(f) != 5) || f[1] != inbox || f[2] != "1" {
				return p, errProtocol
			}
			size, err := strconv.Atoi(f[len(f)-1])
			if err != nil || size < 2 || size > 4<<20 {
				return p, errProtocol
			}
			body := make([]byte, size+2)
			if _, err = io.ReadFull(s.reader, body); err != nil {
				return p, err
			}
			if string(body[size:]) != "\r\n" || json.Unmarshal(body[:size], &p) != nil || p.Offset != offset || p.Total < 0 {
				return p, errProtocol
			}
			if p.Error != nil {
				return p, fmt.Errorf("JetStream API error %d", p.Error.Code)
			}
			return p, nil
		default:
			return p, errProtocol
		}
	}
}

func (s *session) pages(subject string, visit func(page) (int, error)) error {
	for offset := 0; ; {
		p, err := s.request(subject, offset)
		if err != nil {
			return err
		}
		if p.Total > 1000 {
			return errors.New("JetStream list exceeds 1000 entries")
		}
		n, err := visit(p)
		if err != nil {
			return err
		}
		offset += n
		if offset >= p.Total {
			return nil
		}
		if n == 0 {
			return errProtocol
		}
	}
}

func (n *NATSInspector) InspectLag(ctx context.Context, filter string) (domain.BrokerLagReport, error) {

	u := n.endpoint
	port := u.Port()
	if port == "" {
		port = "4222"
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return domain.BrokerLagReport{}, err
	}
	return n.inspect(ctx, conn, filter)
}

func (n *NATSInspector) inspect(ctx context.Context, conn net.Conn, filter string) (domain.BrokerLagReport, error) {
	report := domain.BrokerLagReport{Broker: "nats-jetstream", CollectedAt: time.Now().UTC(), Streams: []domain.StreamSummary{}}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	s := session{conn, bufio.NewReaderSize(conn, 64<<10)}
	if err := s.connect(ctx, n.endpoint); err != nil {
		return report, err
	}
	totalConsumers := 0
	err := s.pages("$JS.API.STREAM.LIST", func(p page) (int, error) {
		for _, stream := range p.Streams {
			name := stream.Config.Name
			if name == "" || strings.ContainsAny(name, ".*> \t\r\n") {
				return 0, errProtocol
			}
			if !strings.Contains(name, filter) {
				continue
			}
			summary := domain.StreamSummary{Name: name, Messages: stream.State.Messages, Bytes: stream.State.Bytes, Consumers: []domain.ConsumerLag{}}
			err := s.pages("$JS.API.CONSUMER.LIST."+name, func(cp page) (int, error) {
				totalConsumers += len(cp.Consumers)
				if totalConsumers > 5000 {
					return 0, errors.New("too many consumers")
				}
				for _, c := range cp.Consumers {
					c.Stream = name
					c.Consumer = c.Name
					summary.Consumers = append(summary.Consumers, c.ConsumerLag)
				}
				return len(cp.Consumers), nil
			})
			if err != nil {
				return 0, err
			}
			report.Streams = append(report.Streams, summary)
		}
		return len(p.Streams), nil
	})
	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	return report, err
}
