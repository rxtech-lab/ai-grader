package agent

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

func buildTarGz(t *testing.T, files map[string]struct {
	body []byte
	mode int64
}) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, f := range files {
		hdr := &tar.Header{Name: name, Mode: f.mode, Size: int64(len(f.body))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:])
}

const fakeACPScript = `#!/bin/sh
exec python3 -u -c '
import json, os, sys

for raw in sys.stdin:
    raw = raw.strip()
    if not raw:
        continue
    msg = json.loads(raw)
    mid = msg.get("id")
    method = msg.get("method")
    params = msg.get("params") or {}
    if method == "initialize":
        print(json.dumps({
            "jsonrpc": "2.0",
            "id": mid,
            "result": {
                "protocolVersion": 1,
                "agentCapabilities": {
                    "promptCapabilities": {"image": True},
                    "mcpCapabilities": {"http": True},
                    "auth": {"logout": {}}
                },
                "agentInfo": {"name": "Fake ACP", "version": os.environ.get("FAKE_ACP_VERSION", "1.0.0")},
                "authMethods": [
                    {"id": "demo-api-key", "name": "Demo API Key", "description": "API key auth", "_meta": {"env-var": {"name": "DEMO_ACP_KEY"}}},
                    {"id": "oauth-demo", "name": "Demo OAuth", "description": "OAuth login"}
                ]
            }
        }), flush=True)
    elif method == "authenticate":
        print(json.dumps({"jsonrpc": "2.0", "id": mid, "result": {}}), flush=True)
    elif method == "logout":
        print(json.dumps({"jsonrpc": "2.0", "id": mid, "result": {}}), flush=True)
    elif method == "session/new":
        tools = params.get("mcpServers")
        print(json.dumps({
            "jsonrpc": "2.0",
            "id": mid,
            "result": {
                "sessionId": "sess-1",
                "configOptions": [{
                    "id": "model",
                    "name": "Model",
                    "type": "select",
                    "category": "model",
                    "currentValue": "fake-fast",
                    "options": [
                        {"value": "fake-fast", "name": "Fake Fast"},
                        {"value": "fake-pro", "name": "Fake Pro"}
                    ]
                }]
            }
        }), flush=True)
    elif method == "session/set_config_option":
        print(json.dumps({"jsonrpc": "2.0", "id": mid, "result": {}}), flush=True)
    elif method == "session/prompt":
        text = "\n".join(b.get("text", "") for b in params.get("prompt", []) if b.get("type") == "text")
        print(json.dumps({"jsonrpc": "2.0", "method": "session/update", "params": {
            "sessionId": "sess-1",
            "update": {"sessionUpdate": "agent_thought_chunk", "content": {"type": "text", "text": "Thinking..."}}
        }}), flush=True)
        print(json.dumps({"jsonrpc": "2.0", "method": "session/update", "params": {
            "sessionId": "sess-1",
            "update": {"sessionUpdate": "tool_call", "toolCallId": "tc-1", "title": "Checking gradebook", "status": "running"}
        }}), flush=True)
        print(json.dumps({"jsonrpc": "2.0", "method": "session/update", "params": {
            "sessionId": "sess-1",
            "update": {"sessionUpdate": "tool_call_update", "toolCallId": "tc-1", "status": "completed"}
        }}), flush=True)
        if "Use the appendix" in text:
            assert params["sessionId"] == "sess-1" and awaiting_answer and "Instructor rubric:" not in text
            reply = json.dumps({"unresolved": "", "grades": [{"index": 0, "score": 5, "feedback": "Full credit."}], "feedback": "Full credit."})
        elif "Instructor rubric: clarification fixture" in text:
            awaiting_answer = True
            reply = json.dumps({"unresolved": "Does the appendix count?", "grades": [], "feedback": ""})
        elif "Return ONLY a JSON object of the form" in text:
            reply = "{\"name\":\"CS101 Fall 2026\"}"
        elif "Help an instructor prepare a class roster or grade export" in text:
            fence = chr(96) * 3
            reply = fence + "json\n{\"message\":\"Prepared roster export.\",\"ready\":true,\"plan\":{\"classIds\":[1],\"rosterOnly\":true,\"homeworkIds\":[],\"normalize\":[]}}\n" + fence
        elif "Identify the members" in text:
            assert "Do not grade" in text and "Authors: Ada and Blair" in text
            assert "classRoster" in text and "Superseded" not in text
            print(json.dumps({"jsonrpc": "2.0", "id": "permission", "method": "session/request_permission", "params": {
                "sessionId": "sess-1", "toolCall": {"title": "Inspect local spreadsheet", "kind": "execute"},
                "options": [
                    {"optionId": "always", "kind": "allow_always"},
                    {"optionId": "once", "kind": "allow_once"},
                    {"optionId": "reject", "kind": "reject_once"}
                ]
            }}), flush=True)
            permission = json.loads(sys.stdin.readline())
            assert permission["id"] == "permission" and permission["result"]["outcome"]["optionId"] == "once", permission
            group = ""
            evidence = "Group7.md byline"
            if "Instructor group reference" in text:
                assert len(tools) == 1 and tools[0]["type"] == "http" and "7,0042,Ada" in text
                group, evidence = "Group 7", "teams.csv row 2"
            else:
                assert not tools
            reply = json.dumps({"groupName": group, "unresolved": "", "members": [
                {"student": {"name": "Ada", "studentId": "0042"}, "evidence": evidence},
                {"student": {"name": "Blair", "studentId": ""}, "evidence": "Group7.md byline"}
            ]})
        elif "Instructor rubric:" in text:
            reply = "{\"grades\":[{\"index\":0,\"score\":10,\"feedback\":\"Full credit.\",\"annotations\":[]}],\"feedback\":\"Full credit.\"}"
        else:
            key = os.environ.get("DEMO_ACP_KEY", "none")
            reply = "ACP reply (key=" + key + ")"
        print(json.dumps({"jsonrpc": "2.0", "method": "session/update", "params": {
            "sessionId": "sess-1",
            "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": reply}}
        }}), flush=True)
        print(json.dumps({"jsonrpc": "2.0", "id": mid, "result": {"stopReason": "end_turn"}}), flush=True)
'
`

func TestACPContinuesGradingInSameSession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake ACP client runs on Unix")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-acp")
	if err := os.WriteFile(bin, []byte(fakeACPScript), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req := Request{AskInstructor: func(_ context.Context, issue InstructorQuestion) (string, error) {
		if issue.Unresolved != "Does the appendix count?" {
			t.Fatalf("unexpected question %+v", issue)
		}
		return "Use the appendix", nil
	}}
	text, err := runACPSubmission(ctx, ACPLaunchSpec{Command: bin, Dir: dir}, req, instructions, outputSchema,
		"Instructor rubric: clarification fixture", nil, nil, func(string) {})
	if err != nil || !strings.Contains(text, `"score": 5`) {
		t.Fatalf("unexpected continued result: %q, %v", text, err)
	}
}

func TestACPRegistryInstallAuthUpdateAndRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake ACP client runs on Unix")
	}
	v1Archive, v1SHA := buildTarGz(t, map[string]struct {
		body []byte
		mode int64
	}{
		"fake-acp": {body: []byte(fakeACPScript), mode: 0755},
	})
	v2Archive, v2SHA := buildTarGz(t, map[string]struct {
		body []byte
		mode int64
	}{
		"fake-acp": {body: []byte(fakeACPScript), mode: 0755},
	})

	currentVersion := "1.0.0"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/registry.json":
			archiveURL := srv.URL + "/fake-acp-v1.tar.gz"
			sha := v1SHA
			if currentVersion == "1.2.0" {
				archiveURL = srv.URL + "/fake-acp-v2.tar.gz"
				sha = v2SHA
			}
			reg := ACPRegistry{
				Version: "1.0.0",
				Agents: []ACPRegistryAgent{{
					ID:          "fake-acp",
					Name:        "Fake ACP",
					Version:     currentVersion,
					Description: "Test ACP client",
					Distribution: ACPDistribution{
						Binary: map[string]ACPBinaryTarget{
							acpPlatformKey(): {
								Archive: archiveURL,
								SHA256:  sha,
								Cmd:     "./fake-acp",
							},
						},
					},
				}},
			}
			json.NewEncoder(w).Encode(reg)
		case "/fake-acp-v1.tar.gz":
			w.Write(v1Archive)
		case "/fake-acp-v2.tar.gz":
			w.Write(v2Archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr, err := NewACPManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr.SetRegistryURL(srv.URL + "/registry.json")
	mgr.SetHTTPClient(srv.Client())

	ctx := context.Background()
	snap := mgr.ListClients(ctx, true)
	if len(snap.Clients) < 2 {
		t.Fatalf("expected antigravity + fake-acp, got %d clients", len(snap.Clients))
	}
	if snap.Clients[0].ID != AntigravityClientID || !snap.Clients[0].FirstClass {
		t.Fatalf("expected Google Antigravity first-class at index 0, got %+v", snap.Clients[0])
	}

	// Install fake-acp from mock registry.
	installed, err := mgr.Install(ctx, "fake-acp")
	if err != nil {
		t.Fatalf("install fake-acp: %v", err)
	}
	if !installed.Installed || installed.InstalledVersion != "1.0.0" {
		t.Fatalf("unexpected installed info: %+v", installed)
	}

	// Probe auth methods.
	probed, err := mgr.ProbeAuth(ctx, "fake-acp")
	if err != nil {
		t.Fatalf("probe auth: %v", err)
	}
	if len(probed.AuthMethods) != 2 || probed.AuthMethods[0].Kind != "api_key" || probed.AuthMethods[0].EnvVar != "DEMO_ACP_KEY" {
		t.Fatalf("unexpected auth methods: %+v", probed.AuthMethods)
	}

	// Sign in with API key.
	signedIn, err := mgr.SignIn(ctx, "fake-acp", ACPSignInRequest{MethodID: "demo-api-key", APIKey: "secret-123"})
	if err != nil {
		t.Fatalf("sign in: %v", err)
	}
	if signedIn.Authenticated == nil || !*signedIn.Authenticated {
		t.Fatalf("expected authenticated=true, got %+v", signedIn)
	}

	// Models discovery.
	prov := mgr.Provider("fake-acp")
	models, err := prov.Models(ctx)
	if err != nil {
		t.Fatalf("models: %v", err)
	}
	if len(models) != 2 || models[1].ID != "fake-pro" {
		t.Fatalf("unexpected models: %+v", models)
	}

	// Chat streaming + credential propagation.
	var sawThought, sawTool bool
	reply, err := prov.Chat(ctx, ChatRequest{
		Model:    "fake-pro",
		Messages: []ExportMessage{{Role: "user", Text: "Hello"}},
		Events: func(e Event) error {
			if e.Kind == EventReasoning {
				sawThought = true
			}
			if e.Kind == EventTool && e.ToolStatus == "succeeded" {
				sawTool = true
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if !strings.Contains(reply, "key=secret-123") || !sawThought || !sawTool {
		t.Fatalf("unexpected chat result reply=%q thought=%v tool=%v", reply, sawThought, sawTool)
	}

	// Export planning.
	expReply, err := prov.PlanExport(ctx, ExportRequest{
		Catalog:  export.Catalog{{Class: roster.Summary{ID: 1, Name: "Intro", CourseNumber: "CS101", Term: roster.Fall, Year: 2026}}},
		Messages: []ExportMessage{{Role: "user", Text: "Roster of class 1"}},
	})
	if err != nil {
		t.Fatalf("plan export: %v", err)
	}
	if expReply.Plan == nil || !expReply.Plan.RosterOnly {
		t.Fatalf("unexpected export plan: %+v", expReply)
	}

	// Class name suggestion.
	className, err := prov.SuggestClassName(ctx, ClassNameRequest{Filename: "cs101.csv", ClassHint: "CS101"})
	if err != nil || className != "CS101 Fall 2026" {
		t.Fatalf("suggest class name: %q, err=%v", className, err)
	}

	// Grading turn.
	subFile := filepath.Join(t.TempDir(), "answer.txt")
	if err := os.WriteFile(subFile, []byte("2 + 2 = 4"), 0600); err != nil {
		t.Fatal(err)
	}
	gradeRes, err := prov.Grade(ctx, Request{
		Homework: grader.Homework{
			ID:    "hw1",
			Title: "HW1",
			Questions: []grader.Question{{
				Title:       "Q1",
				Description: "Compute 2 + 2",
				TotalPoints: 10,
			}},
			TotalPoints: 10,
		},
		Submission: grader.Submission{
			Student: grader.Student{ID: "s1", Name: "Alice"},
			Path:    subFile,
		},
	}, nil)
	if err != nil {
		t.Fatalf("grade: %v", err)
	}
	if len(gradeRes.Grades) != 1 || gradeRes.Grades[0].Score != 10 {
		t.Fatalf("unexpected grade result: %+v", gradeRes)
	}

	// Registry update to 1.2.0.
	currentVersion = "1.2.0"
	updated, msg, err := mgr.Update(ctx, "fake-acp")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.InstalledVersion != "1.2.0" || !strings.Contains(msg, "1.2.0") {
		t.Fatalf("unexpected update result: %+v msg=%q", updated, msg)
	}

	// Sign out clears credentials.
	signedOut, err := mgr.SignOut(ctx, "fake-acp")
	if err != nil {
		t.Fatalf("sign out: %v", err)
	}
	if signedOut.Authenticated == nil || *signedOut.Authenticated {
		t.Fatalf("expected signed out, got %+v", signedOut)
	}
	replyAfter, err := prov.Chat(ctx, ChatRequest{Messages: []ExportMessage{{Role: "user", Text: "Hello"}}})
	if err != nil || !strings.Contains(replyAfter, "key=none") {
		t.Fatalf("expected cleared credentials after sign out, got reply=%q err=%v", replyAfter, err)
	}

	// Uninstall removes client.
	if err := mgr.Uninstall(ctx, "fake-acp"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := mgr.ResolveLaunch("fake-acp"); err == nil {
		t.Fatal("expected ResolveLaunch error after uninstall")
	}
}

func TestACPFailedToolReportsTextFromUpdates(t *testing.T) {
	var events []Event
	conn := acpConn{activeTool: map[string]acpActivityTool{}, events: func(event Event) error {
		events = append(events, event)
		return nil
	}}
	for _, update := range []string{
		`{"sessionUpdate":"tool_call","toolCallId":"x","title":"Reading repository","status":"in_progress"}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"x","content":[{"type":"content","content":{"type":"text","text":"GitHub returned 403 Forbidden"}}]}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"x","status":"failed"}`,
	} {
		if err := conn.handleUpdate([]byte(`{"update":` + update + `}`)); err != nil {
			t.Fatal(err)
		}
	}
	if len(events) != 3 || events[1].ToolStatus != "running" || events[1].ToolError != "" ||
		events[2].ToolStatus != "failed" || events[2].ItemID != "x" ||
		events[2].ToolError != "GitHub returned 403 Forbidden" {
		t.Fatalf("tool events %+v", events)
	}
}

func TestVersionAndPathHelpers(t *testing.T) {
	if !isNewerVersion("1.0.0", "1.2.0") {
		t.Fatal("expected 1.2.0 > 1.0.0")
	}
	if isNewerVersion("2.0.0", "1.9.9") {
		t.Fatal("expected 1.9.9 not newer than 2.0.0")
	}
	if got := detectCLIInstallMethod("/opt/homebrew/Cellar/codex/0.1.0/bin/codex"); got != "homebrew" {
		t.Fatalf("expected homebrew, got %q", got)
	}
	if got := detectCLIInstallMethod("/usr/local/lib/node_modules/@openai/codex/bin/codex"); got != "npm" {
		t.Fatalf("expected npm, got %q", got)
	}
	if got := extractJSONObject("```json\n{\"a\":1}\n```"); got != `{"a":1}` {
		t.Fatalf("unexpected extracted json: %q", got)
	}
	if id, ok := ParseACPAgent("acp:antigravity"); !ok || id != "antigravity" {
		t.Fatalf("unexpected ParseACPAgent: %q %v", id, ok)
	}
}
