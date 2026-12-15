package storage

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/vault"
	"modernc.org/sqlite"
)

// Observe statements on real SQLite connections so that process and transport
// interruptions can be verified without fault-injection hooks in production.
type migrationObserver struct {
	file  string
	after func(string) error
}

func (o migrationObserver) Driver() driver.Driver { return &sqlite.Driver{} }
func (o migrationObserver) Connect(context.Context) (driver.Conn, error) {
	c, err := o.Driver().Open(o.file)
	if err != nil {
		return nil, err
	}
	return &observedConnection{Conn: c, after: o.after}, nil
}

type observedConnection struct {
	driver.Conn
	after func(string) error
}

func (c *observedConnection) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	result, err := c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
	if err == nil {
		err = c.after(query)
	}
	return result, err
}

func TestLostMigrationCommitReceipt(t *testing.T) {
	p := vault.Profile{Kind: "sqlite", Location: filepath.Join(t.TempDir(), "candidate.db")}
	store := &Store{db: sql.OpenDB(migrationObserver{p.Location, func(statement string) error {
		if statement == "COMMIT" {
			return io.ErrUnexpectedEOF
		}
		return nil
	}})}
	defer store.Close()
	versions, err := store.Migrate(t.Context(), true)
	if err == nil || !slices.Equal(versions, []int{1, 2, 3, 4, 5, 6, 7, 8, 9}) {
		t.Fatalf("lost commit receipt: versions %v, %v", versions, err)
	}
	probe, err := Probe(t.Context(), p)
	if err != nil || probe.Kind != "recognized" || probe.Version != currentVersion {
		t.Fatalf("fresh connection after lost acknowledgment: %+v, %v", probe, err)
	}
}

var crashFixture = flag.String("sqlite-migration-crash-fixture", "", "private file for migration process interruption test")

func TestRecoverInterruptedMigration(t *testing.T) {
	if *crashFixture != "" {
		store := &Store{db: sql.OpenDB(migrationObserver{*crashFixture, func(statement string) error {
			if strings.Contains(statement, "INSERT INTO grader_migrations") {
				os.Stdout.WriteString("migration in progress\n")
				time.Sleep(30 * time.Second)
			}
			return nil
		}})}
		defer store.Close()
		if _, err := store.Migrate(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		return
	}
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	p := vault.Profile{Kind: "sqlite", Location: filepath.Join(t.TempDir(), "candidate.db")}
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRecoverInterruptedMigration$", "-sqlite-migration-crash-fixture", p.Location)
	output, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	child.Stderr = os.Stderr
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	observed := bufio.NewScanner(output)
	ready := observed.Scan() && observed.Text() == "migration in progress"
	_ = child.Process.Kill()
	_ = child.Wait()
	if !ready {
		t.Fatal("interrupted migration did not reach its first version insert")
	}
	probe, err := Probe(ctx, p)
	if err != nil || probe.Kind != "empty" {
		t.Fatalf("crash left fragments in the gradebook: %+v, %v", probe, err)
	}
	s, versions, err := Activate(ctx, p, true)
	if err != nil || !slices.Equal(versions, []int{1, 2, 3, 4, 5, 6, 7, 8, 9}) {
		t.Fatalf("could not finish clean migration: %v, %v", versions, err)
	}
	s.Close()
}
