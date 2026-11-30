package input

import (
	"context"
	_ "embed" // import enables the go:embed directive for the PDF annotation helper.
	"encoding/json"
	"errors"
	"fmt"
	"github.com/sirily11/ai-grader/internal/grader"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

//go:embed pdf-marks.mjs
var pdfMarks string

// ExportMark pairs a PDF annotation with its criterion for export.
type ExportMark struct {
	Mark     grader.PDFAnnotation `json:"mark"`
	Title    string               `json:"title"`
	Feedback string               `json:"feedback"`
}

// AnnotatedPDF applies the supplied marks to a copy of the source PDF.
func AnnotatedPDF(ctx context.Context, source string, marks []ExportMark) ([]byte, error) {
	bin, err := exec.LookPath("node")
	if err != nil {
		if bin, err = exec.LookPath("bun"); err != nil {
			return nil, errors.New("install Node.js or Bun to export annotated PDFs")
		}
	}
	dir, err := os.MkdirTemp("", "grader-annotated-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	const script = `import fs from "node:fs";
import library from "./pdf-lib.cjs";
import { annotatedPDF } from "./pdf-marks.mjs";
const data = await annotatedPDF(library,fs.readFileSync(process.argv[2]), JSON.parse(fs.readFileSync("marks.json","utf8")));
fs.writeFileSync("annotated.pdf",data);`
	data, err := json.Marshal(marks)
	if err != nil {
		return nil, err
	}
	for name, body := range map[string]string{"marks.json": string(data), "pdf-lib.cjs": PDFLib, "pdf-marks.mjs": pdfMarks, "export.mjs": script} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "export.mjs", source)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("create annotated PDF: %s: %w", out, err)
	}
	return os.ReadFile(filepath.Join(dir, "annotated.pdf"))
}
