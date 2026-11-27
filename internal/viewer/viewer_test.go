package viewer

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sirily11/ai-grader/internal/grader"
)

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
	server := &Server{files: listFiles([]string{path}), pages: pages}
	mark := &grader.PDFAnnotation{File: "submission.pdf", Page: 3}
	if err := server.checkPage(t.Context(), 0, mark); err != nil {
		t.Fatal(err)
	}
	mark.Page++
	if err := server.checkPage(t.Context(), 0, mark); err == nil {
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

	var saved []Edit
	hw := grader.Homework{ID: "hw", Title: "HW", TotalPoints: 10, Questions: []grader.Question{{Title: "Q", TotalPoints: 4}, {Title: "R", TotalPoints: 6}}}
	s, err := Start(context.Background(), Session{
		Title: "Ada", Homework: hw, Files: []string{pdf, archive},
		Students: []Student{{ID: "42", Name: "Ada", Grades: []grader.Grade{{Index: 0, Score: 2, Feedback: "Partly"}, {Index: 1, Score: 6}}}},
		Save: func(_ context.Context, id string, i int, score float64) error {
			if score == 1.5 {
				return errors.New("database unavailable")
			}
			saved = append(saved, Edit{id, i, score})
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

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
	if res, body := get(s.URL); res.StatusCode != 200 || !strings.Contains(body, "Grades &amp; comments") {
		t.Fatalf("page %d", res.StatusCode)
	}
	if res, _ := get(strings.Replace(s.URL, s.token, strings.Repeat("0", len(s.token)), 1) + "api/session"); res.StatusCode != 404 {
		t.Fatalf("wrong token served %d", res.StatusCode)
	}
	_, body := get(s.URL + "api/session")
	var session struct {
		Files []struct{ Name, Kind, URL string }
	}
	if err := json.Unmarshal([]byte(body), &session); err != nil {
		t.Fatal(err)
	}
	if len(session.Files) != 3 || session.Files[0].Kind != "pdf" || session.Files[1].Name != "code.zip › src/main.py" || session.Files[2].Kind != "text" {
		t.Fatalf("files %+v", session.Files)
	}
	if res, body := get("http://" + s.host + session.Files[0].URL); res.Header.Get("Content-Type") != "application/pdf" || body != "%PDF-1.4 fixture" {
		t.Fatalf("pdf %q %q", res.Header.Get("Content-Type"), body)
	}
	if res, _ := get("http://" + s.host + session.Files[2].URL); !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("student HTML must be inert, got %q", res.Header.Get("Content-Type"))
	}

	post := func(contentType, payload string) int {
		t.Helper()
		res, err := http.Post(s.URL+"api/score", contentType, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := post("text/plain", `{"studentId":"42","index":0,"score":3}`); code != http.StatusUnsupportedMediaType {
		t.Fatalf("form post accepted: %d", code)
	}
	if code := post("application/json", `{"studentId":"42","index":0,"score":5}`); code != http.StatusBadRequest {
		t.Fatalf("score above maximum: %d", code)
	}
	if code := post("application/json", `{"studentId":"42","index":0,"score":1.5}`); code != http.StatusInternalServerError {
		t.Fatalf("save failure: %d", code)
	}
	if code := post("application/json", `{"studentId":"42","index":0,"score":3.5}`); code != http.StatusOK {
		t.Fatalf("valid score: %d", code)
	}
	if edit := <-s.Edits; edit != (Edit{"42", 0, 3.5}) || len(saved) != 1 {
		t.Fatalf("edit %+v saved %+v", edit, saved)
	}
	if _, body := get(s.URL + "api/session"); !strings.Contains(body, `"score":3.5`) {
		t.Fatalf("session not updated: %s", body)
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
	s, err := Start(context.Background(), Session{Homework: grader.Homework{Questions: []grader.Question{{Title: "Q", TotalPoints: 1}}}, Files: []string{pdf, archive, tgz},
		Save: func(context.Context, string, int, float64) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.files) != 3 || s.files[2].Key != "bundle.tar.gz/docs/response.pdf" {
		t.Fatalf("PDF in TAR lost its grading evidence label: %+v", s.files)
	}
	for i := range 3 {
		res, err := http.Get(s.URL + "files/" + strconv.Itoa(i) + "/pages")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(body) != "{\"pages\":3}\n" {
			t.Fatalf("file %d pages: %s", i, body)
		}
		res, err = http.Get(s.URL + "files/" + strconv.Itoa(i) + "/pages/3")
		if err != nil {
			t.Fatal(err)
		}
		png, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(string(png), "\x89PNG") {
			t.Fatalf("file %d page 3: %s %d bytes", i, res.Header.Get("Content-Type"), len(png))
		}
	}
	res, err := http.Get(s.URL + "files/0")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got := res.Header.Get("Content-Disposition"); got != "inline; filename*=utf-8''%E9%99%88%E4%B8%80%E8%BD%A9_report.pdf" {
		t.Fatalf("non-ASCII filename header %q", got)
	}
}
