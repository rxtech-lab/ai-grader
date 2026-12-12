package web

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

type groupTurn func(agent.Request) (grader.Result, error)

func (f groupTurn) Grade(_ context.Context, r agent.Request, _ func(string)) (grader.Result, error) {
	return f(r)
}

func TestMultipleTeamUploadsAndClarification(t *testing.T) {
	for _, scenario := range []string{"copies", "distinct", "identify question", "grading question"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			db, err := storage.Open(ctx, ":memory:", "")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			root := t.TempDir()
			dir := filepath.Join(root, "work")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{"ada_001_11_report.txt": "Team report", "bo_002_13_report.txt": "Team report", "ada_001_12_report_copy.txt": "Team report"}
			multiple := scenario == "distinct" || scenario == "identify question"
			if multiple {
				files["bo_002_14_notes.txt"] = "Individual contribution details"
			}
			for name, text := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			members := []grader.Student{{ID: "001", Name: "Lee, Ada"}, {ID: "002", Name: "Bo Wu"}, {ID: "003", Name: "Cam Ho"}}
			class, err := db.CreateClass(ctx, "Projects", members)
			if err != nil {
				t.Fatal(err)
			}
			hw := grader.Homework{ID: "project", Title: "Project", GroupWork: true, TotalPoints: 5, Questions: []grader.Question{{Title: "Contribution", TotalPoints: 5}}}
			if err := db.PrepareBatch(ctx, storage.Batch{Homework: hw, ClassID: class.ID}); err != nil {
				t.Fatal(err)
			}
			var graded, identified atomic.Int32
			provider := groupTurn(func(req agent.Request) (grader.Result, error) {
				if len(req.ClassMembers) != 3 {
					t.Errorf("missing database roster: %+v", req.ClassMembers)
				}
				if req.IdentifyOnly {
					identified.Add(1)
				}
				if (scenario == "grading question" || scenario == "identify question" && req.IdentifyOnly) && !strings.Contains(req.Clarification, "Confirmed") {
					return grader.Result{}, &grader.GroupQuestion{Reason: "Which author contributed the analysis?"}
				}
				out := grader.Result{Members: []grader.MemberResult{
					{Student: grader.Student{Name: "Ada Lee", ID: "21327035"}, Evidence: "Analysis, Table 2"},
					{Student: grader.Student{Name: "Bo Wu", ID: "002"}, Evidence: "Data, Table 2"},
				}}
				if !req.IdentifyOnly {
					graded.Add(1)
					if multiple && (len(req.GroupMembers) != 2 || len(req.Submission.Files()) != 2) || !multiple && len(req.Submission.Files()) != 1 {
						t.Errorf("incorrect grading inputs %+v", req.Submission.Files())
					}
					for i := range out.Members {
						out.Members[i].Grades = []grader.Grade{{Index: 0, Score: float64(5 - i)}}
					}
				}
				return out, nil
			})
			app := New(ctx, Options{DB: db, Workspace: root, Provider: provider, Concurrency: 3})
			defer app.Close()
			server := httptest.NewServer(app.Handler())
			defer server.Close()
			c := client{t, server.URL}
			const base = "/api/classes/1/homeworks/project"
			post := func(path string, body any, want int) {
				t.Helper()
				var reply map[string]any
				if code := c.do("POST", base+path, body, &reply); code != want {
					t.Fatalf("%s: %d %+v", path, code, reply)
				}
			}
			type snapshot struct {
				Generation      uint64
				Groups          []reviewGroup
				Records         []recordDTO
				Jobs            []jobDTO
				Running, Queued int
				Submissions     []struct{ Files []string }
			}
			wait := func() snapshot {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for {
					var s snapshot
					if code := c.do("GET", base, nil, &s); code != 200 {
						t.Fatal(code)
					}
					if s.Running+s.Queued == 0 {
						return s
					}
					if time.Now().After(deadline) {
						t.Fatalf("queue stalled %+v", s)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			post("/source", sourceInput{Path: dir}, 200)
			post("/grade", map[string]any{"skipCompleted": true}, 200)
			snap := wait()
			if strings.Contains(scenario, "question") {
				if len(snap.Records) != 0 || snap.Jobs[0].Issue == "" {
					t.Fatalf("unresolved work saved %+v", snap)
				}
				for _, j := range snap.Jobs {
					answer := map[string]any{"homeworkGeneration": snap.Generation + 1, "issue": j.Issue, "index": j.Index, "answer": "Confirmed Ada"}
					post("/answer-group-question", answer, 409)
					answer["homeworkGeneration"] = snap.Generation
					post("/answer-group-question", answer, 200)
					post("/answer-group-question", answer, 409)
				}
				snap = wait()
			}
			check := func(s snapshot) {
				t.Helper()
				scores := map[string]float64{}
				for _, r := range s.Records {
					scores[r.Student.ID] = r.Final
				}
				if len(s.Groups) != 1 || len(s.Submissions) != 1 || (multiple && len(s.Submissions[0].Files) != 2) || len(s.Jobs) != 1 || len(s.Records) != 2 || scores["001"] != 5 || scores["002"] != 4 || graded.Load() != 1 {
					t.Fatalf("expected one shared grade with two scores: %+v, %d calls", s, graded.Load())
				}
			}
			check(snap)
			if scenario == "distinct" && identified.Load() != 2 {
				t.Fatal("expected identification before grading")
			}
			post("/source", sourceInput{Path: dir, IdentifyGroups: true}, 200)
			post("/grade", map[string]any{"skipCompleted": true}, 200)
			check(wait())
		})
	}
}

func TestChangedTeamNeedsInstructorReview(t *testing.T) {
	sub := grader.Submission{Path: "report.pdf"}
	team := []grader.Student{{Name: "Ada", ID: "001"}, {Name: "Bo", ID: "002"}}
	sess := session{}
	for _, m := range team {
		sess.records = append(sess.records, grader.Record{GroupKey: sub.GroupKey(), Student: m})
	}
	req := agent.Request{Submission: sub, GroupMembers: team}
	result := grader.Result{Members: []grader.MemberResult{{Student: team[0]}}}
	if _, ok := sess.checkConfirmedTeam(req, result).(*grader.GroupQuestion); !ok {
		t.Fatal("missing teammate should trigger a question")
	}
}
