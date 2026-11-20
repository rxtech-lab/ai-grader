package agent

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirily11/ai-grader/internal/grader"
)

// A stdio peer exercises process lifecycle, wire framing, early notifications,
// tool requests, turn scoping, and structured output without model credentials.
const fixture = `#!/bin/sh
set -eu
read_line() { IFS= read -r line; }
require() { case "$line" in *"$1"*) ;; *) echo "unexpected wire message (expected $1)" >&2; exit 1;; esac; }
read_line; require '"method":"initialize"'
echo '{"id":1,"result":{}}'
read_line; require '"method":"initialized"'
if [ "$CASE" = list ]; then
  read_line; require '"method":"model/list"'
  echo '{"id":2,"result":{"data":[{"model":"first","displayName":"First"},{"model":"hidden","hidden":true}],"nextCursor":"page2"}}'
  read_line; require '"cursor":"page2"'
  echo '{"id":3,"result":{"data":[{"model":"second","displayName":"Second"}],"nextCursor":null}}'
  exit
fi
read_line; require '"method":"config/read"'
echo '{"id":2,"result":{"config":{"mcp_servers":{"user-server":{"command":"external","tool_timeout_sec":"","enabled":true}}}}}'
read_line; require '"method":"thread/start"'; require '"sandbox":"read-only"'; require '"mcp_servers":{"user-server":{"enabled":false}}'; require '"ephemeral":true'; require '"model":"fixture-model"'
echo '{"id":3,"result":{"thread":{"id":"th"},"model":"fixture-model"}}'
read_line; require '"method":"turn/start"'; require '"outputSchema"'; require 'SUBMITTED ANSWER'
echo '{"method":"item/completed","params":{"threadId":"th","turnId":"tu","item":{"type":"agentMessage","phase":"commentary","text":"working"}}}'
echo '{"id":4,"result":{"turn":{"id":"tu"}}}'
if [ "$CASE" = wait ]; then
  echo '{"method":"item/completed","params":{"threadId":"th","turnId":"tu","item":{"type":"agentMessage","phase":"commentary","text":"cancel now"}}}'
  read_line
  exit
fi
if [ "$CASE" = failed ]; then
  echo '{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"tu","status":"failed","error":{"message":"authentication required"}}}}'
  exit
fi
echo '{"id":"ask1","method":"item/tool/call","params":{"threadId":"th","turnId":"tu","tool":"other-tool","arguments":{}}}'
read_line; require '"id":"ask1"'; require '"success":false'
echo '{"method":"thread/tokenUsage/updated","params":{"threadId":"th","turnId":"tu","tokenUsage":{"total":{"inputTokens":20,"outputTokens":4,"cachedInputTokens":3,"cacheWriteInputTokens":2}}}}'
echo '{"method":"item/completed","params":{"threadId":"th","turnId":"tu","item":{"type":"agentMessage","phase":"final_answer","text":"{\"feedback\":\"Overall\",\"grades\":[{\"index\":0,\"score\":4,\"feedback\":\"Good\"}]}"}}}'
echo '{"method":"item/completed","params":{"threadId":"th","turnId":"other","item":{"type":"agentMessage","text":"bogus"}}}'
echo '{"method":"turn/completed","params":{"threadId":"other","turn":{"id":"tu","status":"failed"}}}'
echo '{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"tu","status":"completed","items":[]}}}'
`

func TestCodexGrade(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-codex")
	path := filepath.Join(dir, "Name_Student.txt")
	if err := os.WriteFile(bin, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("SUBMITTED ANSWER"), 0600); err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "hw", Title: "Homework", Questions: []grader.Question{{Title: "Q", TotalPoints: 5}}, TotalPoints: 5}
	for _, scenario := range []string{"success", "failed", "wait"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("CASE", scenario)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var updates []string
			req := Request{Homework: hw, Submission: grader.Submission{Path: path}, Model: "fixture-model"}
			result, err := (Codex{Binary: bin}).Grade(ctx, req, func(msg string) {
				updates = append(updates, msg)
				if msg == "cancel now" {
					cancel()
				}
			})
			switch scenario {
			case "failed":
				if err == nil || !strings.Contains(err.Error(), "authentication required") || len(result.Grades) > 0 {
					t.Fatalf("got %+v, %v", result, err)
				}
			case "wait":
				if !errors.Is(err, context.Canceled) || len(result.Grades) > 0 {
					t.Fatalf("got %+v, %v", result, err)
				}
			case "success":
				if err != nil {
					t.Fatal(err)
				}
				want := grader.Usage{Model: "fixture-model", InputTokens: 20, OutputTokens: 4, CacheReadTokens: 3, CacheCreationTokens: 2}
				if result.Feedback != "Overall" || len(result.Grades) != 1 || result.Grades[0].Score != 4 || result.Usage != want || updates[len(updates)-1] != "working" {
					t.Fatalf("got %+v, %q", result, updates)
				}
			}
		})
	}
}

func TestRejectUnusableReport(t *testing.T) {
	hw := grader.Homework{Questions: []grader.Question{{Title: "One", TotalPoints: 1}}}
	for _, text := range []string{"", `{}`, `{"feedback":"OK","grades":[]}`,
		`{"feedback":"OK","grades":[{"index":0,"feedback":"OK"}]}`,
		`{"feedback":"OK","grades":[{"score":0,"feedback":"OK"}]}`,
		`{"feedback":"OK","grades":[{"index":0,"score":2,"feedback":"OK"}]}`} {
		if _, err := parseResult(text, grader.Usage{}, hw); err == nil {
			t.Errorf("accepted %s", text)
		}
	}
}

func TestCodexModelCatalog(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(bin, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CASE", "list")
	models, err := (Codex{Binary: bin}).Models(context.Background())
	if err != nil || len(models) != 2 || models[0] != (Model{"first", "First"}) || models[1] != (Model{"second", "Second"}) {
		t.Fatalf("catalog %v, %v", models, err)
	}
}

func TestZipMemberNamesCannotCreateFiles(t *testing.T) {
	dir := t.TempDir()
	inputDir := filepath.Join(dir, "render")
	if err := os.Mkdir(inputDir, 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "submission.zip")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, err := z.Create("../escaped.py")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write([]byte("print(42)")); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	parts, err := submissionInputs(context.Background(), name, inputDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 || !strings.Contains(parts[0].Text, "print(42)") {
		t.Fatalf("parts %+v", parts)
	}
	if _, err = os.Stat(filepath.Join(dir, "escaped.py")); !os.IsNotExist(err) {
		t.Fatalf("archive escaped: %v", err)
	}
}

func TestPDFBecomesOrderedImageInputs(t *testing.T) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("Poppler not installed")
	}
	var pdf strings.Builder
	pdf.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for i, body := range []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources <<>> /Annots [5 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources <<>> >>",
		"<< /Type /Annot /Subtype /Link /Rect [10 10 40 40] /A << /S /URI /URI (https://github.com/school/project/tree/answer) >> >>",
	} {
		offsets = append(offsets, pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	path := filepath.Join(t.TempDir(), "Two pages.pdf")
	if err := os.WriteFile(path, []byte(pdf.String()), 0600); err != nil {
		t.Fatal(err)
	}
	parts, err := submissionInputs(context.Background(), path, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 3 || parts[0].Type != "text" {
		t.Fatalf("unexpected inputs %+v", parts)
	}
	if _, err := exec.LookPath("pdfinfo"); err == nil && !strings.Contains(parts[0].Text, "github.com/school/project/tree/answer") {
		t.Fatalf("missing repository link in %q", parts[0].Text)
	}
	for i, part := range parts[1:] {
		info, err := os.Stat(part.Path)
		if err != nil || info.Size() == 0 || part.Type != "localImage" || !strings.HasSuffix(part.Path, fmt.Sprintf("-%d.jpg", i+1)) {
			t.Fatalf("page %d: %+v, %v", i+1, part, err)
		}
	}
}
