package agent

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
)

func TestDocxSubmissionSendsExtractedText(t *testing.T) {
	name := filepath.Join(t.TempDir(), "report.docx")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	w, _ := z.Create("word/document.xml")
	w.Write([]byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Merkle trees hash pairs</w:t></w:r></w:p></w:body></w:document>`))
	img, _ := z.Create("word/media/image1.png")
	img.Write([]byte(strings.Repeat("p", 5000)))
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()

	parts, err := submissionInputs(context.Background(), []string{name}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 3 || !strings.Contains(parts[0].Text, "Merkle trees hash pairs") || parts[2].Type != "localImage" {
		t.Fatalf("parts = %+v", parts)
	}
	for _, p := range parts {
		if strings.Contains(p.Text, "Binary files omitted") {
			t.Fatalf("docx reported as binary: %q", p.Text)
		}
	}

	txt := filepath.Join(t.TempDir(), "answer.txt")
	if err := os.WriteFile(txt, []byte("\ufeff🙂\r\nDistinctive text answer"), 0600); err != nil {
		t.Fatal(err)
	}
	text, err := submissionInputs(t.Context(), []string{txt}, t.TempDir(), txt)
	if err != nil {
		t.Fatal(err)
	}
	if text[1].file != "" {
		t.Fatal("instructor reference can be annotated")
	}
	sources := annotationSources{parts[0].file: parts[0].source, text[0].file: text[0].source}
	hw := grader.Homework{Questions: []grader.Question{{TotalPoints: 5}}}
	var event Event
	drawn := drawings{}
	receive := func(e Event) error { event = e; return nil }
	marks := json.RawMessage(`{"index":0,"annotations":[
		{"file":"report.docx","page":1,"note":"Office evidence","quote":"Merkle trees hash pairs","bounds":null},
		{"file":"answer.txt","page":1,"note":"Text evidence","quote":"Distinctive text answer","bounds":null}
	]}`)
	if _, err := drawn.tool(hw, sources, receive)(t.Context(), marks); err != nil {
		t.Fatal(err)
	}
	if event.Kind != EventAnnotation || len(event.Grade.Annotations) != 2 {
		t.Fatalf("unexpected live marks: %+v", event)
	}
	if _, err := recordQuestionGrade(hw, sources, drawn, receive)(t.Context(), json.RawMessage(`{"index":0,"score":5,"feedback":"Full credit."}`)); err != nil {
		t.Fatal(err)
	}
	result := event.Grade.Annotations
	if event.Kind != EventGrade || len(result) != 2 || result[0].TextStart == nil || *result[0].TextStart != 0 ||
		result[1].TextStart == nil || *result[1].TextStart != 3 {
		t.Fatalf("missing or incorrect text anchors: %+v", result)
	}
}
