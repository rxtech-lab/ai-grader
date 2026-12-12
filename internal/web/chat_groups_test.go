package web

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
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
		if edit(g.ID, "002") == nil {
			t.Fatal("removed a member with a saved zero")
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
	if !strings.Contains(out.Body.String(), "Updated") || len(sess.records) != 2 || sess.records[0].Student.ID != "001" || !sess.records[0].Complete || sess.records[0].Grades[0].Score != 0 || sess.records[1].Student.ID != "003" || len(sess.records[1].Grades) != 0 {
		t.Fatalf("chat %s records %+v", out.Body, sess.records)
	}
}
