package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

type controlledGrader struct {
	started chan string
	finish  chan struct{}
}

func (p controlledGrader) Grade(ctx context.Context, req agent.Request, _ func(string)) (grader.Result, error) {
	p.started <- req.Submission.Student.ID
	select {
	case <-p.finish:
		return grader.Result{Grades: []grader.Grade{{Index: 0, Score: 1}}}, nil
	case <-ctx.Done():
		return grader.Result{}, ctx.Err()
	}
}

func TestPauseResumeAndStopGrading(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root := t.TempDir()
	subs := filepath.Join(root, "submissions")
	if err := os.Mkdir(subs, 0700); err != nil {
		t.Fatal(err)
	}
	roster := "Student ID,First Name,Last Name\n1001,Ada,Wong\n1002,Sam,Chan\n1003,Lee,Ho\n"
	if err := os.WriteFile(filepath.Join(root, "roster.csv"), []byte(roster), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		if err := os.WriteFile(filepath.Join(subs, fmt.Sprintf("Student_100%d.txt", i)), []byte("Answer"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	provider := controlledGrader{make(chan string, 3), make(chan struct{}, 1)}
	app := New(ctx, Options{DB: db, Workspace: root, Provider: provider, Concurrency: 1})
	defer app.Close()
	server := httptest.NewServer(app.Handler())
	defer server.Close()
	c := client{t, server.URL}
	base := "/api/classes/1/homeworks/hw"
	request := func(method, path string, body any, want int) {
		t.Helper()
		if code := c.do(method, path, body, nil); code != want {
			t.Fatalf("%s %s returned %d, want %d", method, path, code, want)
		}
	}
	request("POST", "/api/classes", map[string]any{
		"name": "Class", "courseNumber": "C101", "term": "Fall", "year": 2027, "rosterPath": "roster.csv",
	}, http.StatusOK)
	hw := grader.Homework{ID: "hw", Title: "Homework", TotalPoints: 1, Questions: []grader.Question{{Title: "Answer", TotalPoints: 1}}}
	request("POST", "/api/classes/1/homeworks", map[string]any{"homework": hw}, http.StatusOK)
	request("POST", base+"/source", map[string]any{"path": "submissions"}, http.StatusOK)

	type status struct {
		Generation      uint64
		Queued, Running int
		GradingPaused   bool
		Jobs            []jobDTO
		Records         []recordDTO
	}
	waitFor := func(queued, running int, paused bool) status {
		t.Helper()
		var snap status
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if code := c.do("GET", base, nil, &snap); code != http.StatusOK {
				t.Fatalf("get homework: %d", code)
			}
			if snap.Queued == queued && snap.Running == running && snap.GradingPaused == paused {
				return snap
			}
		}
		t.Fatalf("wanted %d queued, %d running, paused=%t, got %+v", queued, running, paused, snap)
		return snap
	}
	started := func() string {
		t.Helper()
		select {
		case id := <-provider.started:
			return id
		case <-time.After(5 * time.Second):
			t.Fatal("no submission started")
			return ""
		}
	}
	request("POST", base+"/grade", map[string]any{}, http.StatusOK)
	first := started()
	generation := waitFor(2, 1, false).Generation
	setPause := func(paused bool, generation uint64, want int) {
		t.Helper()
		request("PUT", base+"/grading-pause", map[string]any{"paused": paused, "homeworkGeneration": generation}, want)
	}
	setPause(true, generation+1, http.StatusConflict)
	setPause(true, generation, http.StatusOK)
	waitFor(2, 1, true)
	provider.finish <- struct{}{}
	completed := func(snap status) []recordDTO {
		return slices.DeleteFunc(slices.Clone(snap.Records), func(r recordDTO) bool { return !r.Complete })
	}
	paused := waitFor(2, 0, true)
	if records := completed(paused); len(records) != 1 || records[0].Student.ID != first {
		t.Fatalf("active submission did not finish during pause: %+v", paused.Records)
	}
	setPause(false, generation, http.StatusOK)
	if second := started(); second == first {
		t.Fatalf("resume repeated completed submission %q", first)
	}
	setPause(true, generation, http.StatusOK)
	request("POST", base+"/cancel", map[string]any{"homeworkGeneration": generation + 1}, http.StatusConflict)
	waitFor(1, 1, true)
	request("POST", base+"/cancel", map[string]any{"homeworkGeneration": generation}, http.StatusOK)
	stopped := waitFor(0, 0, false)
	records := completed(stopped)
	if len(stopped.Jobs) != 3 || stopped.Jobs[0].Status != jobDone || stopped.Jobs[1].Status != jobCanceled || stopped.Jobs[2].Status != jobIdle ||
		len(records) != 1 || records[0].Student.ID != first {
		t.Fatalf("stop should preserve the completed grade, cancel the active job and clear the queue: %+v", stopped)
	}
	select {
	case id := <-provider.started:
		t.Fatalf("cleared submission %q started", id)
	default:
	}
	request("POST", base+"/grade", map[string]any{"skipCompleted": true}, http.StatusOK)
	if id := started(); id == first {
		t.Fatalf("new batch picked completed submission %q", id)
	}
}
