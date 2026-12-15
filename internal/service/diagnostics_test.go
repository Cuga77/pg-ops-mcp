package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"pg-ops-mcp/internal/domain"
	"pg-ops-mcp/internal/security"
)

type blockingDB struct {
	domain.DBInspector
	entered chan bool
}

func (d *blockingDB) ExplainJSON(ctx context.Context, _ string, flag bool) (string, error) {
	select {
	case d.entered <- flag:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	<-ctx.Done()
	return "", ctx.Err()
}

func TestAllExplainsLimited(t *testing.T) {
	db := &blockingDB{entered: make(chan bool, 2)}
	s := NewDiagnosticsService(security.NewSQLGuard(), db, nil, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := s.ExplainQuery(ctx, "SELECT 1", false); done <- err }()
	select {
	case <-db.entered:
	case <-ctx.Done():
		t.Fatal("adapter not called")
	}
	for _, analyze := range []bool{false, true} {
		wait, stop := context.WithTimeout(ctx, 25*time.Millisecond)
		_, err := s.ExplainQuery(wait, "SELECT 1", analyze)
		stop()
		if !errors.Is(err, context.DeadlineExceeded) || len(db.entered) != 0 {
			t.Fatal("semaphore bypass", err)
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.ExplainQuery(t.Context(), "DELETE FROM t", false); !errors.Is(err, security.ErrNonSelectStmt) {
		t.Fatal(err)
	}
	if _, err := s.InspectBrokerLag(t.Context(), ""); !errors.Is(err, ErrNoBroker) {
		t.Fatal(err)
	}
}
