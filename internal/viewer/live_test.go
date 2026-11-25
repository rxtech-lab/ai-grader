package viewer

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/grader"
)

func TestStreamReplaysCurrentStudentAndKeepsPeerEdits(t *testing.T) {
	hw := grader.Homework{Questions: []grader.Question{{TotalPoints: 5}}}
	students := []Student{{ID: "a", Submission: 0}, {ID: "b", Submission: 1, Grades: []grader.Grade{{Score: 3}}}}
	s, err := Start(context.Background(), Session{Homework: hw, Students: students, Live: Live{Phase: "grading"},
		Save: func(context.Context, string, int, float64) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	open := func() *bufio.Reader {
		t.Helper()
		client := http.Client{Timeout: 5 * time.Second}
		r, err := client.Get(s.URL + "api/events")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.Body.Close() })
		if r.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatal(r.Header)
		}
		return bufio.NewReader(r.Body)
	}
	read := func(stream *bufio.Reader, event string, dest any) {
		t.Helper()
		line, err := stream.ReadString('\n')
		if err != nil || line != "event: "+event+"\n" {
			t.Fatalf("event %q: %v", line, err)
		}
		line, err = stream.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), dest); err != nil {
			t.Fatal(err)
		}
		if line, err = stream.ReadString('\n'); err != nil || line != "\n" {
			t.Fatalf("incomplete frame %q: %v", line, err)
		}
	}
	stream := open()
	var snapshot struct {
		Students []Student
		Live     Live
	}
	read(stream, "session", &snapshot)
	if len(snapshot.Students) != 2 || snapshot.Live.Phase != "grading" {
		t.Fatal(snapshot)
	}
	live := Live{Phase: "grading", Grades: []grader.Grade{{Score: 0, Feedback: "Missing answer."}}, Log: []Line{{Kind: "grade", Text: "Q1"}}}
	s.Publish(live, nil)
	var update Live
	read(stream, "live", &update)
	if len(update.Grades) != 1 || update.Grades[0].Feedback != "Missing answer." {
		t.Fatal(update)
	}
	read(open(), "session", &snapshot)
	if len(snapshot.Live.Grades) != 1 {
		t.Fatal("reconnect lost partial grade")
	}

	postStatus(t, s, "score", `{"studentId":"a","index":0,"score":1}`, http.StatusConflict)
	postStatus(t, s, "score", `{"studentId":"b","index":0,"score":4}`, http.StatusOK)
	s.Publish(Live{Phase: "review"}, []Student{{ID: "a", Grades: live.Grades}, {ID: "b", Submission: 1, Grades: []grader.Grade{{Score: 3}}}})
	if g, ok := s.SavedGrade("b", 0); !ok || g.Score != 4 {
		t.Fatal("completion discarded the other student's browser edit", g)
	}
}

func postStatus(t *testing.T, s *Server, endpoint, payload string, status int) {
	t.Helper()
	r, err := http.Post(s.URL+"api/"+endpoint, "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode != status {
		body, _ := io.ReadAll(r.Body)
		t.Fatalf("%s: HTTP %d, wanted %d: %s", endpoint, r.StatusCode, status, body)
	}
}

func TestAnnotationEditsAreScopedToTheFileAndSubpart(t *testing.T) {
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		t.Skip("Poppler not installed")
	}
	student := Student{ID: "a", Grades: []grader.Grade{{Score: 0, Feedback: "Missing proof."}, {Index: 1, Score: 5}}}
	saves := make(chan grader.PDFAnnotations, 4)
	s, err := Start(context.Background(), Session{
		Homework: grader.Homework{Questions: []grader.Question{{TotalPoints: 5}, {TotalPoints: 5}}},
		Students: []Student{student}, Submissions: [][]string{{filepath.Join("testdata", "three-pages.pdf")}, {"other.pdf"}},
		Save: func(context.Context, string, int, float64) error { return nil },
		SaveAnnotations: func(_ context.Context, id string, i int, a grader.PDFAnnotations) error {
			if id != "a" || i != 0 {
				return fmt.Errorf("wrong annotation target %s Q%d", id, i)
			}
			saves <- a
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	postStatus(t, s, "annotation", `{"studentId":"a","index":0,"annotation":{"file":"other.pdf","page":1}}`, http.StatusBadRequest)
	postStatus(t, s, "annotation", `{"studentId":"a","index":0,"annotation":{"file":"three-pages.pdf","page":4}}`, http.StatusBadRequest)
	postStatus(t, s, "annotation", `{"studentId":"a","index":1,"annotation":{"file":"three-pages.pdf","page":1,"bounds":{"left":0.8,"top":0,"right":0.1,"bottom":1}}}`, http.StatusBadRequest)
	postStatus(t, s, "annotation", `{"studentId":"a","index":0,"annotation":{"file":"three-pages.pdf","page":2,"note":" Missing units. "}}`, http.StatusOK)
	saved := <-saves
	if len(saved) != 1 || saved[0].Page != 2 || saved[0].Note != "Missing units." {
		t.Fatal(saved)
	}
	g, _ := s.SavedGrade("a", 0)
	if len(g.Annotations) != 1 || g.Annotations[0] != saved[0] || g.Feedback != "Missing proof." {
		t.Fatal(g)
	}
	postStatus(t, s, "annotation", `{"studentId":"a","index":0,"position":-1,"annotation":{"file":"three-pages.pdf","page":3,"part":"(b)(i)","bounds":{"left":0.25,"top":0.18,"right":0.6,"bottom":0.21}}}`, http.StatusOK)
	if marks := <-saves; len(marks) != 2 || marks[1].Bounds.Left != .25 {
		t.Fatal(marks)
	}
	postStatus(t, s, "annotation", `{"studentId":"a","index":0,"position":1,"expected":{"file":"three-pages.pdf","page":2},"annotation":null}`, http.StatusConflict)
	postStatus(t, s, "annotation", `{"studentId":"a","index":0,"position":0,"annotation":null}`, http.StatusOK)
	if remaining := <-saves; len(remaining) != 1 || remaining[0].Part != "(b)(i)" {
		t.Fatal("wrong subpart removed", remaining)
	}
}
