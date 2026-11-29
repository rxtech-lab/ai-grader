package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sync/atomic"
	"testing"
)

// staleError matches the driver's wrapping of a POST on a closed keep-alive connection.
var staleError = fmt.Errorf("failed to execute SQL:\n%w", &url.Error{Op: "Post", URL: "https://example.turso.io/v2/pipeline", Err: io.EOF})

// flakyConnector hands out connections whose first request fails like a
// connection the server closed while it sat idle in the pool.
type flakyConnector struct {
	stale      atomic.Int32 // Connections that fail on their first request.
	failCommit bool
	down       atomic.Bool // Every request fails, as when the network is gone.
	execs      atomic.Int32
	commits    atomic.Int32
}

func (c *flakyConnector) Connect(context.Context) (driver.Conn, error) {
	return &flakyConn{c: c, stale: c.stale.Add(-1) >= 0}, nil
}
func (c *flakyConnector) Driver() driver.Driver { return nil }

type flakyConn struct {
	c     *flakyConnector
	stale bool
}

func (f *flakyConn) fail() error {
	if f.c.down.Load() {
		return staleError
	}
	if f.stale {
		f.stale = false
		return staleError
	}
	return nil
}
func (f *flakyConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (f *flakyConn) Close() error                        { return nil }
func (f *flakyConn) Begin() (driver.Tx, error) {
	return f.BeginTx(context.Background(), driver.TxOptions{})
}
func (f *flakyConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	return flakyTx{f.c}, nil
}
func (f *flakyConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.c.execs.Add(1)
	return driver.RowsAffected(1), nil
}

func (f *flakyConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	return nil, errors.New("fake driver has no rows")
}

type flakyTx struct{ c *flakyConnector }

func (t flakyTx) Commit() error {
	t.c.commits.Add(1)
	if t.c.failCommit {
		return staleError
	}
	return nil
}
func (t flakyTx) Rollback() error { return nil }

func TestDroppedTursoConnectionsAreRetried(t *testing.T) {
	ctx := context.Background()
	c := new(flakyConnector)
	c.stale.Store(2) // Two idle pooled connections went stale.
	db := sql.OpenDB(resilientConnector{c})
	defer db.Close()
	if _, err := db.ExecContext(ctx, "UPDATE x SET y=1"); err != nil {
		t.Fatalf("statement on a stale connection was not retried: %v", err)
	}
	c.stale.Store(4) // More stale connections than database/sql retries alone.
	s := &Store{db: db}
	if err := s.transaction(ctx, func(tx *queries) error {
		_, err := tx.ExecContext(ctx, "UPDATE x SET y=2")
		return err
	}); err != nil {
		t.Fatalf("transaction on a stale connection was not retried: %v", err)
	}
	if c.execs.Load() != 2 || c.commits.Load() != 1 {
		t.Fatalf("execs %d commits %d", c.execs.Load(), c.commits.Load())
	}
	c.down.Store(true)
	if _, err := s.Records(ctx, "hw"); !errors.Is(err, errConnectionLost) {
		t.Fatalf("persistent failure should explain itself, got %v", err)
	}
	if c.execs.Load() != 2 {
		t.Fatalf("execs %d commits %d", c.execs.Load(), c.commits.Load())
	}
}

func TestAmbiguousCommitIsNotRetried(t *testing.T) {
	ctx := context.Background()
	c := &flakyConnector{failCommit: true}
	db := sql.OpenDB(resilientConnector{c})
	defer db.Close()
	s := &Store{db: db}
	err := s.transaction(ctx, func(tx *queries) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO x VALUES(1)")
		return err
	})
	if !errors.Is(err, io.EOF) || c.commits.Load() != 1 {
		t.Fatalf("commit retried or error lost: %v, %d commits", err, c.commits.Load())
	}
}
