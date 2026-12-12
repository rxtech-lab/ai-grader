package web

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

type teamProvider struct {
	t                  *testing.T
	reference          string
	identified, graded atomic.Int32
}

func (p *teamProvider) Grade(_ context.Context, req agent.Request, _ func(string)) (grader.Result, error) {
	if req.GroupReference != p.reference || len(req.ClassMembers) != 3 || len(req.Submission.Files()) != 1 {
		p.t.Errorf("wrong group inputs: %q, %+v, %v", req.GroupReference, req.ClassMembers, req.Submission.Files())
	}
	result := grader.Result{Members: []grader.MemberResult{
		{Student: grader.Student{Name: "Lee, Ada"}, Evidence: "Report byline, page 1"},
		{Student: grader.Student{ID: "0042"}, Evidence: "Teams.csv row 3"},
	}}
	if req.IdentifyOnly {
		p.identified.Add(1)
		result.GroupName = "Team Azure"
		if req.Sandbox != nil || len(req.GroupMembers) != 0 {
			p.t.Error("identification should use only the supplied evidence")
		}
	} else {
		p.graded.Add(1)
		if len(req.GroupMembers) != 2 {
			p.t.Errorf("lost prior group: %+v", req.GroupMembers)
		}
		for i := range result.Members {
			result.Members[i].Grades = []grader.Grade{{Index: 0, Score: float64(5 - i)}}
		}
	}
	return result, nil
}

func TestGroupReviewAndIndependentScores(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	root := t.TempDir()
	dir := filepath.Join(root, "reports")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := "adalee_0017_1234_MSBD5017_Group7_Final_Technical_Report.txt"
	for name, text := range map[string]string{
		"roster.csv":        "Student ID,First Name,Last Name\n0017,Ada,Lee\n0042,Bo,Wu\n0026,Cam,Ho\n",
		"reports/" + file:   "Final report by Ada Lee and Bo Wu, Team Azure",
		"reports/Teams.csv": "Team,Student ID\n7,0017\n7,0042\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	provider := &teamProvider{t: t, reference: filepath.Join(dir, "Teams.csv")}
	app := New(ctx, Options{DB: db, Workspace: root, Provider: provider})
	defer app.Close()
	server := httptest.NewServer(app.Handler())
	defer server.Close()
	c := client{t, server.URL}
	post := func(path string, body any) {
		t.Helper()
		var reply map[string]any
		if code := c.do("POST", path, body, &reply); code != 200 || reply["needsMatch"] == true {
			t.Fatalf("%s returned %d %+v", path, code, reply)
		}
	}
	post("/api/classes", map[string]any{"name": "Projects", "courseNumber": "CS101", "term": "Fall", "year": 2026, "rosterPath": "roster.csv"})
	hw := grader.Homework{ID: "final", Title: "Final project", GroupWork: true, TotalPoints: 5, Questions: []grader.Question{{Title: "Report", TotalPoints: 5}}}
	post("/api/classes/1/homeworks", map[string]any{"homework": hw})
	base := "/api/classes/1/homeworks/final"
	type snapshot struct {
		Generation      uint64
		Groups          []reviewGroup
		Rows            []row
		Records         []recordDTO
		Jobs            []jobDTO
		Running, Queued int
	}
	load := func() snapshot {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var snap snapshot
			if code := c.do("GET", base, nil, &snap); code != 200 {
				t.Fatalf("get: %d", code)
			}
			if snap.Running+snap.Queued == 0 {
				return snap
			}
			if time.Now().After(deadline) {
				t.Fatalf("stuck jobs: %+v", snap.Jobs)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	// The optional reference is next to the report. It is never itself a submission.
	source := sourceInput{Path: dir, Reference: provider.reference}
	post(base+"/source", source)
	pending := load()
	if len(pending.Groups) != 1 || pending.Groups[0].Name != "Group 7" || pending.Groups[0].File != file ||
		len(pending.Rows) != 4 || pending.Rows[0].Kind != "group" || len(pending.Records) != 0 || provider.identified.Load() != 0 {
		t.Fatalf("pending hand-in: %+v", pending)
	}
	identify := func(generation uint64, wantCode, wantQueued int, ids ...string) {
		t.Helper()
		var reply struct{ Queued int }
		body := map[string]any{"homeworkGeneration": generation, "rowIds": ids}
		if code := c.do("POST", base+"/identify-groups", body, &reply); code != wantCode || reply.Queued != wantQueued {
			t.Fatalf("identify: status %d, queued %d", code, reply.Queued)
		}
	}
	report := pending.Rows[0].ID
	identify(pending.Generation+1, 409, 0, report)
	identify(pending.Generation, 400, 0)
	identify(pending.Generation, 200, 0, pending.Rows[1].ID)
	identify(pending.Generation, 200, 1, report, report)
	snap := load()
	if snap.Generation != pending.Generation || provider.identified.Load() != 1 || provider.graded.Load() != 0 {
		t.Fatal("standalone identification must not replace the source or run grading")
	}
	identify(snap.Generation, 200, 0, report, "0042")
	if len(snap.Groups) != 1 || snap.Groups[0].Name != "Team Azure" || snap.Groups[0].ID != pending.Groups[0].ID || !slices.Equal(snap.Groups[0].RowIDs, []string{"0017", "0042"}) ||
		len(snap.Rows) != 3 || snap.Rows[2].Kind != "roster" || snap.Rows[2].DisplayID != "0026" ||
		len(snap.Records) != 2 || len(snap.Jobs) != 1 || !snap.Jobs[0].IdentifyOnly || snap.Jobs[0].Status != jobDone {
		t.Fatalf("identified team: %+v", snap)
	}
	for i, record := range snap.Records {
		if record.Complete || len(record.Grades) > 0 || record.MemberEvidence == "" || snap.Rows[i].Queue != 0 || snap.Rows[i].Submission != 0 {
			t.Fatalf("membership should reference the shared report with no marks: %+v", snap)
		}
	}
	source.IdentifyGroups = true
	post(base+"/source", source)
	snap = load()
	if provider.identified.Load() != 2 || !snap.Jobs[0].IdentifyOnly || snap.Jobs[0].Status != jobDone {
		t.Fatalf("source import should still refresh an ungraded team: %+v", snap)
	}
	post(base+"/score", map[string]any{"studentId": "0042", "index": 0, "score": 0})
	identify(snap.Generation, 200, 0, report, "0042")
	post(base+"/source", source)
	snap = load()
	if provider.identified.Load() != 2 || len(snap.Records[0].Grades) != 0 || !snap.Records[1].Complete || snap.Records[1].Final != 0 {
		t.Fatalf("a zero mark must prevent rediscovery and stay individual: %+v", snap)
	}
	post(base+"/grade", map[string]any{"skipCompleted": true})
	snap = load()
	if provider.graded.Load() != 1 || snap.Jobs[0].Status != jobDone || snap.Records[0].Final != 5 || !snap.Records[1].Complete || snap.Records[1].Final != 0 {
		t.Fatalf("grading pending members replaced an existing zero: %+v", snap)
	}
	post(base+"/grade", map[string]any{"indices": []int{0, 0}})
	snap = load()
	if provider.graded.Load() != 2 || snap.Jobs[0].IdentifyOnly || snap.Jobs[0].Status != jobDone || snap.Records[0].Final != 5 || snap.Records[1].Final != 4 {
		t.Fatalf("one grading turn must produce independent results: %+v", snap)
	}
	post(base+"/score", map[string]any{"studentId": "0042", "index": 0, "score": 3.5})
	snap = load()
	if snap.Records[0].Final != 5 || snap.Records[1].Final != 3.5 {
		t.Fatalf("editing a teammate changed other scores: %+v", snap.Records)
	}
	rename := func(generation uint64, id, original, name string, want int) {
		t.Helper()
		body := map[string]any{"homeworkGeneration": generation, "groupId": id, "original": original, "name": name}
		if code := c.do("PUT", base+"/group-name", body, nil); code != want {
			t.Fatalf("rename group returned %d, want %d", code, want)
		}
	}
	g := snap.Groups[0]
	rename(snap.Generation+1, g.ID, g.Name, "New", 409)
	rename(snap.Generation, "missing", g.Name, "New", 409)
	rename(snap.Generation, g.ID, g.Name, "   ", 400)
	rename(snap.Generation, g.ID, g.Name, "Team\nBlue", 400)
	rename(snap.Generation, g.ID, g.Name, "  Team Indigo  ", 200)
	rename(snap.Generation, g.ID, g.Name, "Stale edit", 409)
	renamed := load()
	if renamed.Groups[0].Name != "Team Indigo" || !slices.Equal(renamed.Groups[0].RowIDs, g.RowIDs) ||
		renamed.Records[0].Final != 5 || renamed.Records[1].Final != 3.5 || renamed.Groups[0].File != file {
		t.Fatalf("rename changed grades or membership: %+v", renamed)
	}
	// Removing one class enrollment must leave the rest of the group intact.
	if err := db.RemoveClassStudent(ctx, 1, "0017", "Ada Lee"); err != nil {
		t.Fatal(err)
	}
	remaining := load()
	if len(remaining.Groups) != 1 || remaining.Groups[0].Name != "Team Indigo" ||
		!slices.Equal(remaining.Groups[0].RowIDs, []string{"0042"}) || len(remaining.Records) != 1 || remaining.Records[0].Final != 3.5 {
		t.Fatalf("removed teammate changed the shared submission: %+v", remaining)
	}
	items, err := db.RecycleBin(ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("removed teammate: %+v %v", items, err)
	}
	if err := db.Restore(ctx, "enrollment", items[0].ID); err != nil {
		t.Fatal(err)
	}
	// Reopening without this machine's selected folder still links both records.
	offline := New(ctx, Options{DB: db, Workspace: t.TempDir()})
	defer offline.Close()
	local := httptest.NewServer(offline.Handler())
	defer local.Close()
	var reopened snapshot
	if code := (client{t, local.URL}).do("GET", base, nil, &reopened); code != 200 || len(reopened.Groups) != 1 ||
		reopened.Groups[0].Name != "Team Indigo" || reopened.Groups[0].Queue != -1 || reopened.Groups[0].ID != snap.Groups[0].ID || !slices.Equal(reopened.Groups[0].RowIDs, snap.Groups[0].RowIDs) {
		t.Fatalf("offline review: %+v", reopened)
	}
}

func TestIdentificationDoesNotReplaceActiveJobs(t *testing.T) {
	for _, status := range []string{jobQueued, jobGrading, jobCanceling} {
		s := session{jobs: []*job{{status: status}}}
		if s.enqueueIdentification(0) || s.jobs[0].identifyOnly || s.jobs[0].status != status || len(s.pending) > 0 {
			t.Fatalf("identification replaced a %s job", status)
		}
	}
}

func TestGroupQueueWaitsForActivePhaseBeforeChangingPhases(t *testing.T) {
	sess := session{
		jobs: []*job{
			{status: jobGrading},
			{status: jobQueued},
			{status: jobQueued, identifyOnly: true},
		},
		pending: []queuedGrade{{index: 1}, {index: 2}},
	}
	if sess.nextGroupJob() {
		t.Fatal("queued identification could change which files the active assessment saves")
	}
	sess.jobs[0].status = jobDone
	if !sess.nextGroupJob() || sess.pending[0].index != 2 {
		t.Fatal("identification should run before the next assessment")
	}
	sess.jobs[2].status = jobGrading
	sess.pending = sess.pending[1:]
	if sess.nextGroupJob() {
		t.Fatal("assessment started while identification was still running")
	}
	sess.jobs[2].status = jobError
	sess.jobs[2].issue = "Who belongs to this team?"
	if !sess.nextGroupJob() || sess.pending[0].index != 1 {
		t.Fatal("an unanswered question should not stall queued assessment")
	}
}

func TestGroupLabelsNeverMergeSubmissions(t *testing.T) {
	s := session{hw: grader.Homework{GroupWork: true}, queue: []grader.Submission{
		{Path: "a/Team_B.pdf"}, {Path: "b/Team_B.pdf"}, {Path: "u_LATE_0007_4321_Project_Report.pdf"},
	}, rows: []row{{ID: "one", Kind: "group", Record: -1, Queue: 0}, {ID: "two", Kind: "group", Record: -1, Queue: 1}, {ID: "three", Kind: "group", Record: -1, Queue: 2}}}
	groups := s.reviewGroups()
	if len(groups) != 3 || groups[0].Name != "Team B" || groups[1].ID == groups[0].ID || groups[2].Name != "Project Report" {
		t.Fatalf("group labels: %+v", groups)
	}
	for _, g := range groups {
		if strings.Contains(g.ID, ".pdf") {
			t.Errorf("local filename in group id: %s", g.ID)
		}
	}
}

func TestQueuedTeamRejectsMemberEdits(t *testing.T) {
	s := session{
		hw:      grader.Homework{GroupWork: true, Questions: []grader.Question{{Title: "Report", TotalPoints: 5}}},
		rows:    []row{{ID: "a", Queue: 0, Record: 0}, {ID: "b", Queue: 0, Record: 1}},
		records: []grader.Record{{}, {}}, jobs: []*job{{status: jobQueued}},
	}
	for _, r := range s.rows {
		if _, _, err := s.editable(r.ID, 0, false); err == nil {
			t.Fatalf("allowed an edit to %q while team is queued", r.ID)
		}
	}
	s.jobs[0].status = jobDone
	if _, _, err := s.editable("b", 0, false); err != nil {
		t.Fatalf("edit still blocked after identification: %v", err)
	}
}
