package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

type askingGrader func(context.Context, agent.Request) (grader.Result, error)

func (f askingGrader) Grade(ctx context.Context, req agent.Request, _ func(string)) (grader.Result, error) {
	return f(ctx, req)
}

func TestAnswerGradingQuestionContinuesActiveJob(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Student_1001.txt"), []byte("Answer"), 0600); err != nil {
		t.Fatal(err)
	}
	class, err := db.CreateClass(ctx, "Class", []grader.Student{{ID: "1001", Name: "Ada Wong"}})
	if err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "hw", Title: "Homework", TotalPoints: 1, Questions: []grader.Question{{Title: "Answer", TotalPoints: 1}}}
	if err := db.PrepareBatch(ctx, storage.Batch{Homework: hw, ClassID: class.ID}); err != nil {
		t.Fatal(err)
	}
	const issue = "Does the appendix count?"
	var calls atomic.Int32
	var phase atomic.Int32
	provider := askingGrader(func(ctx context.Context, req agent.Request) (grader.Result, error) {
		calls.Add(1)
		if phase.Load() == 4 {
			if req.Model != "override" || req.RoleInstructions != "check math" || !strings.Contains(req.ReviewContext, "reviewed") {
				return grader.Result{}, fmt.Errorf("invalid saved review context")
			}
			return grader.Result{Grades: []grader.Grade{{Index: 0, Score: 0.75, Feedback: "corrected"}}}, nil
		}
		if phase.Load() > 0 {
			draft := grader.Grade{Index: 0, Score: 0, Feedback: "draft deduction"}
			if err := req.Events(agent.Event{Kind: agent.EventGrade, Grade: draft}); err != nil {
				return grader.Result{}, err
			}
			if req.ReviewContext == "" {
				if req.Model != "main" || req.RoleInstructions != "check evidence" {
					return grader.Result{}, fmt.Errorf("wrong primary")
				}
				if _, err := req.AskInstructor(ctx, agent.InstructorQuestion{Unresolved: issue}); err != nil {
					return grader.Result{}, err
				}
				return grader.Result{Grades: []grader.Grade{draft}, Usage: grader.Usage{InputTokens: 4}}, nil
			}
			if req.Model != "second" || req.RoleInstructions != "audit" || !strings.Contains(req.ReviewContext, "draft deduction") || !strings.Contains(req.ReviewContext, "Only page two") {
				return grader.Result{}, fmt.Errorf("invalid handoff")
			}
			switch phase.Load() {
			case 1:
				return grader.Result{}, fmt.Errorf("review failed")
			case 2:
				_, err := req.AskInstructor(ctx, agent.InstructorQuestion{Unresolved: "Review?"})
				return grader.Result{}, err
			}
			return grader.Result{Grades: []grader.Grade{{Index: 0, Score: 0.5, Feedback: "reviewed"}}, Usage: grader.Usage{Model: "second", InputTokens: 3}}, nil
		}
		if err := req.Events(agent.Event{Kind: agent.EventQuestion, Grade: grader.Grade{Index: 0}}); err != nil {
			return grader.Result{}, err
		}
		for _, want := range []string{"Use the appendix", "Only page two"} {
			answer, err := req.AskInstructor(ctx, agent.InstructorQuestion{Unresolved: issue, Options: []string{"Use the appendix", "Ignore it"}, MultiSelect: true})
			if err != nil {
				return grader.Result{}, err
			}
			if answer != want {
				return grader.Result{}, fmt.Errorf("received %q, want %q", answer, want)
			}
		}
		return grader.Result{Grades: []grader.Grade{{Index: 0, Score: 1}}}, nil
	})
	app := New(ctx, Options{DB: db, Workspace: root, Provider: provider, Concurrency: 1})
	defer app.Close()
	handler := app.Handler()
	base := fmt.Sprintf("/api/classes/%d/homeworks/hw", class.ID)
	request := func(method, path string, input, output any, want int) {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		resp := httptest.NewRecorder()
		req := httptest.NewRequest(method, "http://127.0.0.1"+base+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(resp, req)
		if resp.Code != want {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, resp.Code, want, resp.Body)
		}
		if output != nil {
			if err := json.NewDecoder(resp.Body).Decode(output); err != nil {
				t.Fatal(err)
			}
		}
	}
	type snapshot struct {
		Generation      uint64
		Running, Queued int
		Jobs            []jobDTO
		Records         []recordDTO
	}
	wait := func(match func(jobDTO) bool) snapshot {
		t.Helper()
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(time.Millisecond) {
			var snap snapshot
			request("GET", "", nil, &snap, 200)
			if len(snap.Jobs) == 1 && match(snap.Jobs[0]) {
				return snap
			}
		}
		t.Fatal("grading job did not reach the expected state")
		return snapshot{}
	}
	request("POST", "/source", sourceInput{Path: root}, nil, 200)
	request("POST", "/grade", map[string]any{}, nil, 200)
	first := wait(func(j jobDTO) bool { return j.QuestionID != 0 })
	j := first.Jobs[0]
	if first.Running != 1 || first.Queued != 0 || j.Status != jobGrading || j.Issue != issue || j.Question == nil || len(j.QuestionOptions) != 2 || !j.MultiSelect {
		t.Fatalf("question replaced or lost state from the active job: %+v", first)
	}
	reply := map[string]any{"homeworkGeneration": first.Generation, "index": j.Index, "issue": issue, "questionId": j.QuestionID, "answer": "Use the appendix"}
	var outcome struct{ Continued bool }
	request("POST", "/answer-group-question", reply, &outcome, 200)
	if !outcome.Continued {
		t.Fatal("answer did not continue the job")
	}
	second := wait(func(next jobDTO) bool { return next.QuestionID > j.QuestionID })
	request("POST", "/answer-group-question", reply, nil, 409)
	reply["questionId"], reply["answer"] = second.Jobs[0].QuestionID, "Only page two"
	request("POST", "/answer-group-question", reply, nil, 200)
	finished := wait(func(j jobDTO) bool { return j.Status == jobDone })
	if done := finished.Jobs[0]; done.StartedAt != j.StartedAt || done.Issue != "" || len(done.Log) < len(j.Log) ||
		!strings.Contains(done.Log[len(done.Log)-1].Text, "Only page two") || calls.Load() != 1 || len(finished.Records) != 1 || !finished.Records[0].Complete {
		t.Fatalf("expected one completed attempt after both replies: %+v (calls=%d)", finished, calls.Load())
	}
	request("POST", "/grade", map[string]any{}, nil, 200)
	pending := wait(func(j jobDTO) bool { return j.QuestionID != 0 })
	request("POST", "/cancel", map[string]any{}, nil, 200)
	stopped := wait(func(j jobDTO) bool { return j.Status == jobCanceled })
	reply["questionId"] = pending.Jobs[0].QuestionID
	request("POST", "/answer-group-question", reply, nil, 409)
	if stopped.Jobs[0].Issue != "" || stopped.Jobs[0].QuestionID != 0 || !stopped.Records[0].Complete {
		t.Fatalf("cancel did not clear the question or preserve the saved grade: %+v", stopped)
	}

	team := gradingTeam{Enabled: true, Reviewer: "codex", Instructions: "check evidence", ReviewerInstructions: "audit", ReviewerModel: "second"}
	settings := map[string]any{"gradingAgent": "codex", "model": "main", "concurrency": 1, "gradingTeam": team}
	raw, _ := json.Marshal(settings)
	resp := httptest.NewRecorder()
	put := httptest.NewRequest("PUT", "http://127.0.0.1/api/settings", bytes.NewReader(raw))
	put.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(resp, put)
	if resp.Code != 200 || !reflect.DeepEqual(loadPreferences(root).data.Team, team) {
		t.Fatalf("settings: %s", resp.Body)
	}
	for n := int32(1); n <= 3; n++ {
		phase.Store(n)
		request("POST", "/grade", map[string]any{}, nil, 200)
		pending := wait(func(j jobDTO) bool { return j.QuestionID != 0 })
		reply["questionId"] = pending.Jobs[0].QuestionID
		request("POST", "/answer-group-question", reply, nil, 200)
		status := jobError
		if n == 2 {
			wait(func(j jobDTO) bool { return j.Reviewing && j.Issue == "Review?" })
			request("POST", "/cancel", map[string]any{}, nil, 200)
			status = jobCanceled
		}
		if n == 3 {
			status = jobDone
		}
		snap := wait(func(j jobDTO) bool { return j.Status == status })
		record := snap.Records[0]
		if n < 3 && record.Raw != 1 || n == 3 && (record.Raw != 0.5 || record.Usage.InputTokens != 7) {
			t.Fatalf("phase %d: %+v", n, record)
		}
	}

	phase.Store(4)
	before := calls.Load()
	override := gradingTeam{Enabled: true, Reviewer: "codex", ReviewerModel: "override", ReviewerInstructions: "check math"}
	request("POST", "/grade", map[string]any{"indices": []int{0}, "gradingTeam": override, "reviewSaved": true}, nil, 200)
	reviewed := wait(func(j jobDTO) bool { return j.Status == jobDone && j.Reviewing })
	if reviewed.Records[0].Raw != 0.75 || calls.Load() != before+1 || !reflect.DeepEqual(loadPreferences(root).data.Team, team) {
		t.Fatal("saved review must use only the reviewer and preserve defaults")
	}
}

func TestSavedAssessmentUsesOnlyCompleteTeam(t *testing.T) {
	sess := session{hw: grader.Homework{GroupWork: true}, queue: []grader.Submission{{Path: "team.pdf"}}, records: []grader.Record{
		{GroupKey: "team.pdf", GroupName: "Team", Student: grader.Student{ID: "1", Name: "Lin", Email: "private"}, MemberEvidence: "author", Complete: true},
		{GroupKey: "other.pdf", Student: grader.Student{ID: "3"}, Complete: true},
		{GroupKey: "team.pdf", GroupName: "Team", Student: grader.Student{ID: "2", Name: "Sam"}, Feedback: "feedback"},
	}}
	if sess.savedAssessment(0) != nil {
		t.Fatal("partial team cannot be reviewed as complete")
	}
	sess.records[2].Complete = true
	saved := sess.savedAssessment(0)
	if saved == nil || len(saved.Members) != 2 || saved.Members[0].Student.Email != "" || saved.Members[0].Evidence != "author" || saved.Members[1].Feedback != "feedback" {
		t.Fatalf("unexpected draft: %+v", saved)
	}
}

func TestDebateGrading(t *testing.T) {
	for _, mode := range []string{"draft", "saved", "failure", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			team := gradingTeam{Enabled: true, Instructions: "main guidance", Reviewers: []gradingReviewer{
				{Agent: "codex", Model: "first", Instructions: "check math"},
				{Agent: "codex", Model: "second", Instructions: "check citations"},
			}}
			var calls []string
			var saved *grader.Result
			if mode == "saved" {
				saved = &grader.Result{Feedback: "draft"}
			}
			server := &Server{provider: askingGrader(func(ctx context.Context, req agent.Request) (grader.Result, error) {
				calls = append(calls, req.Model)
				var h reviewHistory
				if req.ReviewContext != "" {
					if err := json.Unmarshal([]byte(req.ReviewContext), &h); err != nil || h.Draft.Feedback != "draft" {
						t.Fatalf("invalid history %+v", h)
					}
				}
				feedback := "draft"
				switch req.Model {
				case "first":
					if !req.PeerReview || req.RoleInstructions != "check math" || len(h.Reviews) != 0 {
						t.Fatal("first reviewer")
					}
					if _, err := req.AskInstructor(ctx, agent.InstructorQuestion{Unresolved: "round up?"}); err != nil {
						t.Fatal(err)
					}
					feedback = "first opinion"
					if mode == "cancel" {
						cancel()
					}
				case "second":
					if !req.PeerReview || req.RoleInstructions != "check citations" || len(h.Reviews) != 1 || h.Reviews[0].Feedback != "first opinion" || len(h.InstructorAnswers) != 1 || h.InstructorAnswers[0].Answer != "yes" {
						t.Fatalf("second reviewer: %+v", h)
					}
					if mode == "failure" {
						return grader.Result{}, fmt.Errorf("unavailable")
					}
					feedback = "second opinion"
				case "main":
					if req.RoleInstructions != "main guidance" || req.PeerReview {
						t.Fatal("wrong grader")
					}
					if req.ReconcileReviews {
						if len(h.Reviews) != 2 || h.Reviews[1].Feedback != "second opinion" {
							t.Fatal("missing reviews")
						}
						feedback = "final"
					}
				}
				return grader.Result{Feedback: feedback, Usage: grader.Usage{Model: req.Model, InputTokens: 3}}, nil
			})}
			if err := server.validateReviewers(&team); err != nil {
				t.Fatal(err)
			}
			result, err := server.gradeWithTeam(ctx, agent.Request{Model: "main", AskInstructor: func(context.Context, agent.InstructorQuestion) (string, error) { return "yes", nil }}, "codex", team, saved, func(string) {}, func() {})
			want := "main,first,second,main"
			switch mode {
			case "saved":
				want = "first,second,main"
			case "failure":
				want = "main,first,second"
			case "cancel":
				want = "main,first"
			}
			if strings.Join(calls, ",") != want {
				t.Fatalf("calls %v", calls)
			}
			if mode == "failure" || mode == "cancel" {
				if err == nil || result.Feedback != "" {
					t.Fatal("incomplete review returned grades")
				}
			} else if err != nil || result.Feedback != "final" || result.Usage.InputTokens != 3*len(calls) {
				t.Fatalf("%+v %v", result, err)
			}
		})
	}
}

func TestValidateReviewerList(t *testing.T) {
	s := &Server{}
	for _, panel := range [][]gradingReviewer{{}, {{Agent: "codex"}, {Agent: "invalid"}}} {
		if s.validateReviewers(&gradingTeam{Enabled: true, Reviewers: panel}) == nil {
			t.Fatal("invalid panel accepted")
		}
	}
}
