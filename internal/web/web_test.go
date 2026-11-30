package web

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

// fakeProvider grades every question at full credit minus one point on Q1
// and records how many turns run at the same time.
type fakeProvider struct {
	active, peak atomic.Int32
	mu           sync.Mutex
	graded       []gradingCall
}

type gradingCall struct{ id, instruction string }

type chatFixture func(agent.ChatRequest) string

func (f chatFixture) Chat(_ context.Context, req agent.ChatRequest) (string, error) {
	return f(req), nil
}

type chatProvider struct {
	*fakeProvider
	chatFixture
}

func TestAssistantAgentSelection(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fixture := func(name string) chatFixture {
		return func(req agent.ChatRequest) string {
			if req.Context != "HW1" || len(req.Messages) != 1 || req.Messages[0].Text != "Hello" || len(req.Tools) == 0 {
				t.Errorf("%s received unexpected request: model %q, context %q, messages %v, tools %d",
					name, req.Model, req.Context, req.Messages, len(req.Tools))
			}
			return name + "/" + req.Model
		}
	}
	opts := Options{DB: db, Workspace: t.TempDir(), Model: "grading-model",
		Provider: chatProvider{&fakeProvider{}, fixture("codex")}, Claude: fixture("claude")}
	app := New(ctx, opts)
	defer app.Close()
	handler := app.Handler()

	for _, tc := range []struct {
		name, selection, model, reply string
		status                        int
	}{
		{"default", "", "", "codex/grading-model", http.StatusOK},
		{"codex", "codex", "chat-model", "codex/chat-model", http.StatusOK},
		{"claude", "claude", "sonnet", "claude/sonnet", http.StatusOK},
		{"claude default", "claude", "", "claude/", http.StatusOK},
		{"unknown", "other", "", "", http.StatusBadRequest},
		{"unavailable", "claude", "sonnet", "", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := handler
			if tc.name == "unavailable" {
				opts.Claude = nil
				app := New(ctx, opts)
				defer app.Close()
				target = app.Handler()
			}
			body, err := json.Marshal(map[string]any{"agent": tc.selection, "model": tc.model, "context": "HW1",
				"messages": []agent.ExportMessage{{Role: "user", Text: "Hello"}}})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "http://localhost/api/chat", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			target.ServeHTTP(res, req)
			if res.Code != tc.status {
				t.Fatalf("status = %d, want %d, body %s", res.Code, tc.status, res.Body)
			}
			if tc.reply != "" && !strings.Contains(res.Body.String(), `{"text":"`+tc.reply+`","type":"done"}`) {
				t.Fatalf("wrong reply: %s", res.Body)
			}
		})
	}
}

func (p *fakeProvider) Grade(ctx context.Context, req agent.Request, progress func(string)) (grader.Result, error) {
	n := p.active.Add(1)
	defer p.active.Add(-1)
	for {
		peak := p.peak.Load()
		if n <= peak || p.peak.CompareAndSwap(peak, n) {
			break
		}
	}
	progress("Reading submission")
	var result grader.Result
	for i, q := range req.Homework.Questions {
		req.Events(agent.Event{Kind: agent.EventQuestion, Grade: grader.Grade{Index: i}})
		select {
		case <-time.After(60 * time.Millisecond):
		case <-ctx.Done():
			return grader.Result{}, ctx.Err()
		}
		g := grader.Grade{Index: i, Score: q.TotalPoints, Feedback: "Full credit."}
		if i == 0 {
			g.Score, g.Feedback = q.TotalPoints-1, "Missing a step."
		}
		if err := req.Events(agent.Event{Kind: agent.EventGrade, Grade: g}); err != nil {
			return grader.Result{}, err
		}
		result.Grades = append(result.Grades, g)
	}
	result.Feedback = "Good work."
	p.mu.Lock()
	p.graded = append(p.graded, gradingCall{req.Submission.Student.ID, req.RegradeInstruction})
	p.mu.Unlock()
	return result, nil
}

type client struct {
	t   *testing.T
	url string
}

func (c client) do(method, path string, body, out any) int {
	c.t.Helper()
	var reader *bytes.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, c.url+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func TestParallelGradingAndIndependentDeductions(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workspace := t.TempDir()
	provider := &fakeProvider{}
	app := New(ctx, Options{DB: db, Provider: provider, Workspace: workspace, Concurrency: 3})
	defer app.Close()
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	c := client{t, srv.URL}

	roster := filepath.Join(workspace, "class.csv")
	os.WriteFile(roster, []byte("Student ID,First Name,Last Name\n0017,Ada,Wong\n0042,Sam,Chan\n0099,Lee,Ho\n"), 0600)
	var class classDTO
	if code := c.do("POST", "/api/classes", map[string]any{"name": "Blockchain", "courseNumber": "msbd5017", "term": "Fall", "year": 2027, "rosterPath": "class.csv"}, &class); code != 200 || class.Size != 3 {
		t.Fatalf("create class %d %+v", code, class)
	}
	hw := grader.Homework{ID: "hw1", Title: "Homework 1", TotalPoints: 10, Questions: []grader.Question{{Title: "Proof", TotalPoints: 4}, {Title: "Code", TotalPoints: 6}}}
	if code := c.do("POST", "/api/classes/1/homeworks", map[string]any{"homework": hw}, nil); code != 200 {
		t.Fatalf("create homework %d", code)
	}

	subs := filepath.Join(workspace, "submissions")
	os.MkdirAll(subs, 0700)
	pdf, err := os.ReadFile(filepath.Join("..", "viewer", "testdata", "three-pages.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(subs, "Ada_0017.pdf"), pdf, 0600)
	os.WriteFile(filepath.Join(subs, "Sam_0042.txt"), []byte("\ufeff🙂\r\nanswer answer"), 0600)
	var doc bytes.Buffer
	z := zip.NewWriter(&doc)
	xml, err := z.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	xml.Write([]byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Office answer</w:t></w:r></w:p></w:body></w:document>`))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subs, "Sam_0042.docx"), doc.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(subs, "Lee_0099.txt"), []byte("answer"), 0600)

	base := "/api/classes/1/homeworks/hw1"
	if code := c.do("POST", base+"/grade", map[string]any{}, nil); code != http.StatusPreconditionRequired {
		t.Fatalf("grading before preparing: %d", code)
	}
	var source struct{ NeedsMatch bool }
	if code := c.do("POST", base+"/source", map[string]any{"path": "submissions"}, &source); code != 200 || source.NeedsMatch {
		t.Fatalf("source %d %+v", code, source)
	}
	var queued struct{ Queued int }
	if code := c.do("POST", base+"/grade", map[string]any{"skipCompleted": true}, &queued); code != 200 || queued.Queued != 3 {
		t.Fatalf("grade %d %+v", code, queued)
	}

	var snap struct {
		Records    []recordDTO
		Rows       []row
		Generation uint64
		Running    int
		Queued     int
	}
	waitForGrades := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			c.do("GET", base, nil, &snap)
			complete := 0
			for _, r := range snap.Records {
				if r.Complete {
					complete++
				}
			}
			if complete == 3 && snap.Running == 0 && snap.Queued == 0 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("grading did not finish: %+v", snap)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitForGrades()
	if provider.peak.Load() < 2 {
		t.Fatalf("expected parallel grading, peak %d", provider.peak.Load())
	}
	if code := c.do("POST", base+"/grade", map[string]any{"skipCompleted": true}, &queued); code != 200 || queued.Queued != 0 {
		t.Fatalf("completed hand-ins were queued again: %+v", queued)
	}

	if code := c.do("PUT", "/api/settings", map[string]any{"concurrency": 1}, nil); code != 200 {
		t.Fatalf("set concurrency: %d", code)
	}
	studentQueue := -1
	for _, r := range snap.Rows {
		if r.ID == "0042" {
			studentQueue = r.Queue
		}
	}
	if code := c.do("POST", base+"/grade", map[string]any{
		"indices": []int{studentQueue}, "homeworkGeneration": snap.Generation + 1,
	}, nil); code != http.StatusConflict {
		t.Fatalf("grading a stale selection: %d", code)
	}
	for _, regrade := range []struct {
		indices     []int
		instruction string
		want        []gradingCall
	}{
		{[]int{studentQueue}, "  Check the last step.  ", []gradingCall{{"0042", "Check the last step."}}},
		{nil, "Review the proof.", []gradingCall{{"0017", "Review the proof."}, {"0042", "Review the proof."}, {"0099", "Review the proof."}}},
		{[]int{studentQueue}, "  \n ", []gradingCall{{"0042", ""}}},
	} {
		provider.mu.Lock()
		provider.graded = nil
		provider.mu.Unlock()
		body := map[string]any{
			"indices": regrade.indices, "regradeInstruction": regrade.instruction,
			"homeworkGeneration": snap.Generation,
		}
		if code := c.do("POST", base+"/grade", body, &queued); code != 200 || queued.Queued != len(regrade.want) {
			t.Fatalf("regrade %d %+v, want %d queued", code, queued, len(regrade.want))
		}
		waitForGrades()
		provider.mu.Lock()
		got := slices.Clone(provider.graded)
		provider.mu.Unlock()
		slices.SortFunc(got, func(a, b gradingCall) int { return strings.Compare(a.id, b.id) })
		if !slices.Equal(got, regrade.want) {
			t.Fatalf("regrade calls %+v, want %+v", got, regrade.want)
		}
	}

	// A question score edit.
	if code := c.do("POST", base+"/score", map[string]any{"studentId": "0042", "index": 1, "score": 4.5}, nil); code != 200 {
		t.Fatalf("score edit %d", code)
	}
	if code := c.do("POST", base+"/score", map[string]any{"studentId": "0042", "index": 1, "score": 7}, nil); code != http.StatusBadRequest {
		t.Fatalf("score above maximum %d", code)
	}

	second, first := 10, 0
	for pos, mark := range []grader.PDFAnnotation{
		{File: "Sam_0042.txt", Page: 1, Note: "Second occurrence", Quote: "answer", TextStart: &second},
		{File: "Sam_0042.docx", Page: 1, Note: "Extracted text", Quote: "Office answer", TextStart: &first},
	} {
		body := map[string]any{"studentId": "0042", "index": 1, "position": -1, "annotation": mark}
		if code := c.do("POST", base+"/annotation", body, nil); code != http.StatusOK {
			t.Fatalf("add text mark %d: %d", pos, code)
		}
		body["position"], body["expected"] = pos, mark
		changed := mark
		changed.Quote = "A quote that is not in the document"
		body["annotation"] = changed
		if code := c.do("POST", base+"/annotation", body, nil); code != http.StatusBadRequest {
			t.Fatalf("accept stale text selection %d: %d", pos, code)
		}
		changed.Quote, changed.Note = mark.Quote, "Edited"
		body["annotation"] = changed
		if code := c.do("POST", base+"/annotation", body, nil); code != http.StatusOK {
			t.Fatalf("edit text mark %d: %d", pos, code)
		}
	}
	c.do("GET", base, nil, &snap)
	for _, record := range snap.Records {
		if record.Student.ID == "0042" {
			marks := record.Grades[1].Annotations
			if len(marks) != 2 || *marks[0].TextStart != 10 || *marks[1].TextStart != 0 || marks[1].Note != "Edited" {
				t.Fatalf("incorrect saved text marks: %+v", marks)
			}
		}
	}

	if _, err := exec.LookPath("pdfinfo"); err != nil {
		t.Skip("Poppler not installed")
	}
	mark := grader.PDFAnnotation{File: "Ada_0017.pdf", Page: 2, Note: "Step missing", Deducted: new(float64)}
	*mark.Deducted = 1
	if code := c.do("POST", base+"/annotation", map[string]any{"studentId": "0017", "index": 0, "position": -1, "annotation": mark}, nil); code != 200 {
		t.Fatalf("add mark %d", code)
	}
	grade := func() grader.Grade {
		c.do("GET", base, nil, &snap)
		for _, r := range snap.Records {
			if r.Student.ID == "0017" {
				return r.Grades[0]
			}
		}
		t.Fatal("record missing")
		return grader.Grade{}
	}
	// Change the mark's deduction without touching the question score.
	changed := mark
	changed.Deducted = new(float64)
	*changed.Deducted = 2.5
	if code := c.do("POST", base+"/annotation", map[string]any{"studentId": "0017", "index": 0, "position": 0, "expected": mark, "annotation": changed}, nil); code != 200 {
		t.Fatalf("edit mark %d", code)
	}
	if g := grade(); g.Score != 3 || *g.Annotations[0].Deducted != 2.5 {
		t.Fatalf("independent deduction changed the score: %+v", g)
	}
	// Apply a deduction change to the score on request.
	again := changed
	again.Deducted = new(float64)
	*again.Deducted = 1.5
	if code := c.do("POST", base+"/annotation", map[string]any{"studentId": "0017", "index": 0, "position": 0, "expected": changed, "annotation": again, "adjustScore": true}, nil); code != 200 {
		t.Fatalf("adjusting mark %d", code)
	}
	if g := grade(); g.Score != 4 {
		t.Fatalf("expected score 3 + (2.5 - 1.5) = 4, got %+v", g)
	}
	if code := c.do("POST", base+"/annotation", map[string]any{"studentId": "0017", "index": 0, "position": 0, "expected": changed, "annotation": nil}, nil); code != http.StatusConflict {
		t.Fatalf("stale mark accepted %d", code)
	}
	bad := again
	bad.Page = 9
	if code := c.do("POST", base+"/annotation", map[string]any{"studentId": "0017", "index": 0, "position": -1, "annotation": bad}, nil); code != http.StatusBadRequest {
		t.Fatalf("mark past the last page %d", code)
	}

	// Files and export.
	res, err := http.Get(srv.URL + base + "/files/0/pages")
	if err != nil {
		t.Fatal(err)
	}
	body := new(strings.Builder)
	res.Body.Close()
	_ = body
	if res.StatusCode != 200 {
		t.Fatalf("pages %d", res.StatusCode)
	}
	var out struct{ Path string }
	if code := c.do("POST", base+"/export", map[string]any{"path": "grades.csv", "gradedOnly": true}, &out); code != 200 {
		t.Fatalf("export %d", code)
	}
	if code := c.do("POST", base+"/export", map[string]any{"path": "grades.csv", "gradedOnly": true}, nil); code != http.StatusConflict {
		t.Fatalf("overwrote without asking %d", code)
	}
	if data, _ := os.ReadFile(out.Path); !strings.Contains(string(data), "Ada") {
		t.Fatalf("export content %s", data)
	}
}

func TestGuardRejectsCrossSiteRequests(t *testing.T) {
	app := New(context.Background(), Options{Workspace: t.TempDir(), Provider: &fakeProvider{}})
	h := app.Handler()
	for _, tc := range []struct {
		name   string
		mutate func(*http.Request)
		want   int
	}{
		{"rebinding host", func(r *http.Request) { r.Host = "evil.example:7420" }, http.StatusForbidden},
		{"cross-site fetch", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		{"foreign origin", func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, http.StatusForbidden},
		{"form post", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusUnsupportedMediaType},
	} {
		r := httptest.NewRequest("POST", "http://127.0.0.1:7420/api/classes", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		tc.mutate(r)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, w.Code, tc.want)
		}
	}
}
