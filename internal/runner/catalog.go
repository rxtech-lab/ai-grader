// Package runner owns the installation's grading containers and retained output.
package runner

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sirily11/ai-grader/internal/buildinfo"
	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"
)

const DefaultImage = "ai-grader-runner:local"

func initialImage() string {
	record := buildinfo.Current()
	if record.Channel == "release" {
		return "ghcr.io/rxtech-lab/ai-grader/runner:" + record.Version
	}
	return DefaultImage
}

type Settings struct {
	Enabled  bool   `json:"enabled"`
	Runtime  string `json:"runtime"`
	Image    string `json:"image"`
	Capacity int    `json:"capacity"`
}

func (s Settings) validate() error {
	if s.Runtime != "docker" {
		return errors.New("choose the Docker runtime")
	}
	if !imageName.MatchString(s.Image) {
		return errors.New("enter a local grading image name or digest")
	}
	if s.Capacity < 1 || s.Capacity > 16 {
		return errors.New("choose a container capacity from 1 to 16")
	}
	return nil
}

var imageName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_./:@-]{0,254}$`)
var resourceID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type Resource struct {
	ID                         string `json:"id"`
	AttemptID                  string `json:"attemptId,omitempty"`
	Runtime                    string `json:"runtime"`
	Image                      string `json:"image"`
	Digest                     string `json:"digest"`
	Status                     string `json:"status"`
	endpoint                   string
	captured, removed, cleaned bool
}

type Attempt struct {
	ID         string `json:"id"`
	Homework   string `json:"homework"`
	Student    string `json:"student"`
	Status     string `json:"status"`
	StartedAt  int64  `json:"startedAt"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
	ExitCode   *int   `json:"exitCode,omitempty"`
}

type Diagnostics struct {
	Settings      Settings   `json:"settings"`
	Admitting     bool       `json:"admitting"`
	RuntimeHealth string     `json:"runtimeHealth"`
	Phase         string     `json:"phase"`
	Detail        string     `json:"detail,omitempty"`
	Digest        string     `json:"digest,omitempty"`
	Resources     []Resource `json:"resources"`
	Attempts      []Attempt  `json:"attempts"`
	Active        int        `json:"active"`
}

type Entry struct {
	Seq    int64  `json:"seq"`
	Stream string `json:"stream"`
	Text   string `json:"text"`
}

type Log struct {
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
	Status    string  `json:"status"`
	ExitCode  *int    `json:"exitCode,omitempty"`
	Next      int64   `json:"next"`
}

// All ownership checkpoints, including log capture and its sequence numbers,
// commit through one synchronous local catalog. Database profile changes never
// affect this connection.
const catalogSchema = `
CREATE TABLE IF NOT EXISTS installation (
 id INTEGER PRIMARY KEY CHECK(id=1), owner TEXT NOT NULL,
 enabled BOOLEAN NOT NULL, runtime TEXT NOT NULL, image TEXT NOT NULL, capacity INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS runtimes (endpoint TEXT PRIMARY KEY);
CREATE TABLE IF NOT EXISTS attempts (
 id TEXT PRIMARY KEY, homework TEXT NOT NULL, student TEXT NOT NULL, status TEXT NOT NULL,
 started INTEGER NOT NULL, finished INTEGER NOT NULL DEFAULT 0, exit_code INTEGER
);
CREATE TABLE IF NOT EXISTS resources (
 id TEXT PRIMARY KEY, attempt TEXT NOT NULL DEFAULT '', endpoint TEXT NOT NULL,
 image TEXT NOT NULL, digest TEXT NOT NULL, status TEXT NOT NULL,
 captured BOOLEAN NOT NULL DEFAULT 0, removed BOOLEAN NOT NULL DEFAULT 0, cleaned BOOLEAN NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS output (
 attempt TEXT NOT NULL REFERENCES attempts(id), seq INTEGER NOT NULL, stream TEXT NOT NULL, text TEXT NOT NULL,
 PRIMARY KEY(attempt,seq)
);
`

const resourceFields = "id,attempt,endpoint,image,digest,status,captured,removed,cleaned"

func readResources(ctx context.Context, db *sql.DB) ([]Resource, error) {
	rows, err := db.QueryContext(ctx, "SELECT "+resourceFields+" FROM resources ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := []Resource{}
	for rows.Next() {
		r := Resource{Runtime: "docker"}
		if err := rows.Scan(&r.ID, &r.AttemptID, &r.endpoint, &r.Image, &r.Digest, &r.Status, &r.captured, &r.removed, &r.cleaned); err != nil {
			return nil, err
		}
		if !resourceID.MatchString(r.ID) || (r.AttemptID != "" && !resourceID.MatchString(r.AttemptID)) {
			return nil, errors.New("invalid resource in sandbox ownership catalog")
		}
		res = append(res, r)
	}
	return res, rows.Err()
}

func (m *Manager) Diagnostics(ctx context.Context) (Diagnostics, error) {
	m.mu.Lock()
	d := Diagnostics{RuntimeHealth: m.runtimeHealthLocked(), Settings: m.settings, Admitting: m.admitting, Phase: m.phase, Detail: m.detail, Digest: m.image.digest, Active: len(m.active)}
	db := m.db
	m.mu.Unlock()
	d.Attempts, d.Resources = []Attempt{}, []Resource{}
	if db == nil {
		return d, nil
	}
	var err error
	d.Resources, err = readResources(ctx, db)
	if err != nil {
		return d, err
	}
	rows, err := db.QueryContext(ctx, "SELECT id,homework,student,status,started,finished,exit_code FROM attempts ORDER BY started DESC,rowid DESC LIMIT 200")
	if err != nil {
		return d, err
	}
	defer rows.Close()
	d.Attempts = []Attempt{}
	for rows.Next() {
		var a Attempt
		if err := rows.Scan(&a.ID, &a.Homework, &a.Student, &a.Status, &a.StartedAt, &a.FinishedAt, &a.ExitCode); err != nil {
			return d, err
		}
		d.Attempts = append(d.Attempts, a)
	}
	return d, rows.Err()
}

const chunkLimit = 4096
const retainedEntries = 128

func appendOutput(ctx context.Context, tx *sql.Tx, id, stream, value string) error {
	if id == "" || value == "" {
		return nil
	}
	// Split on UTF-8 boundaries. Docker streams are bytes and can contain arbitrary output.
	value = strings.ToValidUTF8(value, "�")
	for len(value) > 0 {
		n := min(len(value), chunkLimit)
		for n < len(value) && n > 0 && (value[n]&0xc0) == 0x80 {
			n--
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO output(attempt,seq,stream,text) SELECT ?,COALESCE(MAX(seq),0)+1,?,? FROM output WHERE attempt=?", id, stream, value[:n], id); err != nil {
			return err
		}
		value = value[n:]
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM output WHERE attempt=? AND seq <= (SELECT MAX(seq)-? FROM output WHERE attempt=?)", id, retainedEntries, id)
	return err
}

func (m *Manager) record(ctx context.Context, id, stream, value string) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := appendOutput(ctx, tx, id, stream, value); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	m.signalLogs()
	return nil
}

func (m *Manager) Logs(ctx context.Context, id string, after int64) (Log, error) {
	result := Log{Entries: []Entry{}, Next: after}
	if !resourceID.MatchString(id) || after < 0 {
		return result, sql.ErrNoRows
	}
	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		return result, errors.New("sandbox catalog is unavailable; retry recovery")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, "SELECT status,exit_code FROM attempts WHERE id=?", id).Scan(&result.Status, &result.ExitCode); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			m.mu.Lock()
			_, starting := m.active[id]
			m.mu.Unlock()
			if starting {
				result.Status = "starting"
				return result, nil
			}
		}
		return result, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT seq,stream,text FROM output WHERE attempt=? AND seq>? ORDER BY seq", id, after)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.Seq, &e.Stream, &e.Text); err != nil {
			return result, err
		}
		if len(result.Entries) == 0 {
			result.Truncated = e.Seq > after+1
		}
		result.Entries = append(result.Entries, e)
		result.Next = e.Seq
	}
	return result, rows.Err()
}

func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// Open only actual private directories owned by this user.
func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if int(stat.Uid) != os.Getuid() {
		return errors.New("sandbox directory belongs to another OS user")
	}
	if err := unix.Fchmod(fd, 0700); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

func installationLock(dir string) (*os.File, error) {
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "owner.lock"), os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("another Grader service owns this installation or its lock is unavailable: %w", err)
	}
	return lock, nil
}

func openCatalog(dir string) (*sql.DB, error) {
	success := false
	if err := privateDir(filepath.Join(dir, "workspaces")); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, "catalog.sqlite")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: p, RawQuery: "_pragma=synchronous(FULL)&_pragma=fullfsync(ON)&_pragma=foreign_keys(ON)"}).String())
	if err != nil {
		return nil, err
	}
	defer func() {
		if !success {
			db.Close()
		}
	}()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(catalogSchema); err != nil {
		return nil, err
	}
	if _, err := db.Exec("INSERT OR IGNORE INTO installation VALUES(1,?,0,'docker',?,3)", newID(), initialImage()); err != nil {
		return nil, err
	}
	if err := syncDir(dir); err != nil {
		return nil, err
	}
	success = true
	return db, nil
}

func (m *Manager) setAttemptDone(ctx context.Context, id, status string, code *int) error {
	if id == "" {
		return nil
	}
	_, err := m.db.ExecContext(ctx, "UPDATE attempts SET status=?,finished=?,exit_code=? WHERE id=? AND finished=0", status, time.Now().UnixMilli(), code, id)
	if err == nil {
		m.signalLogs()
	}
	return err
}
