package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/storage"
	"github.com/xuri/excelize/v2"
)

func TestAssistantReadsPastedWorkbookPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Final project teams.xlsx")
	workbook := excelize.NewFile()
	defer workbook.Close()
	if err := workbook.SetCellStr("Sheet1", "A1", "0042"); err != nil {
		t.Fatal(err)
	}
	if err := workbook.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(t.Context(), ":memory:", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	calls := 0
	chatter := chatFixture(func(req agent.ChatRequest) string {
		calls++
		if len(req.Attachments) != 2 || req.Attachments[0].Name != "notes.txt" || req.Attachments[1].Name != filepath.Base(path) {
			t.Fatalf("unexpected attachments: %v", len(req.Attachments))
		}
		file := req.Attachments[1]
		text, err := input.DocumentText(t.Context(), file.Name, file.Data)
		if err != nil || !strings.Contains(text, "A1: 0042") {
			t.Fatalf("workbook text %q, error %v", text, err)
		}
		return "I found the workbook."
	})
	app := New(t.Context(), Options{DB: db, Workspace: dir, Provider: chatProvider{&fakeProvider{}, chatter}})
	defer app.Close()
	post := func(role, message string) *httptest.ResponseRecorder {
		t.Helper()
		oldPath := filepath.Join(dir, "past turn.xlsx")
		body, err := json.Marshal(map[string]any{
			"messages":    []agent.ExportMessage{{Role: "user", Text: oldPath}, {Role: role, Text: message}},
			"attachments": []agent.ChatAttachment{{Name: "notes.txt", Data: []byte("Group names")}},
		})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://localhost/api/chat", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		app.Handler().ServeHTTP(out, req)
		return out
	}
	// Ignore replayed paths, fenced examples, and repeated references to the same file.
	out := post("user", path+"\r\n\""+path+"\"\r\n\r\nRead the group IDs.\n```\n"+filepath.Join(dir, "example.xlsx")+"\n```")
	if out.Code != http.StatusOK || !strings.Contains(out.Body.String(), `"type":"done"`) || calls != 1 {
		t.Fatalf("status %d, body %s, agent calls %d", out.Code, out.Body, calls)
	}
	for i, message := range []string{
		path + " check the group info and use the workbook to create a group",
		"\"" + path + "\"\tRead the group IDs.",
	} {
		out = post("user", message)
		if out.Code != http.StatusOK || !strings.Contains(out.Body.String(), `"type":"done"`) || calls != i+2 {
			t.Fatalf("status %d, body %s, agent calls %d", out.Code, out.Body, calls)
		}
	}
	out = post("user", filepath.Join(dir, "missing workbook.xlsx")+" read the group IDs")
	if out.Code != http.StatusBadRequest || !strings.Contains(out.Body.String(), `missing workbook.xlsx\"`) || calls != 3 {
		t.Fatalf("status %d, body %s, agent calls %d", out.Code, out.Body, calls)
	}
}

func TestPastedChatPathsRespectAttachmentScopeAndLimits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.txt")
	if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, role, message, wantErr string
		attachments                  []agent.ChatAttachment
	}{
		{name: "assistant", role: "assistant", message: path},
		{name: "directory", role: "user", message: dir, wantErr: "regular file"},
		{name: "combined size", role: "user", message: path, wantErr: "4 MiB", attachments: []agent.ChatAttachment{
			{Name: "large.txt", Data: make([]byte, agent.MaxChatAttachmentBytes)},
		}},
		{name: "combined count", role: "user", message: path, wantErr: "10 files", attachments: make([]agent.ChatAttachment, agent.MaxChatAttachments)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, err := chatAttachments(t.Context(), []agent.ExportMessage{{Role: tc.role, Text: tc.message}}, tc.attachments)
			if tc.wantErr == "" {
				if err != nil || len(files) != len(tc.attachments) {
					t.Fatalf("attachments = %d, err = %v", len(files), err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestPastedChatPathPrefersExistingFullFilename(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.txt with spaces")
	if err := os.WriteFile(path, []byte("literal filename"), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := chatAttachments(t.Context(), []agent.ExportMessage{{Role: "user", Text: path}}, nil)
	if err != nil || len(files) != 1 || files[0].Name != filepath.Base(path) {
		t.Fatalf("attachments = %v, err = %v", files, err)
	}
}
