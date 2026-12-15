package web

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/gradebookmcp"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestAssistantAddsOneStudentsSubmissionFile(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ada := grader.Student{ID: "001", Name: "Ada Test"}
	bea := grader.Student{ID: "002", Name: "Bea Test"}
	class, err := db.CreateClass(ctx, "Projects", []grader.Student{ada, bea})
	if err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "project", Title: "Project", TotalPoints: 5, Questions: []grader.Question{{Title: "Report", TotalPoints: 5}}}
	if err := db.PrepareBatch(ctx, storage.Batch{Homework: hw, ClassID: class.ID, Submissions: []grader.Submission{{Student: ada}}}); err != nil {
		t.Fatal(err)
	}
	hw, err = db.Homework(ctx, class.ID, hw.ID)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	original := filepath.Join(root, "adatest_001_1_original.txt")
	if err := os.WriteFile(original, []byte("original work"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveQuestionGrade(ctx, hw, ada, grader.Grade{Index: 0, Score: 4, Feedback: "Saved feedback"}, original); err != nil {
		t.Fatal(err)
	}
	file := agent.ChatAttachment{Name: "appendix.txt", Data: []byte("extra evidence")}
	call := func(tool agent.ChatTool, id, name string) (string, error) {
		t.Helper()
		args := fmt.Appendf(nil, `{"classId":%d,"homeworkId":%q,"studentId":%q,"filename":%q}`, class.ID, hw.ID, id, name)
		return tool.Call(ctx, args)
	}
	model := chatFixture(func(req agent.ChatRequest) string {
		index := slices.IndexFunc(req.Tools, func(tool agent.ChatTool) bool { return tool.Name == agent.AddSubmissionFileToolName })
		if index < 0 {
			t.Fatal("Assistant did not receive the submission tool")
		}
		tool := req.Tools[index]
		if len(req.Attachments) == 0 {
			if _, err := call(tool, ada.ID, file.Name); err == nil || !strings.Contains(err.Error(), "attach") {
				t.Fatalf("missing file did not produce attachment guidance: %v", err)
			}
			return "Attach the original file to this message."
		}
		for _, bad := range [][2]string{{"1", file.Name}, {"001", original}} {
			if _, err := call(tool, bad[0], bad[1]); err == nil {
				t.Fatalf("accepted invalid student or filename: %v", bad)
			}
		}
		for _, expected := range []string{`"added":true`, `"added":false`} {
			got, err := call(tool, ada.ID, file.Name)
			if err != nil || !strings.Contains(got, expected) {
				t.Fatalf("tool result %s, error %v, wanted %s", got, err, expected)
			}
		}
		return "Appendix added for Ada."
	})
	app := New(ctx, Options{DB: db, Workspace: root, Provider: chatProvider{&fakeProvider{}, model}})
	defer app.Close()
	app.prefs.SetSource(hw.GradebookID(), original, "")
	send := func(files []agent.ChatAttachment, want string) {
		t.Helper()
		body, err := json.Marshal(map[string]any{
			"messages":    []agent.ExportMessage{{Role: "user", Text: "Add appendix.txt to student 001's Project submission."}},
			"attachments": files,
		})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://localhost/api/chat", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		app.Handler().ServeHTTP(res, req)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), want) {
			t.Fatalf("Assistant response %d %s", res.Code, res.Body.String())
		}
	}
	send(nil, "Attach the original file to this message.")
	send([]agent.ChatAttachment{file}, "Appendix added for Ada.")

	externalFiles := []agent.ChatAttachment{
		{Name: "report.md", Data: []byte("# Report")},
		{Name: "work.py", Data: []byte("print('work')")},
		{Name: "verify.py", Data: []byte("print('verify')")},
	}
	testSubmissionMCP(t, app, db, root, hw, ada.ID, externalFiles)

	check := func(app *Server) {
		t.Helper()
		sess, err := app.homeworkSession(ctx, class.ID, hw.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(sess.queue) != 1 || len(sess.rows) != 2 || sess.queue[0].Student.ID != ada.ID {
			t.Fatalf("unexpected queue or rows: %+v %+v", sess.queue, sess.rows)
		}
		paths := sess.queue[0].Files()
		if len(paths) != len(externalFiles)+2 || paths[0] != original {
			t.Fatalf("submission files: %v", paths)
		}
		expected := map[string][]byte{file.Name: file.Data}
		for _, uploaded := range externalFiles {
			expected[uploaded.Name] = uploaded.Data
		}
		for _, path := range paths[1:] {
			data, err := os.ReadFile(path)
			if want, ok := expected[filepath.Base(path)]; !ok || err != nil || !bytes.Equal(data, want) {
				t.Fatalf("saved attachment %q: %v", path, err)
			}
			delete(expected, filepath.Base(path))
		}

		r := sess.rows[0]
		record := sess.records[r.Record]
		if r.Submission == r.Queue || !slices.Equal(record.SubmissionPaths, []string{original}) ||
			len(record.Grades) != 1 || record.Grades[0].Score != 4 || record.Grades[0].Feedback != "Saved feedback" {
			t.Fatalf("changed graded evidence: %+v %+v", r, record)
		}
		if len(r.ReviewAttempts) != 2 || r.ReviewAttempts[0].Label != "Graded submission" || r.ReviewAttempts[1].Label != "Latest submission" {
			t.Fatalf("row has no way to choose the graded or current files: %+v", r.ReviewAttempts)
		}
	}
	check(app)
	app.Close()
	reopened := New(ctx, Options{DB: db, Workspace: root})
	defer reopened.Close()
	check(reopened)

	// A roster student with no original hand-in can submit a first file.
	first := hw
	first.ID, first.RecordID = "another-project", ""
	if err := db.PrepareBatch(ctx, storage.Batch{Homework: first, ClassID: class.ID}); err != nil {
		t.Fatal(err)
	}
	sess, err := reopened.homeworkSession(ctx, class.ID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, added, err := sess.addSubmissionFile(ctx, bea.ID, file); err != nil || !added {
		t.Fatalf("first upload: %v, %v", added, err)
	}
	if !sess.prepared || len(sess.queue) != 1 || sess.queue[0].Student.ID != bea.ID {
		t.Fatalf("first upload was not ready to grade: %+v", sess.queue)
	}
	if err := db.SaveQuestionGrade(ctx, sess.hw, bea, grader.Grade{Index: 0, Score: 3}, sess.queue[0].Files()...); err != nil {
		t.Fatalf("grade the first upload: %v", err)
	}
}

func testSubmissionMCP(t *testing.T, app *Server, db *storage.Store, root string, hw grader.Homework, studentID string, files []agent.ChatAttachment) {
	t.Helper()
	ctx := t.Context()
	service := gradebookmcp.OpenWithGate(db, root, new(sync.RWMutex), app.AddSubmissionFile)
	defer service.Close()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	if err := service.Apply(gradebookmcp.Settings{Enabled: true, Port: port}); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "submission-test", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: service.URL(), DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil || !slices.ContainsFunc(list.Tools, func(tool *mcp.Tool) bool { return tool.Name == agent.AddSubmissionFileToolName }) {
		t.Fatalf("MCP upload tool missing: %v", err)
	}
	call := func(name, data string, wantError, added bool) {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: agent.AddSubmissionFileToolName, Arguments: map[string]any{
				"classId": hw.ClassID, "homeworkId": hw.ID, "studentId": studentID, "filename": name, "data": data,
			},
		})
		if err != nil || result.IsError != wantError {
			t.Fatalf("MCP upload %q: %+v, %v", name, result, err)
		}
		if !wantError {
			out, ok := result.StructuredContent.(map[string]any)
			if !ok || out["added"] != added || out["studentId"] != studentID || out["filename"] != name {
				t.Fatalf("unexpected upload result: %+v", result.StructuredContent)
			}
		}
	}
	call("invalid.txt", "not base64", true, false)
	call("../invalid.txt", "YQ==", true, false)
	for _, file := range files {
		call(file.Name, base64.StdEncoding.EncodeToString(file.Data), false, true)
	}
	call(files[0].Name, base64.StdEncoding.EncodeToString(files[0].Data), false, false)
}
