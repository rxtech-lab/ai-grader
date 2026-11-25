package storage

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"syscall"
	"time"
)

// Turso's HTTP driver sends each request through Go's default HTTP client.
// Long grading turns leave pooled keep-alive connections idle until the edge
// closes them, and Go does not retry a POST on a reused connection, so the
// next statement fails with EOF. These wrappers report such failures as
// driver.ErrBadConn so database/sql discards the connection and retries.

// transient reports whether err means the connection dropped before a reply.
func transient(err error) bool {
	return err != nil && (errors.Is(err, driver.ErrBadConn) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.Is(err, net.ErrClosed))
}

func badConn(err error) error {
	if transient(err) && !errors.Is(err, driver.ErrBadConn) {
		return driver.ErrBadConn
	}
	return err
}

type resilientConnector struct{ driver.Connector }

func (c resilientConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, badConn(err)
	}
	return &resilientConn{conn: conn}, nil
}

// resilientConn converts dropped-connection errors for requests sent outside
// a transaction. Inside a transaction a statement may already have run, so
// those errors pass through and Store.transaction decides whether to retry.
type resilientConn struct {
	conn driver.Conn
	inTx bool
}

func (c *resilientConn) Prepare(query string) (driver.Stmt, error) { return c.conn.Prepare(query) }
func (c *resilientConn) Close() error                              { return c.conn.Close() }
func (c *resilientConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *resilientConn) guard(err error) error {
	if c.inTx {
		return err
	}
	return badConn(err)
}

func (c *resilientConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if p, ok := c.conn.(driver.ConnPrepareContext); ok {
		stmt, err := p.PrepareContext(ctx, query)
		return stmt, c.guard(err)
	}
	stmt, err := c.conn.Prepare(query)
	return stmt, c.guard(err)
}

func (c *resilientConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	b, ok := c.conn.(driver.ConnBeginTx)
	if !ok {
		return nil, errors.New("driver does not support transactions with context")
	}
	tx, err := b.BeginTx(ctx, opts)
	if err != nil {
		return nil, badConn(err) // BEGIN failed, so nothing ran.
	}
	c.inTx = true
	return &resilientTx{tx: tx, conn: c}, nil
}

func (c *resilientConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	e, ok := c.conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	res, err := e.ExecContext(ctx, query, args)
	return res, c.guard(err)
}

func (c *resilientConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	q, ok := c.conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	rows, err := q.QueryContext(ctx, query, args)
	return rows, c.guard(err)
}

func (c *resilientConn) Ping(ctx context.Context) error {
	if p, ok := c.conn.(driver.Pinger); ok {
		return badConn(p.Ping(ctx))
	}
	return nil
}

func (c *resilientConn) ResetSession(ctx context.Context) error {
	if r, ok := c.conn.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

type resilientTx struct {
	tx   driver.Tx
	conn *resilientConn
}

func (t *resilientTx) Commit() error {
	t.conn.inTx = false
	return t.tx.Commit()
}

func (t *resilientTx) Rollback() error {
	t.conn.inTx = false
	return t.tx.Rollback()
}

// errCommit marks a failure from COMMIT, which must not be retried because
// the server may have applied the transaction.
type errCommit struct{ error }

func (e errCommit) Unwrap() error { return e.error }

const transactionAttempts = 3

// errConnectionLost replaces the driver's bare "bad connection" message.
var errConnectionLost = errors.New("lost the connection to the grade database; check the network and try again")

func retryDelay(attempt int) time.Duration { return time.Duration(attempt) * 200 * time.Millisecond }
