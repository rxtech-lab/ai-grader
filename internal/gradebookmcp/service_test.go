package gradebookmcp

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestMCPGradebookOverHTTP(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workspace := t.TempDir()
	service := Open(db, workspace)
	defer service.Close()
	if service.URL() != "" || service.Settings().Port != DefaultPort {
		t.Fatal("the server must start disabled with the default port")
	}
	listener := loopbackListener(t)
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	if err := service.Apply(Settings{Enabled: true, Port: port}); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "gradebook-test", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: service.URL(), DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 15 {
		t.Fatalf("tools = %#v, err = %v", tools, err)
	}
	call := func(name string, args map[string]any, wantError bool) *mcp.CallToolResult {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || result.IsError != wantError {
			t.Fatalf("%s: result = %#v, err = %v", name, result, err)
		}
		return result
	}
	createClass := func(term string) int64 {
		t.Helper()
		result := call("create_class", map[string]any{"name": "Algorithms", "courseNumber": "CS101", "term": term, "year": 2026}, false)
		var c classInfo
		decodeOutput(t, result.StructuredContent, &c)
		if c.ID <= 0 {
			t.Fatalf("expected saved class, got %#v", c)
		}
		return c.ID
	}
	fall, spring := createClass("Fall"), createClass("Spring")
	student := grader.Student{ID: "0017", Name: "Sample Student"}
	call("import_class_roster", map[string]any{"classId": fall, "students": []grader.Student{student}}, false)
	call("update_class", map[string]any{"classId": fall, "name": "Updated", "courseNumber": "CS101", "term": "Fall", "year": 2026}, false)
	call("get_class", map[string]any{"classId": fall}, false)
	call("list_classes", map[string]any{}, false)
	spec := grader.Homework{ID: "hw1", Title: "Homework 1", TotalPoints: 100, Questions: []grader.Question{{Title: "First question", TotalPoints: 10,
		Questions: []grader.Question{{Title: "Part (a)", TotalPoints: 10}},
	}}}
	for _, class := range []int64{fall, spring, 0} {
		call("create_homework", map[string]any{"classId": class, "spec": spec}, false)
	}
	call("create_homework", map[string]any{"classId": fall, "spec": spec}, true)
	key := map[string]any{"classId": fall, "homeworkId": "hw1"}
	call("get_homework", key, false)
	call("rename_homework", map[string]any{"classId": fall, "homeworkId": "hw1", "name": "Renamed homework"}, false)
	stored, err := db.Homework(ctx, fall, spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	deducted := 2.0
	second := grader.Student{ID: "0021", Name: "Second Student"}
	if err := db.Prepare(ctx, stored, []grader.Submission{{Student: student}, {Student: second}}); err != nil {
		t.Fatal(err)
	}
	for _, person := range []grader.Student{student, second} {
		grade := grader.Grade{Score: 8, Feedback: "Explain the recurrence.", Annotations: grader.PDFAnnotations{{File: "submission.pdf", Page: 1, Part: "(a)", Quote: "important phrase", Note: "Missing explanation", Deducted: &deducted}}}
		if err := db.Save(ctx, stored, person, grader.Result{Grades: []grader.Grade{grade}, Feedback: "Good start."}); err != nil {
			t.Fatal(err)
		}
	}
	result := call("get_homework_grades", map[string]any{"classId": fall, "homeworkId": "hw1", "studentId": "0017"}, false)
	var grades gradesOutput
	decodeOutput(t, result.StructuredContent, &grades)
	if grades.Homework.Title != "Renamed homework" || len(grades.Grades) != 1 {
		t.Fatalf("unexpected filtered gradebook: %#v", grades)
	}
	entry := grades.Grades[0]
	if entry.Score == nil || *entry.Score != 80 || !entry.Complete || entry.Feedback != "Good start." || len(entry.Questions) != 1 {
		t.Fatalf("unexpected grade: %#v", entry)
	}
	question := entry.Questions[0]
	if question.Number != 1 || question.Possible != 10 || question.Feedback != "Explain the recurrence." ||
		len(question.Annotations) != 1 || question.Annotations[0].Comment != "Missing explanation" {
		t.Fatalf("comments were lost: %#v", question)
	}
	result = call("get_homework_grades", map[string]any{"classId": fall, "homeworkId": "hw1", "limit": 1}, false)
	decodeOutput(t, result.StructuredContent, &grades)
	if len(grades.Grades) != 1 || grades.NextOffset == nil || *grades.NextOffset != 1 {
		t.Fatalf("expected one result and a next offset: %#v", grades)
	}
	for _, class := range []int64{spring, 0} {
		result := call("get_homework_grades", map[string]any{"classId": class, "homeworkId": "hw1"}, false)
		decodeOutput(t, result.StructuredContent, &grades)
		if len(grades.Grades) != 0 || grades.Homework.ClassID != class {
			t.Fatalf("grades leaked across classes: %#v", grades)
		}
	}
	spec.Questions[0].Answer = "Use the master theorem."
	call("update_homework", map[string]any{"classId": fall, "homeworkId": "hw1", "spec": spec}, false)
	spec.Questions[0].Title = "Changed question"
	call("update_homework", map[string]any{"classId": fall, "homeworkId": "hw1", "spec": spec}, true)
	call("get_homework_grades", map[string]any{"homeworkId": "hw1"}, true)
	confirmDelete := func(tool string, target map[string]any, stillAvailable func()) {
		t.Helper()
		var preview deleteResult
		decodeOutput(t, call(tool, target, false).StructuredContent, &preview)
		if preview.Deleted || preview.Confirmation == "" {
			t.Fatalf("first call should request confirmation: %+v", preview)
		}
		stillAvailable()
		target["confirmation"] = preview.Confirmation
		var deleted deleteResult
		decodeOutput(t, call(tool, target, false).StructuredContent, &deleted)
		if !deleted.Deleted {
			t.Fatalf("item was not recycled: %+v", deleted)
		}
		delete(target, "confirmation")
	}
	classTarget := map[string]any{"classId": fall}
	confirmDelete("delete_class", classTarget, func() { call("get_homework_grades", key, false) })
	call("get_homework_grades", key, true)
	call("list_recycle_bin", map[string]any{}, false)
	call("restore_recycled_item", map[string]any{"kind": "class", "id": strconv.FormatInt(fall, 10)}, false)
	confirmDelete("delete_homework", key, func() { call("get_homework_grades", key, false) })
	call("get_homework_grades", key, true)
	call("restore_recycled_item", map[string]any{"kind": "homework", "id": stored.GradebookID()}, false)
	call("get_homework_grades", key, false)
	call("list_homeworks", map[string]any{}, false)

	occupied := loopbackListener(t)
	defer occupied.Close()
	if err := service.Apply(Settings{Enabled: true, Port: occupied.Addr().(*net.TCPAddr).Port}); err == nil {
		t.Fatal("changing to an occupied port should fail")
	}
	call("list_classes", map[string]any{}, false)
	request, err := http.NewRequestWithContext(ctx, "POST", service.URL(), strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", "https://external.example")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin request status = %v", response.Status)
	}
	free := loopbackListener(t)
	newPort := free.Addr().(*net.TCPAddr).Port
	free.Close()
	oldURL := service.URL()
	if err := service.Apply(Settings{Enabled: true, Port: newPort}); err != nil {
		t.Fatal(err)
	}
	if response, err := http.Get(oldURL); err == nil {
		response.Body.Close()
		t.Fatal("old port still responded after changing ports")
	}
	reconnected, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: service.URL(), DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	reconnected.Close()
	service.Close()
	reopened := Open(db, workspace)
	defer reopened.Close()
	if reopened.StartupError() != nil || reopened.URL() == "" || reopened.Settings().Port != newPort {
		t.Fatalf("saved listener did not restart: %v", reopened.StartupError())
	}
	if err := reopened.Apply(Settings{Port: newPort}); err != nil || reopened.URL() != "" {
		t.Fatalf("listener did not disable: %v", err)
	}
}

func decodeOutput(t *testing.T, data any, target any) {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}

func loopbackListener(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return listener
}
