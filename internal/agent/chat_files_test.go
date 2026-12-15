package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLocalChatFiles(t *testing.T) {
	dir := t.TempDir()
	parts, err := chatFileInputs(t.Context(), dir, []ChatAttachment{{Name: "Team.csv", Data: []byte("team,id\nA,007")}, {Name: "cover.png", Data: []byte("fixture")}})
	if err != nil || len(parts) != 3 || !strings.Contains(parts[0].Text, "Team.csv") || !strings.Contains(parts[0].Text, "A,007") || parts[2].Type != "localImage" {
		t.Fatalf("chat inputs %+v %v", parts, err)
	}
	prompt, err := claudeFilePrompt([]byte("roster"), parts)
	if err != nil || !json.Valid(prompt) || !strings.Contains(string(prompt), "A,007") || !strings.Contains(string(prompt), "image/png") || strings.Contains(string(prompt), dir) {
		t.Fatalf("Claude prompt %s %v", prompt, err)
	}
	blocks, err := buildACPPromptBlocks("roster", parts, true)
	if err != nil || len(blocks) != 4 || blocks[3].Type != "image" || !strings.Contains(blocks[1].Text, "007") {
		t.Fatalf("ACP blocks %+v %v", blocks, err)
	}
	for _, file := range []ChatAttachment{{Name: "../bad", Data: []byte("x")}, {Name: "empty.csv"}, {Name: "too-big", Data: make([]byte, 4<<20+1)}, {Name: "bad.xlsx", Data: []byte("bad")}} {
		if _, err := chatFileInputs(t.Context(), dir, []ChatAttachment{file}); err == nil {
			t.Errorf("accepted %s", file.Name)
		}
	}
}

func TestChatArchiveIsAvailableByFilename(t *testing.T) {
	parts, err := chatFileInputs(t.Context(), t.TempDir(), []ChatAttachment{
		{Name: "project.zip", Data: []byte{0, 1, 2, 3}},
	})
	if err != nil || len(parts) != 1 || !strings.Contains(parts[0].Text, "project.zip") {
		t.Fatalf("archive reference %+v: %v", parts, err)
	}
}
