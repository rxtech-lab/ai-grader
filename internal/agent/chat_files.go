package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"

	handin "github.com/sirily11/ai-grader/internal/input"
)

const (
	// MaxChatAttachments is the maximum number of file snapshots per turn.
	MaxChatAttachments = 10
	// MaxChatAttachmentBytes bounds the combined size of those snapshots.
	MaxChatAttachmentBytes = 4 << 20
)

// ChatAttachment is a snapshot selected by the instructor for this turn.
// The filename is only a label, never a path to open.
type ChatAttachment struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

func chatFileInputs(ctx context.Context, dir string, files []ChatAttachment) ([]input, error) {
	if len(files) > MaxChatAttachments {
		return nil, errors.New("attach up to 10 files per message")
	}
	a := attachments{ctx: ctx, dir: dir, label: "Instructor attachment", bytesLeft: MaxChatAttachmentBytes, textLeft: maxTextBytes, pagesLeft: maxPages}
	for _, file := range files {
		if strings.TrimSpace(file.Name) == "" || strings.ContainsAny(file.Name, `/\`) || strings.ContainsFunc(file.Name, unicode.IsControl) {
			return nil, errors.New("invalid attachment filename")
		}
		if len(file.Data) > a.bytesLeft {
			return nil, errors.New("attachments must total at most 4 MiB")
		}
		if len(file.Data) > 0 && (strings.HasSuffix(strings.ToLower(file.Name), ".zip") || handin.IsTar(file.Name)) {
			a.bytesLeft -= len(file.Data)
			a.addText(file.Name, "", "Archive available to attach to a submission. Its contents were not read.", false)
			continue
		}
		start := len(a.parts)
		if err := a.add(file.Name, bytes.NewReader(file.Data)); err != nil {
			return nil, fmt.Errorf("read attachment %q: %w", file.Name, err)
		}
		if len(a.parts) == start {
			return nil, fmt.Errorf("attachment %q is empty or unreadable; choose text, a document, a PDF or an image", file.Name)
		}
	}
	return a.parts, nil
}

// Claude Code accepts mixed text and image content via its stream-json input.
func claudeFilePrompt(prompt []byte, parts []input) ([]byte, error) {
	content := []any{map[string]string{"type": "text", "text": string(prompt)}}
	for _, part := range parts {
		if part.Type == "text" {
			content = append(content, map[string]string{"type": "text", "text": part.Text})
			continue
		}
		data, err := os.ReadFile(part.Path)
		if err != nil {
			return nil, err
		}
		content = append(content, map[string]any{"type": "image", "source": map[string]string{"type": "base64", "media_type": imageMimeType(part.Path), "data": base64.StdEncoding.EncodeToString(data)}})
	}
	data, err := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
	return append(data, '\n'), err
}
