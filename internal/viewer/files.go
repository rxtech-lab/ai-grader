// Package viewer lists the files in graded hand-ins and serves them to the web
// UI, including archive members and rendered PDF and Office pages.
package viewer

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
)

// File is one viewable upload or archive member.
type File struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Key        string `json:"key"` // The upload label used in the grading evidence.
	Submission int    `json:"submission"`
	path       string
	entry      int // Index inside an archive, or -1 for a plain file.
	member     string
}

// Files is an immutable set of hand-in files grouped by submission position.
type Files struct {
	files []File
	pages *pageRenderer
}

// NewFiles lists every file for each submission. Close removes rendered pages.
func NewFiles(submissions [][]string) (*Files, error) {
	pages, err := newPageRenderer()
	if err != nil {
		return nil, err
	}
	f := &Files{pages: pages}
	for i, paths := range submissions {
		for _, file := range listFiles(paths) {
			file.Submission = i
			file.ID = len(f.files)
			f.files = append(f.files, file)
		}
	}
	return f, nil
}

func (f *Files) Close() {
	if f != nil {
		f.pages.close()
	}
}

// List returns the files in submission order.
func (f *Files) List() []File {
	if f == nil {
		return []File{}
	}
	return append([]File{}, f.files...)
}

// ServeHTTP answers {n}, {n}/text, {n}/pages and {n}/pages/{p} relative to
// the handler's mount point.
func (f *Files) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	id, sub, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	n, err := strconv.Atoi(id)
	if err != nil || n < 0 || n >= len(f.files) {
		http.NotFound(w, r)
		return
	}
	switch {
	case sub == "":
		f.serveFile(w, r, n)
	case sub == "text":
		f.serveDocumentText(w, r, n)
	case sub == "pages":
		f.servePages(w, r, n, "")
	case strings.HasPrefix(sub, "pages/"):
		f.servePages(w, r, n, strings.TrimPrefix(sub, "pages/"))
	default:
		http.NotFound(w, r)
	}
}

// CheckPage confirms that an annotation names a page of a PDF in the submission.
func (f *Files) CheckPage(ctx context.Context, submission int, a *grader.PDFAnnotation) error {
	if f == nil {
		return errors.New("open the submission files before annotating")
	}
	for i, file := range f.files {
		if file.Submission != submission || file.Key != a.File || file.Kind != "pdf" {
			continue
		}
		src, err := f.pages.source(i, file)
		if err != nil {
			return err
		}
		count, err := f.pages.pageCount(ctx, i, src)
		if err != nil {
			return err
		}
		if a.Page < 1 || a.Page > count {
			return errors.New("choose a page in the selected PDF")
		}
		return nil
	}
	return errors.New("choose a PDF belonging to this submission")
}

func (f *Files) serveFile(w http.ResponseWriter, r *http.Request, n int) {
	file := f.files[n]
	if ct := contentType(file.Name); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	// RFC 2231 encoding keeps non-ASCII student filenames valid in the header.
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": path.Base(strings.ReplaceAll(file.Name, " › ", "/"))}))
	src, err := f.pages.source(n, file)
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	data, err := os.Open(src)
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	defer data.Close()
	info, err := data.Stat()
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	http.ServeContent(w, r, "", info.ModTime(), data)
}

// serveDocumentText shows office documents as extracted plain text.
func (f *Files) serveDocumentText(w http.ResponseWriter, r *http.Request, n int) {
	file := f.files[n]
	if file.Kind != "document" {
		http.NotFound(w, r)
		return
	}
	src, err := f.pages.source(n, file)
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	data, err := os.ReadFile(src)
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	text, err := input.DocumentText(r.Context(), file.Name, data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, text)
}

// Use the same archive member names the grading agent cites in its annotations.
func listFiles(paths []string) []File {
	var files []File
	labels := grader.UploadLabels(paths)
	for idx, p := range paths {
		label := labels[idx]
		var members []File
		add := func(i int, name string) {
			members = append(members, File{Name: label + " › " + name, Key: label + "/" + name, Kind: kind(name), path: p, entry: i, member: name})
		}
		switch {
		case strings.EqualFold(filepath.Ext(p), ".zip"):
			if z, err := zip.OpenReader(p); err == nil {
				for i, entry := range z.File {
					if entry.Mode().IsRegular() && !input.IgnoreArchiveEntry(entry.Name) {
						add(i, entry.Name)
					}
				}
				z.Close()
				files = append(files, members...)
				continue
			}
		case input.IsTar(p):
			if src, err := os.Open(p); err == nil {
				_, err = input.WalkTar(p, src, input.MaxArchiveEntries, func(i int, name string, _ io.Reader) error { add(i, name); return nil })
				src.Close()
				if err == nil {
					files = append(files, members...)
					continue
				}
			}
		}
		files = append(files, File{Name: label, Key: label, Kind: kind(p), path: p, entry: -1})
	}
	return files
}

func kind(name string) string {
	if input.IsDocument(name) {
		return "document"
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		return "pdf"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return "image"
	case ".txt", ".md", ".markdown", ".py", ".js", ".ts", ".sol", ".go", ".java", ".c", ".cpp", ".h", ".csv", ".json", ".yaml", ".yml", ".html", ".css", ".ipynb", ".r", ".sql", ".sh":
		return "text"
	}
	return "other"
}

// contentType keeps student HTML and scripts inert by serving them as text.
func contentType(name string) string {
	switch kind(name) {
	case "pdf":
		return "application/pdf"
	case "image":
		return mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	case "text":
		return "text/plain; charset=utf-8"
	}
	return "application/octet-stream"
}

// OpenBrowser opens url with the platform's default handler.
func OpenBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
