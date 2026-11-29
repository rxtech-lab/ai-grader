package viewer

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
)

func TestNativeOfficePreviewPreservesIllustratedTable(t *testing.T) {
	source, err := filepath.Abs("testdata/illustrated-table.docx")
	if err != nil {
		t.Fatal(err)
	}
	files, err := NewFiles([][]string{{source}})
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	text, err := files.text(t.Context(), 0)
	if err != nil || !strings.Contains(text, "Proof step") {
		t.Fatalf("passage preview: %q %v", text, err)
	}
	pdf, err := files.PDF(t.Context(), 0)
	if err != nil && strings.Contains(err.Error(), "Install LibreOffice") {
		response := httptest.NewRecorder()
		files.servePDF(response, httptest.NewRequest(http.MethodGet, "/0/pdf", nil), 0)
		if response.Code != 422 || !strings.Contains(response.Body.String(), "LibreOffice") {
			t.Fatal(response.Code, response.Body.String())
		}
		t.Skip("LibreOffice missing; verified the actionable conversion error")
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"pdfimages", "pdftotext"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("Poppler missing")
		}
	}
	images, err := exec.Command("pdfimages", "-list", pdf).CombinedOutput()
	if err != nil || !regexp.MustCompile(`(?m)^\s*1\s+0\s+image\s+`).Match(images) {
		t.Fatalf("image missing: %s %v", images, err)
	}
	layout, err := exec.Command("pdftotext", "-layout", pdf, "-").CombinedOutput()
	if err != nil || !regexp.MustCompile(`Criterion +Evidence\s+Reasoning +Proof step`).Match(layout) {
		t.Fatalf("table layout: %s %v", layout, err)
	}
}

func TestViewerRendersPDFWithStaleCatalog(t *testing.T) {
	for _, bin := range []string{"pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip("Poppler not installed")
		}
	}
	if _, node := exec.LookPath("node"); node != nil {
		if _, bun := exec.LookPath("bun"); bun != nil {
			t.Skip("PDF recovery needs Node.js or Bun")
		}
	}
	src, err := os.ReadFile(filepath.Join("testdata", "three-pages.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	src = bytes.Replace(src, []byte("/Root 1 0 R"), []byte("/Root 1 1 R"), 1)
	path := filepath.Join(t.TempDir(), "submission.pdf")
	if err := os.WriteFile(path, src, 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := newPageRenderer()
	if err != nil {
		t.Fatal(err)
	}
	defer pages.close()
	// A direct page request can arrive before the browser requests the count.
	image, err := pages.page(t.Context(), 0, path, 3)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := os.ReadFile(image)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.DecodeConfig(bytes.NewReader(rendered)); err != nil {
		t.Fatal(err)
	}
	server := &Files{files: listFiles([]string{path}), pages: pages}
	mark := &grader.PDFAnnotation{File: "submission.pdf", Page: 3}
	if err := server.CheckAnnotation(t.Context(), 0, mark); err != nil {
		t.Fatal(err)
	}
	mark.Page++
	if err := server.CheckAnnotation(t.Context(), 0, mark); err == nil {
		t.Fatal("accepted an annotation past the recovered final page")
	}
}

func TestViewerServesFilesAndSavesScores(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "report.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4 fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "code.zip")
	out, _ := os.Create(archive)
	zw := zip.NewWriter(out)
	for _, name := range []string{"src/main.py", "__MACOSX/._main.py", "page.html"} {
		w, _ := zw.Create(name)
		io.WriteString(w, "<script>alert(1)</script>")
	}
	zw.Close()
	out.Close()

	files, err := NewFiles([][]string{{pdf, archive}})
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	srv := httptest.NewServer(files)
	defer srv.Close()
	get := func(url string) (*http.Response, string) {
		t.Helper()
		res, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res, string(body)
	}
	list := files.List()
	if len(list) != 3 || list[0].Kind != "pdf" || list[1].Name != "code.zip › src/main.py" || list[2].Kind != "text" {
		t.Fatalf("files %+v", list)
	}
	if res, body := get(srv.URL + "/0"); res.Header.Get("Content-Type") != "application/pdf" || body != "%PDF-1.4 fixture" {
		t.Fatalf("pdf %q %q", res.Header.Get("Content-Type"), body)
	}
	if res, _ := get(srv.URL + "/2"); !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("student HTML must be inert, got %q", res.Header.Get("Content-Type"))
	}
	if res, _ := get(srv.URL + "/9"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown file %d", res.StatusCode)
	}
}

func TestViewerRendersPDFPages(t *testing.T) {
	for _, tool := range []string{"pdftoppm", "pdfinfo"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	src, err := os.ReadFile(filepath.Join("testdata", "three-pages.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pdf := filepath.Join(dir, "陈一轩_report.pdf")
	os.WriteFile(pdf, src, 0600)
	archive := filepath.Join(dir, "bundle.zip")
	out, _ := os.Create(archive)
	zw := zip.NewWriter(out)
	w, _ := zw.Create("docs/appendix.pdf")
	w.Write(src)
	zw.Close()
	out.Close()
	tgz := filepath.Join(dir, "bundle.tar.gz")
	out, err = os.Create(tgz)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "docs/response.pdf", Mode: 0600, Size: int64(len(src))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(src); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := NewFiles([][]string{{pdf, archive, tgz}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	srv := httptest.NewServer(s)
	defer srv.Close()
	if len(s.files) != 3 || s.files[2].Key != "bundle.tar.gz/docs/response.pdf" {
		t.Fatalf("PDF in TAR lost its grading evidence label: %+v", s.files)
	}
	for i := range 3 {
		res, err := http.Get(srv.URL + "/" + strconv.Itoa(i) + "/pages")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(body) != "{\"pages\":3}\n" {
			t.Fatalf("file %d pages: %s", i, body)
		}
		res, err = http.Get(srv.URL + "/" + strconv.Itoa(i) + "/pages/3")
		if err != nil {
			t.Fatal(err)
		}
		png, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(string(png), "\x89PNG") {
			t.Fatalf("file %d page 3: %s %d bytes", i, res.Header.Get("Content-Type"), len(png))
		}
	}
	res, err := http.Get(srv.URL + "/0")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got := res.Header.Get("Content-Disposition"); got != "inline; filename*=utf-8''%E9%99%88%E4%B8%80%E8%BD%A9_report.pdf" {
		t.Fatalf("non-ASCII filename header %q", got)
	}
}
