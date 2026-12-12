package web

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestAssistantUpdatesOpenRubric(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hw := grader.Homework{ID: "project", Title: "Project", TotalPoints: 5,
		Questions: []grader.Question{{Title: "Tests and UI", TotalPoints: 5}}}
	student := grader.Student{ID: "001", Name: "Ada"}
	if err := db.Prepare(ctx, hw, []grader.Submission{{Student: student}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveQuestionGrade(ctx, hw, student, grader.Grade{Score: 4, Feedback: "Missing test."}); err != nil {
		t.Fatal(err)
	}

	const criteria = "Deduct one point for missing edge cases."
	var sess *session
	model := chatFixture(func(req agent.ChatRequest) string {
		tools := make(map[string]agent.ChatTool)
		for _, tool := range req.Tools {
			tools[tool.Name] = tool
		}
		get, update := tools["get_homework"], tools["update_homework"]
		if get.Call == nil || update.Call == nil {
			t.Fatal("missing rubric tools")
		}
		result, err := get.Call(ctx, []byte(`{"classId":0,"homeworkId":"project"}`))
		if err != nil {
			t.Fatal(err)
		}
		var input struct {
			ClassID    int64           `json:"classId"`
			HomeworkID string          `json:"homeworkId"`
			Spec       grader.Homework `json:"spec"`
		}
		if err := json.Unmarshal([]byte(result), &input); err != nil {
			t.Fatal(err)
		}
		save := func() error {
			args, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			_, err = update.Call(ctx, args)
			return err
		}
		input.Spec.Questions[0].Answer = criteria
		sess.pending = []queuedGrade{{index: 0}}
		if err := save(); err == nil || !strings.Contains(err.Error(), "finish or cancel grading") {
			t.Fatalf("edit during grading: %v", err)
		}
		sess.pending = nil
		if err := save(); err != nil {
			t.Fatal(err)
		}
		input.Spec.Questions[0].TotalPoints = 1
		if err := save(); err == nil || !strings.Contains(err.Error(), "stored grading data") {
			t.Fatalf("edit invalidating a grade: %v", err)
		}
		return "Saved"
	})
	app := New(ctx, Options{DB: db, Workspace: t.TempDir(), Provider: chatProvider{&fakeProvider{}, model}})
	defer app.Close()
	open := httptest.NewRequest("GET", "/", nil)
	open.SetPathValue("cid", "0")
	open.SetPathValue("hid", hw.ID)
	sess, err = app.session(open)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "http://localhost/api/chat", strings.NewReader(`{"messages":[{"role":"user","text":"Update the rubric"}]}`))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	app.Handler().ServeHTTP(res, req)
	if !strings.Contains(res.Body.String(), `"text":"Saved"`) || sess.hw.Questions[0].Answer != criteria {
		t.Fatalf("chat %s, open rubric %+v", res.Body, sess.hw)
	}
	saved, book, err := db.HomeworkGradebook(ctx, 0, hw.ID)
	if err != nil {
		t.Fatal(err)
	}
	if q := saved.Questions[0]; q.Answer != criteria || q.TotalPoints != 5 {
		t.Fatalf("stored question %+v", q)
	}
	if grade := book.Records[0].Grades[0]; grade.Score != 4 || grade.Feedback != "Missing test." {
		t.Fatalf("stored grade %+v", grade)
	}
}
