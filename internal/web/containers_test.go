package web

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/runner"
)

func TestContainerPullInstallsMissingImage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a Unix Docker CLI fixture")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_HOST", "unix:///fixture")
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("GRADER_TEST_PULLED", filepath.Join(dir, "pulled"))
	digest := "sha256:" + strings.Repeat("a", 64)
	docker := fmt.Sprintf(`#!/bin/sh
[ "$1" = --host ] && [ "$2" = unix:///fixture ] && [ "$3" = image ] || exit 2
case "$4" in
  inspect)
    [ "$7" = registry.example/grader:stable ] || exit 2
    if [ ! -f "$GRADER_TEST_PULLED" ]; then
      echo 'Error response from daemon: No such image: registry.example/grader:stable' >&2
      exit 1
    fi
    echo '{"id":"%s","digests":[]}'
    ;;
  pull)
    [ "$5" = --quiet ] && [ "$6" = -- ] && [ "$7" = registry.example/grader:stable ] || exit 2
    [ ! -f "$GRADER_TEST_PULLED" ] || exit 2
    touch "$GRADER_TEST_PULLED"
    ;;
  *) exit 2 ;;
esac
`, digest)
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0700); err != nil {
		t.Fatal(err)
	}
	handler := ContainerHandler(nil, func() bool { return false })
	for _, attempt := range []string{"missing image", "cached image"} {
		t.Run(attempt, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://localhost/api/containers/pull",
				strings.NewReader(`{"image":"registry.example/grader:stable"}`))
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			var result map[string]string
			if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || res.Code != http.StatusOK || result["digest"] != digest {
				t.Fatalf("pull response: %d %s (%v)", res.Code, res.Body, err)
			}
		})
	}
}

func TestContainerAdmissionPrecedesDatabaseAndDequeue(t *testing.T) {
	m, err := runner.OpenManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	s := New(t.Context(), Options{Sandboxes: m, Workspace: t.TempDir(), Concurrency: 1})
	defer s.Close()
	r := httptest.NewRequest(http.MethodPost, "http://localhost/api/classes/1/homeworks/example/grade", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 503 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("grade response: %d %s", w.Code, w.Body)
	}
	// A queued session cannot launch a provider even if pump is called by a
	// concurrency settings change while recovery is paused.
	sess := &session{srv: s, changed: make(chan struct{}), queue: []grader.Submission{{}}, jobs: []*job{{status: jobQueued}}, pending: []queuedGrade{{index: 0}}}
	s.sessions["fixture"] = sess
	sess.pump()
	if sess.running != 0 || len(sess.pending) != 1 || sess.jobs[0].status != jobQueued {
		t.Fatal("job started before reconciliation")
	}
	diag := httptest.NewRecorder()
	ContainerHandler(m, func() bool { return false }).ServeHTTP(diag, httptest.NewRequest("GET", "http://localhost/api/containers", nil))
	var state runner.Diagnostics
	if err := json.Unmarshal(diag.Body.Bytes(), &state); err != nil || diag.Code != 200 || state.Admitting || state.Active > 0 || len(state.Resources) > 0 {
		t.Fatalf("bootstrap diagnostics: %s %v", diag.Body, err)
	}
}

func readBatch(t *testing.T, in *bufio.Scanner) runner.Log {
	t.Helper()
	for in.Scan() {
		if data, ok := strings.CutPrefix(in.Text(), "data: "); ok {
			var log runner.Log
			if err := json.Unmarshal([]byte(data), &log); err != nil {
				t.Fatal(err)
			}
			return log
		}
	}
	t.Fatalf("log stream ended before replay: %v", in.Err())
	return runner.Log{}
}

func TestDockerIncrementalLogReplay(t *testing.T) {
	if os.Getenv("GRADER_TEST_DOCKER") != "1" {
		t.Skip("requires local grading image")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	m, err := runner.OpenManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	s := m.Settings()
	s.Enabled = true
	if err := m.Configure(ctx, s, false); err != nil {
		t.Fatal(err)
	}
	h, _ := m.Reserve(ctx, cancel, "Fixture homework", "Fixture student")
	if err := h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(ContainerHandler(m, func() bool { return true }))
	defer server.Close()
	events := server.URL + "/api/containers/attempts/" + h.ID + "/events"
	get := func(after string) *http.Response {
		req, err := http.NewRequestWithContext(ctx, "GET", events, nil)
		if err != nil {
			t.Fatal(err)
		}
		if after != "" {
			req.Header.Set("Last-Event-ID", after)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 {
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			t.Fatalf("stream %d %s", res.StatusCode, b)
		}
		return res
	}
	stream := get("")
	defer stream.Body.Close()
	sc := bufio.NewScanner(stream.Body)
	first := readBatch(t, sc)
	if first.Status != "running" || len(first.Entries) != 0 {
		t.Fatalf("unexpected initial log %+v", first)
	}
	done := make(chan error, 1)
	go func() {
		_, err := h.Exec(ctx, []string{"sh", "-c", `printf 'first-stream\n'; while [ ! -f gate ]; do sleep 0.1; done; printf 'second-stream\n' >&2`}, nil)
		done <- err
	}()
	first = readBatch(t, sc)
	if len(first.Entries) != 1 || first.Entries[0].Stream != "stdout" || !strings.Contains(first.Entries[0].Text, "first-stream") {
		t.Fatalf("early output: %+v", first)
	}
	select {
	case <-done:
		t.Fatal("command finished before its output arrived")
	default:
	}
	stream.Body.Close()
	if _, err := h.Exec(ctx, []string{"touch", "gate"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := h.Finish(nil); err != nil {
		t.Fatal(err)
	}
	replay := get(fmt.Sprint(first.Next))
	defer replay.Body.Close()
	batch := readBatch(t, bufio.NewScanner(replay.Body))
	next := first.Next
	stderr := 0
	for _, entry := range batch.Entries {
		next++
		if entry.Seq != next {
			t.Fatalf("replay out of order %+v", batch)
		}
		if entry.Stream == "stderr" && strings.Contains(entry.Text, "second-stream") {
			stderr++
		}
		if strings.Contains(entry.Text, "first-stream") {
			t.Fatal("replayed an acknowledged entry")
		}
	}
	if stderr != 1 || batch.Status != "completed" || batch.ExitCode == nil || *batch.ExitCode != 0 {
		t.Fatalf("final output: %+v", batch)
	}
}
