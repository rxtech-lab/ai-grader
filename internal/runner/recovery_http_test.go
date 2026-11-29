package runner_test

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/bootstrap"
	"github.com/sirily11/ai-grader/internal/runner"
	"github.com/sirily11/ai-grader/internal/web"
)

// Run the actual local-session, database bootstrap, grading admission and
// diagnostics handlers while the lifecycle thread is stopped at a checkpoint.
func TestRecoveryHTTPProcess(t *testing.T) {
	dir, stage := os.Getenv("GRADER_FIXTURE_DIR"), os.Getenv("GRADER_FIXTURE_STAGE")
	if dir == "" || (stage != "tail-captured" && stage != "container-removed") {
		t.Skip("subprocess of live Docker crash test")
	}
	ctx := t.Context()
	m, err := runner.OpenManager(filepath.Join(dir, "installation"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if os.Getenv("GRADER_FIXTURE_DISABLED") == "yes" {
		s := m.Settings()
		s.Enabled = false
		if err := m.Configure(ctx, s, false); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewUnstartedServer(nil)
	origin := fmt.Sprintf("http://localhost:%d", server.Listener.Addr().(*net.TCPAddr).Port)
	app, err := bootstrap.New(ctx, web.Options{Sandboxes: m, Workspace: dir}, dir, origin, "")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	server.Config.Handler = app
	server.Start()
	defer server.Close()
	if err := app.CLI(ctx, filepath.Join(dir, "fixture-gradebook.sqlite")); err != nil {
		t.Fatal(err)
	}
	hit, resume := make(chan struct{}), make(chan struct{})
	defer close(resume)
	m.ObserveCheckpointForTest(func(s string) {
		if s == stage {
			close(hit)
			<-resume
		}
	})
	go func() {
		if err := m.Reconcile(ctx); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()
	select {
	case <-hit:
	case <-time.After(25 * time.Second):
		t.Fatal("checkpoint was never reached")
	}
	client := &http.Client{Timeout: 3 * time.Second}
	session, generation := "", ""
	request := func(method, path string, dest any) (int, http.Header) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, origin+path, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		if session != "" {
			req.Header.Set("X-Grader-Session", session)
		}
		if generation != "" {
			req.Header.Set("X-Grader-Generation", generation)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if dest != nil {
			if err := json.NewDecoder(res.Body).Decode(dest); err != nil {
				t.Fatal(err)
			}
		}
		return res.StatusCode, res.Header
	}
	var admin struct{ Session string }
	if status, _ := request("POST", "/api/passkey/session", &admin); status != 200 || admin.Session == "" {
		t.Fatal("local session unavailable")
	}
	session = admin.Session
	var db bootstrap.State
	if status, _ := request("GET", "/api/database", &db); status != 200 || db.State != "Ready" {
		t.Fatalf("fixture gradebook unavailable: %d %v", status, db.State)
	}
	generation = db.Generation
	var diagnostic runner.Diagnostics
	if status, _ := request("GET", "/api/containers", &diagnostic); status != 200 {
		t.Fatalf("diagnostics returned %d", status)
	}
	gradeStatus, headers := request("POST", "/api/classes/1/homeworks/fixture/grade", nil)
	// Swap real gradebook services while the abandoned runtime tail is held at
	// its checkpoint. Log identity, ordering and content belong to the install.
	before := map[string]runner.Log{}
	for _, attempt := range diagnostic.Attempts {
		var tail runner.Log
		path := "/api/containers/attempts/" + attempt.ID + "/logs"
		if status, _ := request("GET", path, &tail); status != 200 {
			t.Fatalf("read pre-switch tail: %d", status)
		}
		before[path] = tail
	}
	if len(before) != 2 {
		t.Fatal("expected two abandoned attempts")
	}
	if err := app.CLI(ctx, filepath.Join(dir, "other-gradebook.sqlite")); err != nil {
		t.Fatal(err)
	}
	for path, expected := range before {
		var actual runner.Log
		if status, _ := request("GET", path, &actual); status != 200 || !reflect.DeepEqual(expected, actual) {
			t.Fatal("database switch changed retained logs")
		}
	}
	ready := 0
	for _, r := range diagnostic.Resources {
		if r.Status == "ready" {
			ready++
		}
	}
	started := diagnostic.Active
	if h, _ := m.Reserve(ctx, func() {}, "blocked", "blocked"); h != nil {
		started++
	}
	report, err := json.Marshal(map[string]any{"phase": diagnostic.Phase, "admitting": diagnostic.Admitting, "ready": ready, "started": started, "gradeStatus": gradeStatus, "retryAfter": headers.Get("Retry-After")})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, stage+".json")
	if err := os.WriteFile(path+".writing", report, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".writing", path); err != nil {
		t.Fatal(err)
	}
	select {}
}
