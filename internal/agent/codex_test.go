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
case "$CASE" in
  name|export|list) sandbox=read-only ;;
  *) sandbox=workspace-write
     case "$*" in *shell_tool=false*|*unified_exec=false*) echo 'built-in tools disabled for grading' >&2; exit 1;; esac ;;
esac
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
read_line; require '"method":"thread/start"'; require "\"sandbox\":\"$sandbox\""; require '"mcp_servers":{"user-server":{"enabled":false}}'; require '"ephemeral":true'; require '"model":"fixture-model"'
if [ "$CASE" = regrade ]; then
  require 'regrade instructions below'; require 'Check equivalent proofs.\nCheck the final step.'
else
  case "$line" in *'regrade instructions'*) echo 'unexpected regrade instructions' >&2; exit 1;; esac
fi
if [ "$CASE" = group ]; then require 'shared group submission'; require 'contribution evidence'; fi
if [ "$CASE" = identify ]; then
  require 'Identify the members'; require 'Do not grade'
  require '"name":"search_group_reference"'
fi
if [ "$CASE" = live ]; then require '"name":"record_question_grade"'; else case "$line" in *record_question_grade*) echo 'unexpected grade tool' >&2; exit 1;; esac; fi
echo '{"id":3,"result":{"thread":{"id":"th"},"model":"fixture-model"}}'
if [ "$CASE" = identify ]; then
  read_line; require '"method":"turn/start"'; require 'Authors: Ada and Blair'; require 'Instructor group reference'; require '7,0042,Ada'; require 'classRoster'; require '"evidence"'; require '"unresolved"'
  case "$line" in *example.test*|*Superseded*|*'"grades"'*) echo 'unexpected fields' >&2; exit 1;; esac
  echo '{"id":4,"result":{"turn":{"id":"tu"}}}'
  echo '{"id":"ref","method":"item/tool/call","params":{"threadId":"th","turnId":"tu","tool":"search_group_reference","arguments":{"query":"Ada"}}}'
  read_line; require '"id":"ref"'; require '"success":true'; require '7,0042,Ada'
  printf '%s\n' '{"method":"item/agentMessage/delta","params":{"threadId":"th","turnId":"tu","itemId":"m2","delta":"{\"members\":"}}'
  printf '%s\n' '{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"tu","status":"completed","items":[{"type":"agentMessage","text":"{\"groupName\":\"Group 7\",\"unresolved\":\"\",\"members\":[{\"student\":{\"name\":\"Ada\",\"studentId\":\"0042\"},\"evidence\":\"teams.csv row 2\"},{\"student\":{\"name\":\"Blair\",\"studentId\":\"\"},\"evidence\":\"Group7.md byline\"}]}"}]}}}'
  exit
fi
if [ "$CASE" = group ]; then
  read_line; require '"method":"turn/start"'; require 'Team Indigo.zip/report.md'; require 'Team Indigo wrote the report'; require 'Instructor group reference'; require 'teams.csv'; require 'Indigo,0042,Ada'; require 'classRoster'; require 'Blair'; require '"members"'; require '"unresolved"'
  case "$line" in *example.test*) echo 'unexpected roster email' >&2; exit 1;; esac
  echo '{"id":4,"result":{"turn":{"id":"tu"}}}'
  echo '{"method":"thread/tokenUsage/updated","params":{"threadId":"th","turnId":"tu","tokenUsage":{"total":{"inputTokens":17,"outputTokens":5}}}}'
  printf '%s\n' '{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"tu","status":"completed","items":[{"type":"agentMessage","text":"{\"groupName\":\"Team Indigo\",\"unresolved\":\"\",\"members\":[{\"student\":{\"name\":\"Ada\",\"studentId\":\"0042\"},\"evidence\":\"teams.csv row 2\",\"feedback\":\"Full contribution\",\"grades\":[{\"index\":0,\"score\":5,\"feedback\":\"Complete\"}]},{\"student\":{\"name\":\"Blair\",\"studentId\":\"\"},\"evidence\":\"report.md section 2\",\"feedback\":\"Partial contribution\",\"grades\":[{\"index\":0,\"score\":3,\"feedback\":\"Partial evidence\"}]}]}"}]}}}'
  exit
fi
if [ "$CASE" = name ]; then
  read_line; require '"method":"turn/start"'; require '"outputSchema"'; require 'section-a.csv'; require 'Algebra'
  echo '{"id":4,"result":{"turn":{"id":"tu"}}}'
  echo '{"method":"item/completed","params":{"threadId":"th","turnId":"tu","item":{"type":"agentMessage","phase":"commentary","text":"Naming the class"}}}'
  echo '{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"tu","status":"completed","items":[{"type":"agentMessage","text":"{\"name\":\"Algebra A\"}"}]}}}'
  exit
fi
if [ "$CASE" = export ]; then
  read_line; require '"method":"turn/start"'; require '"outputSchema"'; require 'MSBD5016'; require 'Homework 2'; require 'Keep the class'; require 'normalize HW2'
  echo '{"id":4,"result":{"turn":{"id":"tu"}}}'
  printf '%s\n' '{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"tu","status":"completed","items":[{"type":"agentMessage","text":"{\"message\":\"HW2 will be out of 10.\",\"ready\":true,\"plan\":{\"classIds\":[4],\"rosterOnly\":false,\"homeworkIds\":[],\"normalize\":[{\"homeworkId\":\"fall-hw2\",\"max\":10}]}}"}]}}}'
  exit
fi
read_line; require '"method":"turn/start"'; require '"outputSchema"'; require 'SUBMITTED ANSWER'
if [ "$CASE" = success ]; then require 'APPENDIX EVIDENCE'; fi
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
if [ "$CASE" = clarify ]; then
  require '"unresolved"'; require '"options"'; require '"multiSelect"'
  echo '{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"tu","status":"completed","items":[{"type":"agentMessage","text":"{\"unresolved\":\"Does the appendix count?\",\"options\":[\" Use the appendix \",\"Use the appendix\",\"\",\"Skip it\"],\"multiSelect\":true,\"grades\":[],\"feedback\":\"\"}"}]}}}'
  read_line; require '"method":"turn/start"'; require '"threadId":"th"'; require 'Use the appendix'; require '"outputSchema"'
  case "$line" in *'SUBMITTED ANSWER'*) echo 'resent submission' >&2; exit 1;; esac
  echo '{"id":5,"result":{"turn":{"id":"follow-up"}}}'
  echo '{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"follow-up","status":"completed","items":[{"type":"agentMessage","text":"{\"unresolved\":\"\",\"feedback\":\"Overall\",\"grades\":[{\"index\":0,\"score\":4,\"feedback\":\"Good\"}]}"}]}}}'
  exit
fi
if [ "$CASE" = live ]; then
  echo '{"method":"item/started","params":{"threadId":"th","turnId":"tu","item":{"id":"m1","type":"agentMessage","phase":"commentary","text":""}}}'
  echo '{"method":"item/agentMessage/delta","params":{"threadId":"th","turnId":"tu","itemId":"m1","delta":"Checking "}}'
  echo '{"method":"item/agentMessage/delta","params":{"threadId":"th","turnId":"tu","itemId":"m1","delta":"Q1"}}'
  echo '{"method":"item/completed","params":{"threadId":"th","turnId":"tu","item":{"id":"m1","type":"agentMessage","phase":"commentary","text":"Checking Q1"}}}'
  echo '{"method":"item/reasoning/summaryTextDelta","params":{"threadId":"th","turnId":"tu","itemId":"r1","delta":"Comparing answers","summaryIndex":0}}'
  echo '{"id":"g1","method":"item/tool/call","params":{"threadId":"th","turnId":"tu","tool":"record_question_grade","arguments":{"index":0,"score":4,"feedback":"Good"}}}'
  read_line; require '"id":"g1"'; require '"success":true'
  echo '{"id":"g2","method":"item/tool/call","params":{"threadId":"th","turnId":"tu","tool":"record_question_grade","arguments":{"index":0,"score":9,"feedback":"Too high"}}}'
  read_line; require '"id":"g2"'; require '"success":false'; require 'between 0 and 5'
  echo '{"id":"repo","method":"item/tool/call","params":{"threadId":"th","turnId":"tu","tool":"read_submission_repository","arguments":{"repository":"example/other-project"}}}'
  read_line; require '"id":"repo"'; require 'repository is not linked in this submission'
  echo '{"method":"item/agentMessage/delta","params":{"threadId":"th","turnId":"tu","itemId":"m2","delta":"{\"feedback\":"}}'
  echo '{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"tu","status":"completed","items":[{"type":"agentMessage","text":"{\"feedback\":\"Overall\",\"grades\":[{\"index\":0,\"score\":4,\"feedback\":\"Good\"}]}"}]}}}'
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

func TestCodexContinuesGradingInSameThread(t *testing.T) {
	dir := t.TempDir()
	bin, path := filepath.Join(dir, "fake-codex"), filepath.Join(dir, "Ada_1001.txt")
	if err := os.WriteFile(bin, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("SUBMITTED ANSWER"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CASE", "clarify")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req := Request{
		Model: "fixture-model", Submission: grader.Submission{Path: path},
		Homework: grader.Homework{ID: "hw", Title: "Homework", TotalPoints: 5, Questions: []grader.Question{{Title: "Q", TotalPoints: 5}}},
		AskInstructor: func(_ context.Context, issue InstructorQuestion) (string, error) {
			if issue.Unresolved != "Does the appendix count?" || !issue.MultiSelect || len(issue.Options) != 2 || issue.Options[0] != "Use the appendix" {
				t.Fatalf("unexpected question %+v", issue)
			}
			return "Use the appendix", nil
		},
	}
	result, err := (Codex{Binary: bin}).Grade(ctx, req, nil)
	if err != nil || len(result.Grades) != 1 || result.Grades[0].Score != 4 || result.Usage.Model != req.Model {
		t.Fatalf("unexpected continued result: %+v, %v", result, err)
	}
}

func TestCodexGradeStreamsAndRecordsQuestionGrades(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-codex")
	path := filepath.Join(dir, "Name_Student.txt")
	if err := os.WriteFile(bin, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("SUBMITTED ANSWER\nhttps://github.com/example/student-project"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CASE", "live")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hw := grader.Homework{ID: "hw", Title: "Homework", Questions: []grader.Question{{Title: "Q", TotalPoints: 5}}, TotalPoints: 5}
	var text, reasoning string
	var toolEvents []Event
	var grades []grader.Grade
	var updates []string
	req := Request{Homework: hw, Submission: grader.Submission{Path: path}, Model: "fixture-model", Events: func(e Event) error {
		switch e.Kind {
		case EventMessage:
			text += e.Text
		case EventReasoning:
			reasoning += e.Text
		case EventGrade:
			grades = append(grades, e.Grade)
		case EventTool:
			toolEvents = append(toolEvents, e)
		}
		return nil
	}}
	result, err := (Codex{Binary: bin}).Grade(ctx, req, func(msg string) { updates = append(updates, msg) })
	if err != nil || len(result.Grades) != 1 {
		t.Fatalf("got %+v, %v", result, err)
	}
	if text != "Checking Q1" || reasoning != "Comparing answers" {
		t.Fatalf("streamed %q, reasoning %q", text, reasoning)
	}
	if len(grades) != 1 || grades[0].Score != 4 || grades[0].Feedback != "Good" {
		t.Fatalf("recorded grades %+v", grades)
	}
	if len(toolEvents) != 2 || toolEvents[0].ToolStatus != "running" ||
		toolEvents[1].ItemID != toolEvents[0].ItemID || toolEvents[1].ToolStatus != "failed" ||
		toolEvents[1].ToolError != "repository is not linked in this submission" {
		t.Fatalf("repository tool events %+v", toolEvents)
	}
	joined := strings.Join(updates, "|")
	if strings.Contains(joined, "Checking Q1") || !strings.Contains(joined, "Writing final grades") {
		t.Fatalf("progress %q", joined)
	}
}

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
	appendix := filepath.Join(dir, "Name_Student_appendix.txt")
	if err := os.WriteFile(appendix, []byte("APPENDIX EVIDENCE"), 0600); err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{ID: "hw", Title: "Homework", Questions: []grader.Question{{Title: "Q", TotalPoints: 5}}, TotalPoints: 5}
	for _, scenario := range []string{"success", "regrade", "failed", "wait"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("CASE", scenario)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var updates []string
			req := Request{Homework: hw, Submission: grader.Submission{Path: path}, Model: "fixture-model"}
			if scenario == "success" {
				req.Submission.AdditionalPaths = []string{appendix}
			}
			if scenario == "regrade" {
				req.RegradeInstruction = "Check equivalent proofs.\nCheck the final step."
			}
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
			case "success", "regrade":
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

func TestCodexGroupSubmission(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "codex")
	if err := os.WriteFile(bin, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	ref := filepath.Join(dir, "teams.csv")
	if err := os.WriteFile(ref, []byte("Team,ID,Name\nIndigo,0042,Ada"), 0600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "Team Indigo.zip")
	writeZip(t, archive, "report.md", []byte("Team Indigo wrote the report. Blair completed section 2."))
	t.Setenv("CASE", "group")
	req := Request{
		Homework:   grader.Homework{ID: "team", Title: "Project", GroupWork: true, Questions: []grader.Question{{Title: "Q", TotalPoints: 5}}},
		Submission: grader.Submission{Path: archive}, Model: "fixture-model", GroupReference: ref,
		ClassMembers: []grader.Student{{Name: "Ada", ID: "0042", Email: "ada@example.test"}, {Name: "Blair"}},
	}
	r, err := (Codex{Binary: bin}).Grade(context.Background(), req, nil)
	if err != nil || r.GroupName != "Team Indigo" || len(r.Members) != 2 || r.Members[0].Student.ID != "0042" || r.Members[1].Grades[0].Score != 3 || r.Members[1].Evidence != "report.md section 2" || r.Usage.InputTokens != 17 {
		t.Fatalf("group report %+v, %v", r, err)
	}
	member := `{"student":{"name":"Ada","studentId":"0042"},"evidence":"p. 1","grades":[{"index":0,"score":0,"feedback":"Incomplete"}],"feedback":"Overall"}`
	for _, bad := range []string{
		`{"unresolved":"conflicting team rosters","members":[` + member + `]}`,
		`{"unresolved":"","members":[]}`,
		`{"unresolved":"","members":[` + member + `,` + member + `]}`,
		`{"unresolved":"","members":[` + strings.Replace(member, `"score":0,`, "", 1) + `]}`,
	} {
		if _, err := parseResult(bad, grader.Usage{}, req.Homework); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func writeZip(t *testing.T, name, entry string, data []byte) {
	t.Helper()
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	w, err := z.Create(entry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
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

func TestCodexClassName(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(bin, []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CASE", "name")
	name, err := (Codex{Binary: bin}).SuggestClassName(context.Background(), ClassNameRequest{Model: "fixture-model", Filename: "section-a.csv", ClassHint: "Algebra"})
	if err != nil || name != "Algebra A" {
		t.Fatalf("name %q, %v", name, err)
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
	parts, err := submissionInputs(context.Background(), []string{name}, inputDir)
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
	second := filepath.Join(t.TempDir(), "Second upload.zip")
	writeZip(t, second, "group/Team members.pdf", []byte(pdf.String()))
	parts, err := submissionInputs(context.Background(), []string{path, second}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 6 || parts[0].Type != "text" || !strings.Contains(parts[3].Text, "Second upload.zip/group/Team members.pdf") || parts[1].Path == parts[4].Path {
		t.Fatalf("unexpected inputs %+v", parts)
	}
	if _, err := exec.LookPath("pdfinfo"); err == nil && !strings.Contains(parts[0].Text, "github.com/school/project/tree/answer") {
		t.Fatalf("missing repository link in %q", parts[0].Text)
	}
	for i, part := range []input{parts[1], parts[2], parts[4], parts[5]} {
		info, err := os.Stat(part.Path)
		if err != nil || info.Size() == 0 || part.Type != "localImage" || !strings.HasSuffix(part.Path, fmt.Sprintf("-%d.jpg", i%2+1)) {
			t.Fatalf("page %d: %+v, %v", i+1, part, err)
		}
	}
}
