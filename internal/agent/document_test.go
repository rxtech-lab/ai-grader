package agent

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
}
