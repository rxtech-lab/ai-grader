package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/input"
)

// Snapshot paths from the current instructor message before calling the agent.
// Replayed messages and tool arguments never authorize a host file read.
func chatAttachments(ctx context.Context, messages []agent.ExportMessage, files []agent.ChatAttachment) ([]agent.ChatAttachment, error) {
	if len(messages) == 0 || messages[len(messages)-1].Role != "user" {
		return files, nil
	}
	remaining := agent.MaxChatAttachmentBytes
	for _, file := range files {
		remaining -= len(file.Data)
	}
	seen := map[string]bool{}
	inCode := false
	for line := range strings.SplitSeq(messages[len(messages)-1].Text, "\n") {
		name := strings.TrimSpace(line)
		if strings.HasPrefix(name, "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		path, err := chatAttachmentPath(name)
		if err != nil {
			return nil, err
		}
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		if len(files) >= agent.MaxChatAttachments {
			return nil, errors.New("attach up to 10 files per message")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := readChatFile(path, remaining)
		if err != nil {
			return nil, fmt.Errorf("read local attachment %q: %w", filepath.Base(path), err)
		}
		remaining -= len(data)
		files = append(files, agent.ChatAttachment{Name: filepath.Base(path), Data: data})
	}
	return files, nil
}

var inlineAttachmentExtension = regexp.MustCompile(`\.[a-zA-Z0-9]+[ \t]`)

func chatAttachmentPath(line string) (string, error) {
	name, quoted := line, false
	if len(line) >= 2 && (line[0] == '`' || line[0] == '"') {
		if end := strings.IndexByte(line[1:], line[0]); end >= 0 {
			tail := line[end+2:]
			if tail == "" || tail[0] == ' ' || tail[0] == '\t' {
				name, quoted = line[1:1+end], true
			}
		}
	}
	if !filepath.IsAbs(name) && !strings.HasPrefix(name, "~/") {
		return "", nil
	}
	// Windows UNC shares and device paths are outside the local host.
	volume := filepath.VolumeName(name)
	if strings.HasPrefix(volume, `\\`) || strings.HasPrefix(volume, "//") {
		return "", nil
	}
	path, err := input.ExpandHome(name)
	if err != nil || quoted {
		return path, err
	}

	// Prefer a literal filename, including spaces after a recognized extension.
	for _, match := range inlineAttachmentExtension.FindAllStringIndex(name, -1) {
		candidate := name[:match[1]-1]
		switch strings.ToLower(filepath.Ext(candidate)) {
		case ".pdf", ".png", ".jpeg", ".jpg", ".webp", ".zip":
		default:
			if !input.IsDocument(candidate) && !input.IsText(candidate) && !input.IsTar(candidate) {
				continue
			}
		}
		if _, err := os.Stat(path); err == nil || errors.Is(err, os.ErrPermission) {
			return path, nil
		}
		return input.ExpandHome(candidate)
	}
	return path, nil
}

func readChatFile(path string, remaining int) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("choose a regular file")
	}
	if info.Size() > int64(remaining) {
		return nil, errors.New("attachments must total at most 4 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) {
		return nil, errors.New("the file changed while opening it; try again")
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(remaining)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > remaining {
		return nil, errors.New("attachments must total at most 4 MiB")
	}
	if len(data) == 0 || int64(len(data)) != info.Size() {
		return nil, errors.New("the file is empty or changed while reading; choose it again")
	}
	return data, nil
}
