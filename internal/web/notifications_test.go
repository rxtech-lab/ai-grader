package web

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestFormatGradingCompletion(t *testing.T) {
	cases := []struct {
		name      string
		homework  string
		groupWork bool
		stats     gradingRunStats
		wantTitle string
		wantBody  string
	}{
		{
			name:      "single submission graded",
			homework:  "HW 1",
			stats:     gradingRunStats{graded: 1},
			wantTitle: "Grading complete",
			wantBody:  "HW 1 · 1 submission graded",
		},
		{
			name:      "multiple submissions graded",
			homework:  "HW 1",
			stats:     gradingRunStats{graded: 3},
			wantTitle: "Grading complete",
			wantBody:  "HW 1 · 3 submissions graded",
		},
		{
			name:      "group work graded",
			homework:  "Project",
			groupWork: true,
			stats:     gradingRunStats{graded: 2},
			wantTitle: "Grading complete",
			wantBody:  "Project · 2 groups graded",
		},
		{
			name:      "mixed graded and failed and input",
			homework:  "HW 2",
			stats:     gradingRunStats{graded: 4, needsInput: 1, failed: 2},
			wantTitle: "Grading complete",
			wantBody:  "HW 2 · 4 graded, 1 needs input, 2 failed",
		},
		{
			name:      "identification only",
			homework:  "Lab 1",
			groupWork: true,
			stats:     gradingRunStats{identified: 3},
			wantTitle: "Group identification complete",
			wantBody:  "Lab 1 · 3 groups identified",
		},
		{
			name:      "only needs input",
			homework:  "Lab 1",
			groupWork: true,
			stats:     gradingRunStats{needsInput: 1},
			wantTitle: "Grading needs input",
			wantBody:  "Lab 1 · 1 group needs clarification",
		},
		{
			name:      "only failed",
			homework:  "HW 3",
			stats:     gradingRunStats{failed: 1},
			wantTitle: "Grading failed",
			wantBody:  "HW 3 · 1 submission failed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			title, body := formatGradingCompletion(tc.homework, tc.groupWork, tc.stats)
			if title != tc.wantTitle || body != tc.wantBody {
				t.Fatalf("got (%q, %q), want (%q, %q)", title, body, tc.wantTitle, tc.wantBody)
			}
		})
	}
}

type scriptedGrader struct {
	started chan string
	finish  chan error
}

func (p scriptedGrader) Grade(ctx context.Context, req agent.Request, _ func(string)) (grader.Result, error) {
	p.started <- req.Submission.Student.ID
	select {
	case err := <-p.finish:
		if err != nil {
			return grader.Result{}, err
		}
		return grader.Result{Grades: []grader.Grade{{Index: 0, Score: 1}}}, nil
	case <-ctx.Done():
		return grader.Result{}, ctx.Err()
	}
}

func TestGradingCompletionEvents(t *testing.T) {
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
	roster := "Student ID,First Name,Last Name\n1001,Ada,Wong\n1002,Sam,Chan\n"
	if err := os.WriteFile(filepath.Join(root, "roster.csv"), []byte(roster), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		if err := os.WriteFile(filepath.Join(subs, fmt.Sprintf("Student_100%d.txt", i)), []byte("Answer"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	provider := scriptedGrader{make(chan string, 4), make(chan error, 4)}
	app := New(ctx, Options{DB: db, Workspace: root, Provider: provider, Concurrency: 1})
	defer app.Close()
	server := httptest.NewServer(app.Handler())
	defer server.Close()
	c := client{t, server.URL}
	base := "/api/classes/1/homeworks/hw"
	request := func(method, path string, body any) {
		t.Helper()
		if code := c.do(method, path, body, nil); code != http.StatusOK {
			t.Fatalf("%s %s returned %d", method, path, code)
		}
	}
	request("POST", "/api/classes", map[string]any{
		"name": "Algorithms", "courseNumber": "CS101", "term": "Fall", "year": 2027, "rosterPath": "roster.csv",
	})
	hw := grader.Homework{ID: "hw", Title: "Homework 1", TotalPoints: 1, Questions: []grader.Question{{Title: "Answer", TotalPoints: 1}}}
	request("POST", "/api/classes/1/homeworks", map[string]any{"homework": hw})
	request("POST", base+"/source", map[string]any{"path": "submissions"})

	// Subscribe to gradebook-wide grading events.
	streamCtx, cancelStream := context.WithCancel(ctx)
	defer cancelStream()
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, server.URL+"/api/grading/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	events := make(chan gradingCompleteEvent, 8)
	connected := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		var eventType string
		var dataLines []string
		once := false
		for scanner.Scan() {
			line := scanner.Text()
			if line == ": connected" && !once {
				once = true
				close(connected)
				continue
			}
			if line == "" {
				if eventType == "gradingComplete" && len(dataLines) > 0 {
					var ev gradingCompleteEvent
					if err := json.Unmarshal([]byte(strings.Join(dataLines, "\n")), &ev); err == nil {
						events <- ev
					}
				}
				eventType = ""
				dataLines = nil
			} else if strings.HasPrefix(line, "event: ") {
				eventType = strings.TrimPrefix(line, "event: ")
			} else if strings.HasPrefix(line, "data: ") {
				dataLines = append(dataLines, strings.TrimPrefix(line, "data: "))
			}
		}
	}()
	select {
	case <-connected:
	case <-time.After(5 * time.Second):
		t.Fatal("grading event stream did not connect")
	}

	// 1. Start grading 2 submissions: 1 succeeds, 1 fails -> emits one completion event at the end.
	request("POST", base+"/grade", map[string]any{})
	<-provider.started
	provider.finish <- nil
	<-provider.started
	// Still running the second submission, so no completion event yet.
	select {
	case ev := <-events:
		t.Fatalf("unexpected early completion event: %+v", ev)
	case <-time.After(50 * time.Millisecond):
	}
	provider.finish <- errors.New("boom")

	var first gradingCompleteEvent
	select {
	case first = <-events:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for gradingComplete event")
	}
	if first.ID != 1 || first.ClassID != 1 || first.HomeworkID != "hw" || first.HomeworkName != "Homework 1" ||
		first.Graded != 1 || first.Failed != 1 || first.Title != "Grading complete" ||
		first.Body != "Homework 1 · 1 graded, 1 failed" {
		t.Fatalf("unexpected first event: %+v", first)
	}

	// 2. Regrade all, pause after first starts, stop all -> must NOT emit completion event.
	request("POST", base+"/grade", map[string]any{})
	<-provider.started
	request("POST", base+"/cancel", map[string]any{})
	select {
	case ev := <-events:
		t.Fatalf("stop all should not emit gradingComplete: %+v", ev)
	case <-time.After(150 * time.Millisecond):
	}

	// 3. Grade a single submission after stop -> emits a fresh completion event.
	request("POST", base+"/grade", map[string]any{"indices": []int{0}})
	<-provider.started
	provider.finish <- nil
	var second gradingCompleteEvent
	select {
	case second = <-events:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for second gradingComplete event")
	}
	if second.ID != 2 || second.Graded != 1 || second.Failed != 0 ||
		second.Title != "Grading complete" || second.Body != "Homework 1 · 1 submission graded" {
		t.Fatalf("unexpected second event: %+v", second)
	}
}
