package web

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestAssistantGroupMembershipAndRosterAttachment(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	class, err := db.CreateClass(ctx, "Projects", []grader.Student{{ID: "001", Name: "Anna"}, {ID: "002", Name: "Bo"}, {ID: "003", Name: "Cy"}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "Group_1.txt")
	if err := os.WriteFile(path, []byte("report"), 0600); err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "project", Title: "Project", GroupWork: true, TotalPoints: 5, Questions: []grader.Question{{Title: "Report", TotalPoints: 5}}}
	if err := db.PrepareBatch(ctx, storage.Batch{Homework: hw, ClassID: class.ID}); err != nil {
		t.Fatal(err)
	}
	var sess *session
	const roster = "group,studentId\n1,001\n1,002"
	model := chatFixture(func(req agent.ChatRequest) string {
		if len(req.Attachments) != 1 || req.Attachments[0].Name != "roster.csv" || string(req.Attachments[0].Data) != roster {
			t.Fatalf("missing file: %+v", req.Attachments)
		}
		tools := map[string]agent.ChatTool{}
		for _, tool := range req.Tools {
			tools[tool.Name] = tool
		}
		list := func() chatGroup {
			raw, err := tools["list_groups"].Call(ctx, []byte(`{"classId":1,"homeworkId":"project"}`))
			var groups []chatGroup
			if err != nil || json.Unmarshal([]byte(raw), &groups) != nil || len(groups) != 1 || strings.Contains(raw, dir) {
				t.Fatalf("groups %s %v", raw, err)
			}
			return groups[0]
		}
		edit := func(id string, students ...string) error {
			var members []map[string]string
			for _, student := range students {
				members = append(members, map[string]string{"studentId": student, "evidence": "roster.csv"})
			}
			data, _ := json.Marshal(map[string]any{"groupId": id, "name": "Ocean", "members": members})
			_, err := tools["update_group"].Call(ctx, data)
			return err
		}
		g := list()
		if !g.Selected || len(g.Members) != 0 || g.File != "Group_1.txt" {
			t.Fatalf("unresolved: %+v", g)
		}
		if edit(path, "001") == nil || edit(g.ID, "001", "001") == nil || edit(g.ID, "999") == nil {
			t.Fatal("accepted invalid group or members")
		}
		sess.jobs[0].status = jobQueued
		if edit(g.ID, "001") == nil {
			t.Fatal("modified queued report")
		}
		sess.jobs[0].status = jobIdle
		if err := edit(g.ID, "001", "002"); err != nil {
			t.Fatal(err)
		}
		if edit(g.ID, "003") == nil {
			t.Fatal("accepted stale membership")
		}
		g = list()
		if g.Name != "Ocean" || len(g.Members) != 2 || len(sess.records) != 2 || sess.records[0].MemberEvidence != "roster.csv" || len(sess.records[0].Grades) != 0 {
			t.Fatalf("created group: %+v", sess.records)
		}
		if err := db.UpdateScoreForHomework(ctx, sess.hw, "001", 0, 0); err != nil {
			t.Fatal(err)
		}
		if err := edit(g.ID, "002"); err == nil {
			t.Fatal("removed a member with a saved zero")
		} else {
			req.Events(agent.Event{Kind: agent.EventTool, ItemID: "edit", Text: "Using update group", ToolStatus: "failed", ToolError: err.Error()})
		}
		if err := edit(g.ID, "001", "003"); err != nil {
			t.Fatal(err)
		}
		return "Updated"
	})
	app := New(ctx, Options{DB: db, Workspace: dir, Provider: chatProvider{&fakeProvider{}, model}})
	defer app.Close()
	sess, err = app.homeworkSession(ctx, class.ID, hw.ID)
	if err != nil {
		t.Fatal(err)
	}
	sess.install(dir, "", []grader.Submission{{Path: path}}, true)
	scope, _ := json.Marshal(chatSelectionScope{ClassID: class.ID, HomeworkID: hw.ID, StudentID: sess.rows[0].ID})
	body, _ := json.Marshal(map[string]any{"context": string(scope), "messages": []agent.ExportMessage{{Role: "user", Text: "Update this group"}}, "attachments": []agent.ChatAttachment{{Name: "roster.csv", Data: []byte(roster)}}})
	req := httptest.NewRequest("POST", "http://localhost/api/chat", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	app.Handler().ServeHTTP(out, req)
	if !strings.Contains(out.Body.String(), `"error":"Anna already has marks`) {
		t.Fatalf("tool failure reason missing from chat: %s", out.Body.String())
	}
	if !strings.Contains(out.Body.String(), "Updated") || len(sess.records) != 2 || sess.records[0].Student.ID != "001" || !sess.records[0].Complete || sess.records[0].Grades[0].Score != 0 || sess.records[1].Student.ID != "003" || len(sess.records[1].Grades) != 0 {
		t.Fatalf("chat %s records %+v", out.Body, sess.records)
	}
}

func TestAssistantLinksExtraReportsToExistingTeam(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	roster := []grader.Student{{ID: "001", Name: "Anna"}, {ID: "002", Name: "Bo"}, {ID: "003", Name: "Cy"}}
	class, err := db.CreateClass(ctx, "Projects", roster)
	if err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "project", Title: "Project", GroupWork: true, TotalPoints: 5, Questions: []grader.Question{{Title: "Report", TotalPoints: 5}}}
	if err := db.PrepareBatch(ctx, storage.Batch{Homework: hw, ClassID: class.ID}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var subs []grader.Submission
	for _, name := range []string{"team.pdf", "individual.pdf", "extra.pdf"} {
		subs = append(subs, grader.Submission{Path: filepath.Join(dir, name)})
	}
	team := grader.Result{GroupName: "Team 14"}
	for _, student := range roster[:2] {
		team.Members = append(team.Members, grader.MemberResult{Student: student, Evidence: "Original roster"})
	}
	if _, err := db.SaveGroupMembership(ctx, hw, subs[0], class.ID, team); err != nil {
		t.Fatal(err)
	}
	app := New(ctx, Options{DB: db, Workspace: dir, Provider: &fakeProvider{}})
	defer app.Close()
	sess, err := app.homeworkSession(ctx, class.ID, hw.ID)
	if err != nil {
		t.Fatal(err)
	}
	sess.install(dir, "", subs, true)
	tools, err := app.chatGroupTools(chatSelectionScope{})
	if err != nil {
		t.Fatal(err)
	}
	list := func() []chatGroup {
		t.Helper()
		raw, err := tools[0].Call(ctx, []byte(`{"classId":1,"homeworkId":"project"}`))
		var groups []chatGroup
		if err != nil || json.Unmarshal([]byte(raw), &groups) != nil || strings.Contains(raw, dir) {
			t.Fatalf("list_groups: %s %v", raw, err)
		}
		return groups
	}
	edit := func(id, name string, ids ...string) (string, error) {
		var members []map[string]string
		for _, id := range ids {
			members = append(members, map[string]string{"studentId": id})
		}
		data, _ := json.Marshal(map[string]any{"groupId": id, "members": members, "name": name})
		return tools[1].Call(ctx, data)
	}
	groups := list()
	if len(groups) != 3 {
		t.Fatalf("expected a team and two unresolved reports, got %+v", groups)
	}
	id := groups[1].ID
	for _, ids := range [][]string{{"001"}, {"001", "003"}, {"001", "002", "003"}} {
		if _, err := edit(id, "", ids...); err == nil {
			t.Fatal("accepted partial overlap")
		}
	}
	if _, err := edit(id, "Team 3", "001", "002"); err == nil {
		t.Fatal("accepted conflicting team name")
	}
	sess.jobs[0].status = jobGrading
	if _, err := edit(id, "", "001", "002"); err == nil {
		t.Fatal("attached while grading owner")
	}
	sess.jobs[0].status = jobIdle
	for i, g := range groups[1:] {
		if i == 1 {
			if err := db.UpdateScoreForHomework(ctx, sess.hw, "001", 0, 0); err != nil {
				t.Fatal(err)
			}
		}
		raw, err := edit(g.ID, "", "002", "001")
		if err != nil || !strings.Contains(raw, `"attachedTo":"team.pdf"`) || strings.Contains(raw, dir) {
			t.Fatalf("link upload %d: %s %v", i, raw, err)
		}
		if _, err := edit(g.ID, "", "001", "002"); err == nil {
			t.Fatal("reused stale report ID")
		}
	}
	if got := list(); len(got) != 1 || len(got[0].Members) != 2 || got[0].Name != "Team 14" || !slices.Equal(got[0].AdditionalFiles, []string{"individual.pdf", "extra.pdf"}) {
		t.Fatalf("groups: %+v", got)
	}
	book, err := db.Gradebook(ctx, sess.key)
	if err != nil || len(book.Records) != 2 {
		t.Fatalf("saved records: %+v %v", book.Records, err)
	}
	for _, r := range book.Records {
		if r.GroupKey != subs[0].Path || r.MemberEvidence != "Original roster" || !slices.Equal(r.SubmissionPaths, []string{subs[0].Path, subs[1].Path, subs[2].Path}) {
			t.Fatalf("changed team: %+v", r)
		}
		if r.Student.ID == "001" && (len(r.Grades) != 1 || r.Grades[0].Score != 0) || r.Student.ID == "002" && len(r.Grades) != 0 {
			t.Fatalf("changed marks: %+v", r)
		}
	}
}
