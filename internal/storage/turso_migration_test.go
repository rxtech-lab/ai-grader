package storage

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/vault"
)

func TestTursoLegacyMigration(t *testing.T) {
	location := os.Getenv("GRADER_TEST_TURSO_URL")
	if location == "" {
		t.Skip("set GRADER_TEST_TURSO_URL to an empty loopback sqld fixture")
	}
	u, err := url.Parse(location)
	if err != nil || u.Scheme != "http" || !loopback(u.Hostname()) {
		t.Fatal("the test requires a loopback sqld fixture")
	}

	p := vault.Profile{Kind: "turso", Location: location}
	ctx := t.Context()
	if result, err := Probe(ctx, p); err != nil || result.Kind != "empty" {
		t.Fatalf("expected empty fixture: %+v, %v", result, err)
	}
	raw, err := Connect(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	schema, err := os.ReadFile("testdata/legacy.sql")
	if err != nil {
		t.Fatal(err)
	}
	for s := range strings.SplitSeq(string(schema), ";") {
		if strings.TrimSpace(s) == "" {
			continue
		}
		if _, err = raw.db.ExecContext(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	seed := []string{
		"CREATE TABLE classes(id INTEGER PRIMARY KEY,name TEXT NOT NULL COLLATE NOCASE UNIQUE)",
		"INSERT INTO classes VALUES(1,'fixture')",
		"WITH RECURSIVE ids(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM ids WHERE n<178) INSERT INTO students SELECT printf('%03d',n),printf('Student %d',n) FROM ids",
		"WITH RECURSIVE ids(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM ids WHERE n<9) INSERT INTO homeworks(id,title,description,total_points,spec) SELECT printf('hw%d',n),'Homework','',100,'{}' FROM ids",
		"INSERT INTO questions(homework_id,\"index\",title,possible_score) SELECT id,0,'Question',100 FROM homeworks",
		"INSERT INTO graded_questions(student_id,question_id,score) SELECT student_id,questions.id,72 FROM students CROSS JOIN questions ORDER BY student_id,questions.id LIMIT 1523",
	}
	for _, s := range seed {
		if _, err = raw.db.ExecContext(ctx, s); err != nil {
			t.Fatal(err)
		}
	}

	// An error from a later result set must roll back the earlier writes.
	if _, err := raw.db.ExecContext(ctx, "CREATE VIEW class_student_matches AS SELECT 1"); err != nil {
		t.Fatal(err)
	}
	if db, versions, err := Activate(ctx, p, false); err == nil || len(versions) != 0 {
		if db != nil {
			db.Close()
		}
		t.Fatalf("accepted a failed migration batch: %v, %v", versions, err)
	}
	var tables int
	err = raw.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name IN ('grader_migrations','workspace_specs')").Scan(&tables)
	if err != nil || tables != 0 {
		t.Fatalf("failed batch left %d tables: %v", tables, err)
	}
	if _, err := raw.db.ExecContext(ctx, "DROP VIEW class_student_matches"); err != nil {
		t.Fatal(err)
	}

	proxy := httputil.NewSingleHostReverseProxy(u)
	var requests atomic.Int32
	var drop atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var in struct{ Requests []struct{ Type string } }
		if json.Unmarshal(body, &in) == nil && len(in.Requests) > 0 && in.Requests[0].Type != "close" {
			n := requests.Add(1)
			// Lose the catalog request after applying version 1 inside
			// the transaction. Recovery must restart on a fresh stream.
			if n == 5 && drop.CompareAndSwap(true, false) {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				conn.Close()
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	p.Location = server.URL
	before, err := Probe(ctx, p)
	if err != nil || before != (ProbeResult{Kind: "recognized", Classes: 1, Students: 178, Homeworks: 9, Grades: 1523}) {
		t.Fatalf("probe %+v: %v", before, err)
	}
	requests.Store(0)
	drop.Store(true)
	db, versions, err := Activate(ctx, p, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if drop.Load() || requests.Load() > 16 || !slices.Equal(versions, []int{1, 2, 3, 4, 5, 6, 7, 8, 9}) {
		t.Fatalf("expected a successful retry with batched migrations, got %v in %d requests", versions, requests.Load())
	}
	if _, err := db.Identity(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := Probe(ctx, p)
	before.Version = currentVersion
	if err != nil || after != before {
		t.Fatalf("upgraded probe %+v: %v", after, err)
	}
}
