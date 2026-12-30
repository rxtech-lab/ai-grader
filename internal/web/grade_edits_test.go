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

func TestAssistantQuestionAndAdjustmentEdits(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hw := grader.Homework{ID: "lab", Title: "Lab", TotalPoints: 100, Questions: []grader.Question{{Title: "Analysis", TotalPoints: 10}}}
	subs := []grader.Submission{{Student: grader.Student{ID: "001", Name: "Ada"}}, {Student: grader.Student{ID: "002", Name: "Bo"}}}
	if err = db.Prepare(ctx, hw, subs); err != nil {
		t.Fatal(err)
	}
	for _, sub := range subs {
		if err = db.SaveQuestionGrade(ctx, hw, sub.Student, grader.Grade{Score: 8, Feedback: "Original", Annotations: grader.PDFAnnotations{{Page: 1, Note: "Note"}}}); err != nil {
			t.Fatal(err)
		}
	}
	var sess *session
	model := chatFixture(func(req agent.ChatRequest) string {
		tools := map[string]agent.ChatTool{}
		for _, tool := range req.Tools {
			tools[tool.Name] = tool
		}
		call := func(name, fields string, ok bool) string {
			t.Helper()
			if tools[name].Call == nil {
				t.Fatalf("tool missing: %s", name)
			}
			result, err := tools[name].Call(ctx, []byte(`{"classId":0,"homeworkId":"lab",`+fields+`}`))
			if (err == nil) != ok {
				t.Fatalf("%s %s: %s, %v", name, fields, result, err)
			}
			return result
		}
		const question = `"studentId":"001","questionNumber":1,"score":10`
		const batch = `"studentIds":["001","002"],"points":-2.5,"reason":"Late"`
		sess.pending = []queuedGrade{{index: 0}}
		call("update_question_grade", question, false)
		call("set_grade_adjustment", batch, false)
		sess.pending = nil
		call("update_question_grade", `"studentId":"001","questionNumber":1`, false)
		call("update_question_grade", `"studentId":"001","questionNumber":1,"score":11`, false)
		call("update_question_grade", question, true)
		call("set_grade_adjustment", batch, true)
		call("set_grade_adjustment", batch, true)
		call("set_grade_adjustment", `"studentIds":["001","999"],"points":5`, false)
		call("set_grade_adjustment", `"studentIds":["001"]`, false)
		result := call("get_homework_grades", `"studentId":"001"`, true)
		var read struct {
			Grades []struct{ Score, Adjustment float64 }
		}
		if err := json.Unmarshal([]byte(result), &read); err != nil || len(read.Grades) != 1 || read.Grades[0].Score != 97.5 || read.Grades[0].Adjustment != -2.5 {
			t.Fatalf("readback: %s %v", result, err)
		}
		return "Updated"
	})
	app := New(ctx, Options{DB: db, Workspace: t.TempDir(), Provider: chatProvider{&fakeProvider{}, model}})
	defer app.Close()
	sess, err = app.homeworkSession(ctx, 0, hw.ID)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "http://localhost/api/chat", strings.NewReader(`{"messages":[{"role":"user","text":"Update grades"}]}`))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	app.Handler().ServeHTTP(res, req)
	if !strings.Contains(res.Body.String(), `"text":"Updated"`) {
		t.Fatal(res.Body.String())
	}
	rows := recordsOf(hw, sess.records)
	if len(rows) != 2 || rows[0].Final != 97.5 || rows[1].Final != 77.5 || !rows[0].Complete || rows[0].AdjustmentReason != "Late" {
		t.Fatalf("open grades: %+v", rows)
	}
	g := rows[0].Grades[0]
	if g.Score != 10 || g.Feedback != "Original" || len(g.Annotations) != 1 || g.Annotations[0].Note != "Note" {
		t.Fatalf("changed question metadata: %+v", g)
	}
}
