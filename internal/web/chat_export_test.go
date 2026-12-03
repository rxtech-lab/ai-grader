package web

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestAssistantShowsMarksTable(t *testing.T) {
	ctx := t.Context()
	db, err := storage.Open(ctx, ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	class, err := db.CreateClass(ctx, "Spring", []grader.Student{{ID: "01", Name: "Ada"}, {ID: "02", Name: "Bo"}})
	if err != nil {
		t.Fatal(err)
	}
	plan := export.Plan{ClassIDs: []int64{class.ID}, RosterOnly: true, Filters: []export.Condition{{Field: "name", Op: "eq", Value: "Ada"}}}
	args, err := json.Marshal(marksTable{Title: "Ada only", Plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	model := chatFixture(func(req agent.ChatRequest) string {
		for _, tool := range req.Tools {
			if tool.Name == agent.MarksToolName {
				if _, err := tool.Call(ctx, args); err != nil {
					t.Error(err)
				}
				return "Ready"
			}
		}
		t.Error("missing export tool")
		return ""
	})
	app := New(ctx, Options{DB: db, Workspace: t.TempDir(), Provider: chatProvider{&fakeProvider{}, model}})
	defer app.Close()
	post := func(path string, input any) *bytes.Buffer {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://localhost"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		app.Handler().ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
		return res.Body
	}
	stream := json.NewDecoder(post("/api/chat", map[string]any{"nativeExports": true, "messages": []agent.ExportMessage{{Role: "user", Text: "Export Ada"}}}))
	var event struct{ Type, Text string }
	if err := stream.Decode(&event); err != nil || event.Type != "marks" {
		t.Fatalf("marks event: %+v %v", event, err)
	}
	var table struct {
		Title string
		Plan  json.RawMessage
	}
	if err := json.Unmarshal([]byte(event.Text), &table); err != nil || table.Title != "Ada only" {
		t.Fatalf("marks table: %+v %v", table, err)
	}
	var preview struct {
		Files  map[string][]byte
		Report reportDTO
	}
	if err := json.NewDecoder(post("/api/export/preview", map[string]any{"plan": table.Plan})).Decode(&preview); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(preview.Files["csv"])).ReadAll()
	if err != nil || len(rows) != 2 || len(preview.Report.Rows) != 1 || rows[1][7] != preview.Report.Rows[0].Student.Name {
		t.Fatalf("rows=%v report=%+v error=%v", rows, preview.Report, err)
	}
	if len(preview.Files["xlsx"]) == 0 {
		t.Fatal("missing workbook")
	}
}

func TestSummarizeMarks(t *testing.T) {
	score := func(v float64) *float64 { return &v }
	got := summarize(export.Report{Rows: []export.Row{
		{Score: score(30), Max: 30}, {Score: score(5), Max: 10}, {Score: nil, Max: 10},
	}})
	if got.Rows != 3 || got.Scored != 2 || got.FullMarks != 1 || *got.AveragePercent != 75 || *got.LowestPercent != 50 || *got.HighestPercent != 100 {
		t.Fatalf("summary: %+v", got)
	}
	if empty := summarize(export.Report{}); empty.AveragePercent != nil {
		t.Fatalf("empty summary: %+v", empty)
	}
}
