package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/roster"
)

func TestClaudeReportsEachToolCallOnce(t *testing.T) {
	input := strings.NewReader(`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"tool_use","name":"mcp__gradebook__get_homework","id":"call-a"}}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"mcp__gradebook__get_homework","id":"call-a"},{"type":"tool_use","name":"mcp__gradebook__get_homework","id":"call-b"}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"call-b","is_error":true},{"type":"tool_result","tool_use_id":"call-a"}]}}
{"type":"result","result":"Done"}`)
	var events []Event
	reply, err := readClaudeReply(input, func(e Event) error {
		events = append(events, e)
		return nil
	})
	if err != nil || reply != "Done" {
		t.Fatalf("Claude reply = %q, %v", reply, err)
	}
	want := []Event{
		{Kind: EventTool, ItemID: "call-a", Text: "Using get homework", ToolStatus: "running"},
		{Kind: EventTool, ItemID: "call-b", Text: "Using get homework", ToolStatus: "running"},
		{Kind: EventTool, ItemID: "call-b", Text: "Using get homework", ToolStatus: "failed"},
		{Kind: EventTool, ItemID: "call-a", Text: "Using get homework", ToolStatus: "succeeded"},
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("tool events = %+v, want %+v", events, want)
	}
}

// The CLI fixture records arguments and stdin so that a valid reply alone
// cannot hide a missing model override or gradebook tools attached to an export.
func TestClaudeChatAndExportSelection(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	script := `#!/bin/sh
set -eu
printf '%s\0' "$@" > "$GRADER_TEST_DIR/args"
cat > "$GRADER_TEST_DIR/input"
printf '%s\n' "$GRADER_TEST_REPLY"
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRADER_TEST_DIR", dir)
	read := func(file string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	cli := Claude{Binary: bin}
	t.Setenv("GRADER_TEST_REPLY", `{"type":"control_response","response":{"request_id":"models","subtype":"success","response":{"models":[{"value":"default","displayName":"Default"},{"value":"opus","displayName":"Opus"}]}}}`)
	models, err := cli.Models(t.Context())
	if err != nil || !reflect.DeepEqual(models, []Model{{"opus", "Opus"}}) || !strings.Contains(read("input"), `"subtype":"initialize"`) {
		t.Fatalf("Claude model catalog = %v, %v", models, err)
	}

	t.Setenv("GRADER_TEST_REPLY", `{"type":"result","result":"Hello"}`)
	messages := []ExportMessage{{Role: "user", Text: "Hello"}}
	for _, model := range []string{"opus", ""} {
		reply, err := cli.Chat(t.Context(), ChatRequest{Model: model, Context: "classId 7", Messages: messages})
		args := read("args")
		if err != nil || reply != "Hello" || !strings.Contains(read("input"), "classId 7") ||
			strings.Contains(args, "--model\x00") != (model != "") || model != "" && !strings.Contains(args, "--model\x00"+model+"\x00") {
			t.Fatalf("Claude chat model %q: %q, %v, args %q", model, reply, err, args)
		}
	}

	_, err = cli.Chat(t.Context(), ChatRequest{Messages: messages, Attachments: []ChatAttachment{{Name: "team.csv", Data: []byte("team,id\n7,0042")}}})
	if err != nil || !strings.Contains(read("args"), "--input-format\x00stream-json") || !strings.Contains(read("input"), "7,0042") {
		t.Fatalf("Claude attachment: %v, input %q", err, read("input"))
	}

	t.Setenv("GRADER_TEST_REPLY", `{"type":"result","result":"Draft ready","structured_output":{"message":"Roster","ready":true,"plan":{"classIds":[7],"rosterOnly":true,"homeworkIds":[],"normalize":[]}}}`)
	catalog := export.Catalog{{Class: roster.Summary{ID: 7, Name: "Algebra"}}}
	req := ExportRequest{Model: "sonnet", Catalog: catalog, Draft: export.Plan{Sheet: export.Sheet{ClassIDs: []int64{7}}}, Messages: messages}
	reply, err := cli.PlanExport(t.Context(), req)
	args := read("args")
	if err != nil || reply.Message != "Roster" || reply.Plan == nil || !reply.Plan.RosterOnly {
		t.Fatalf("Claude export = %+v, %v", reply, err)
	}
	for _, flag := range []string{"--model\x00sonnet", "--json-schema\x00" + exportPlanSchema, "--tools\x00", "--strict-mcp-config"} {
		if !strings.Contains(args, flag+"\x00") {
			t.Fatalf("missing export argument %q", flag)
		}
	}
	if strings.Contains(args, "--mcp-config\x00") || !strings.Contains(read("input"), "Algebra") {
		t.Fatal("export should use the catalog supplied on stdin without gradebook MCP tools")
	}
	req.Catalog = nil
	if _, err := cli.PlanExport(t.Context(), req); err == nil {
		t.Fatal("accepted a plan for a class outside the catalog")
	}
}
