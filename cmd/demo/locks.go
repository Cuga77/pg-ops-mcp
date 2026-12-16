package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type conflict struct {
	id      int
	updated int64 // Read only after done closes.
	stop    chan struct{}
	done    chan struct{}
}

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func (l *lab) release() {
	if c := l.lock; c != nil {
		close(c.stop)
		<-c.done
		l.lock = nil
	}
}

func (l *lab) block(ctx context.Context, id int) error {
	holder, err := l.load.Begin(ctx)
	if err != nil {
		return err
	}
	if _, err = holder.Exec(ctx, "UPDATE orders SET status = 'pending' WHERE id = $1", id); err != nil {
		rollback(holder)
		return err
	}
	waiter, err := l.load.Begin(ctx)
	if err != nil {
		rollback(holder)
		return err
	}
	pid := waiter.Conn().PgConn().PID()
	c := &conflict{id: id, stop: make(chan struct{}), done: make(chan struct{})}
	l.lock = c
	// Outlive this HTTP request, but always roll back both sessions, even if
	// the browser disappears. Only the worker touches waiter after this point.
	go func() {
		defer close(c.done)
		lifetime, cancel := context.WithTimeout(context.Background(), 62*time.Second)
		defer cancel()
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			defer rollback(waiter)
			tag, err := waiter.Exec(lifetime, "UPDATE orders SET status = 'paid' WHERE id = $1", id)
			if err == nil {
				c.updated = tag.RowsAffected()
			}
		}()
		select {
		case <-c.stop:
		case <-time.After(time.Minute):
		case <-finished:
		}
		rollback(holder)
		<-finished
	}()
	// Wait for PostgreSQL to register the dependency before asking MCP for it.
	wait, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for {
		var blocked bool
		err = l.admin.QueryRow(wait, "SELECT cardinality(pg_blocking_pids($1)) > 0", pid).Scan(&blocked)
		if err != nil {
			l.release()
			return err
		}
		if blocked {
			return nil
		}
		select {
		case <-c.done:
			return errors.New("waiter exited early")
		case <-time.After(15 * time.Millisecond):
		case <-wait.Done():
			l.release()
			return wait.Err()
		}
	}
}
