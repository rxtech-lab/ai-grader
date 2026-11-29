package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
)

func TestPDFCatalogRecoveryPreservesGradingEvidence(t *testing.T) {
	for _, bin := range []string{"pdftoppm", "pdftotext"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip("Poppler not installed")
		}
	}
	if _, node := exec.LookPath("node"); node != nil {
		if _, bun := exec.LookPath("bun"); bun != nil {
			t.Skip("PDF recovery needs Node.js or Bun")
		}
	}
	data, err := os.ReadFile(filepath.Join("..", "viewer", "testdata", "three-pages.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	// The xref and catalog agree on generation 1. The trailer still points to 0.
	data = bytes.Replace(data, []byte("1 0 obj"), []byte("1 1 obj"), 1)
	data = bytes.Replace(data, []byte("0000000009 00000 n"), []byte("0000000009 00001 n"), 1)
	path := filepath.Join(t.TempDir(), "student.pdf")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	parts, err := submissionInputs(t.Context(), []string{path}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 4 || parts[0].file != "student.pdf" || parts[0].source.pdf == nil || len(parts[0].source.pdf.images) != 3 {
		t.Fatalf("expected three pages labeled with the original filename, got %+v", parts)
	}
	mark := grader.PDFAnnotation{File: "student.pdf", Page: 3, Note: "Reviewed.", Quote: "student answer"}
	if err := (annotationSources{"student.pdf": parts[0].source}).locate(t.Context(), &mark); err != nil {
		t.Fatalf("locate original answer on recovered page: %v", err)
	}
	if original, err := os.ReadFile(path); err != nil || !bytes.Equal(original, data) {
		t.Fatal("the original submission changed")
	}

	// A missing catalog must still fail before any evidence is sent for grading.
	if err := os.WriteFile(path, bytes.Replace(data, []byte("/Type /Catalog"), []byte("/Type /Unknown"), 1), 0600); err != nil {
		t.Fatal(err)
	}
	if parts, err := submissionInputs(t.Context(), []string{path}, t.TempDir()); err == nil || len(parts) != 0 {
		t.Fatal("accepted a submission without a recoverable catalog")
	}
}

func TestQuestionToolDrawsIndependentSubpartMarks(t *testing.T) {
	for _, bin := range []string{"pdftoppm", "pdftotext"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip("Poppler not installed")
		}
	}
	ctx := context.Background()
	parts, err := submissionInputs(ctx, []string{filepath.Join("..", "viewer", "testdata", "three-pages.pdf")}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hw := grader.Homework{Questions: []grader.Question{{TotalPoints: 5, Questions: []grader.Question{{Title: "Part (a)"}, {Title: "Part (b)", Questions: []grader.Question{{Title: "(i)"}}}}}}}
	var event Event
	sources := annotationSources{parts[0].file: parts[0].source}
	drawn := drawings{}
	receive := func(e Event) error { event = e; return nil }
	record := recordQuestionGrade(hw, sources, drawn, receive)
	payload := json.RawMessage(`{"index":0,"score":3,"feedback":"Check both parts.","annotations":[
		{"file":"three-pages.pdf","page":2,"part":"(a)","note":"Explain this answer.","deducted":2,"quote":"student answer","bounds":null},
		{"file":"three-pages.pdf","page":3,"part":"(b)(i)","note":"Correct diagram.","deducted":0,"quote":"","bounds":{"left":0.2,"top":0.4,"right":0.6,"bottom":0.5}}]}`)
	if _, err := drawn.tool(hw, sources, receive)(ctx, payload); err != nil {
		t.Fatal(err)
	}
	if event.Kind != EventAnnotation || len(event.Grade.Annotations) != 2 {
		t.Fatal("did not stream the marks before grading", event)
	}
	if _, err := record(ctx, json.RawMessage(`{"index":0,"score":3,"feedback":"Check both parts.","annotations":[]}`)); err != nil {
		t.Fatal(err)
	}
	marks := event.Grade.Annotations
	if len(marks) != 2 || marks[0].Bounds == nil || math.Abs(marks[0].Bounds.Left-120.43/612) > 0.001 || math.Abs(marks[0].Bounds.Right-208.58/612) > 0.001 || math.Abs(marks[0].Bounds.Top-122.67/792) > 0.001 {
		t.Fatalf("quote was not snapped to actual PDF words: %+v", marks)
	}
	if marks[1].Page != 3 || marks[1].Part != "(b)(i)" || *marks[1].Deducted != 0 || marks[1].Bounds.Top != .4 {
		t.Fatal(marks[1])
	}
	for _, mark := range []string{
		`{"file":"three-pages.pdf","page":2,"note":"Wrong quote","quote":"unseen words"}`,
		`{"file":"three-pages.pdf","page":2,"note":"No location"}`,
		`{"file":"three-pages.pdf","page":3,"note":"Off page","bounds":{"left":0,"top":0,"right":2,"bottom":1}}`,
		`{"file":"another.pdf","page":1,"note":"Different PDF","bounds":{"left":0,"top":0,"right":0.5,"bottom":0.2}}`,
		`{"file":"three-pages.pdf","page":2,"note":"Double counted","quote":"student answer","deducted":4}`,
	} {
		if _, err := record(ctx, json.RawMessage(`{"index":0,"score":3,"feedback":"Reason","annotations":[`+mark+`]}`)); err == nil {
			t.Fatalf("accepted %s", mark)
		}
	}
}

func TestAmbiguousPDFQuoteNeedsLocation(t *testing.T) {
	a := grader.PDFBounds{Left: .1, Top: .1, Right: .2, Bottom: .15}
	b := grader.PDFBounds{Left: .1, Top: .6, Right: .2, Bottom: .65}
	words := []pdfWord{{"4", a}, {"4", b}}
	if locateQuote(words, "4", nil) != nil {
		t.Fatal("guessed which response to mark")
	}
	if got := locateQuote(words, "4", &b); got == nil || *got != b {
		t.Fatal(got)
	}
}
