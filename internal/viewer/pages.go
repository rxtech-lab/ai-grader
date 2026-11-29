package viewer

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirily11/ai-grader/internal/input"
)

// pageRenderer turns PDF and Office pages into PNG images with Poppler, so the review
// page does not depend on the browser's built-in PDF viewer. Rendered pages
// are cached in a temporary directory for the life of the server.
type pageRenderer struct {
	dir   string
	mu    sync.Mutex
	locks map[string]*sync.Mutex // Serializes work per output file.
}

const renderDPI = "130"

var pagesLine = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)

func newPageRenderer() (*pageRenderer, error) {
	dir, err := os.MkdirTemp("", "grader-viewer-*")
	if err != nil {
		return nil, err
	}
	return &pageRenderer{dir: dir, locks: map[string]*sync.Mutex{}}, nil
}

func (p *pageRenderer) close() { os.RemoveAll(p.dir) }

func (p *pageRenderer) lock(name string) func() {
	p.mu.Lock()
	l := p.locks[name]
	if l == nil {
		l = new(sync.Mutex)
		p.locks[name] = l
	}
	p.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// source caches each viewed archive member under a generated path.
func (p *pageRenderer) source(n int, f File) (string, error) {
	if f.entry < 0 {
		return f.path, nil
	}
	out := filepath.Join(p.dir, fmt.Sprintf("file-%d.data", n))
	defer p.lock(out)()
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	tmp := out + ".tmp"
	w, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	if err := copyMember(w, f); err != nil {
		w.Close()
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	return out, os.Rename(tmp, out)
}

func copyMember(w io.Writer, f File) error {
	missing := errors.New("archive member unavailable")
	if input.IsTar(f.path) {
		src, err := os.Open(f.path)
		if err != nil {
			return err
		}
		defer src.Close()
		found := errors.New("found archive member")
		_, err = input.WalkTar(f.path, src, input.MaxArchiveEntries, func(i int, name string, r io.Reader) error {
			if i != f.entry {
				return nil
			}
			if name != f.member {
				return missing
			}
			if _, err := io.Copy(w, r); err != nil {
				return err
			}
			return found
		})
		if err == found {
			return nil
		}
		if err != nil {
			return err
		}
		return missing
	}
	z, err := zip.OpenReader(f.path)
	if err != nil {
		return err
	}
	defer z.Close()
	if f.entry >= len(z.File) || z.File[f.entry].Name != f.member {
		return missing
	}
	rc, err := z.File[f.entry].Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	const limit = 200 << 20
	size, err := io.Copy(w, io.LimitReader(rc, limit+1))
	if size > limit {
		return errors.New("archive member exceeds size limit")
	}
	return err
}

func (p *pageRenderer) recoveredPDF(n int) string {
	return filepath.Join(p.dir, fmt.Sprintf("file-%d-recovered.pdf", n))
}

func (p *pageRenderer) documentPDF(ctx context.Context, n int, f File, src string) (string, error) {
	out := filepath.Join(p.dir, fmt.Sprintf("file-%d-document.pdf", n))
	defer p.lock(out)()
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	dir, err := os.MkdirTemp(p.dir, "office-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	pdf, err := input.DocumentPDF(ctx, src, f.Name, dir)
	if err != nil {
		return "", err
	}
	return out, os.Rename(pdf, out)
}

func (p *pageRenderer) pageCount(ctx context.Context, n int, src string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, out, err := input.RunPoppler(ctx, src, p.recoveredPDF(n), func(path string) *exec.Cmd {
		return exec.CommandContext(ctx, "pdfinfo", path)
	})
	if errors.Is(err, exec.ErrNotFound) {
		return 0, errors.New("Install Poppler (pdfinfo and pdftoppm) to preview pages")
	}
	if err != nil {
		return 0, fmt.Errorf("pdfinfo: %w %s", err, strings.TrimSpace(string(out)))
	}
	m := pagesLine.FindSubmatch(out)
	if m == nil {
		return 0, errors.New("pdfinfo reported no page count")
	}
	return strconv.Atoi(string(m[1]))
}

// page renders one page (1-based) and returns the PNG path.
func (p *pageRenderer) page(ctx context.Context, n int, src string, page int) (string, error) {
	out := filepath.Join(p.dir, fmt.Sprintf("file-%d-page-%d", n, page))
	defer p.lock(out)()
	if _, err := os.Stat(out + ".png"); err == nil {
		return out + ".png", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	_, msg, err := input.RunPoppler(ctx, src, p.recoveredPDF(n), func(path string) *exec.Cmd {
		return exec.CommandContext(ctx, "pdftoppm", "-cropbox", "-f", strconv.Itoa(page), "-l", strconv.Itoa(page), "-r", renderDPI, "-png", "-singlefile", path, out)
	})
	if err != nil {
		os.Remove(out + ".png")
		return "", fmt.Errorf("pdftoppm: %w %s", err, strings.TrimSpace(string(msg)))
	}
	return out + ".png", nil
}

// servePages answers files/{n}/pages with the page count and
// files/{n}/pages/{p} with a rendered page image.
func (fs *Files) servePages(w http.ResponseWriter, r *http.Request, n int, rest string) {
	f := fs.files[n]
	if f.Kind != "pdf" && f.Kind != "document" {
		http.NotFound(w, r)
		return
	}
	var page int
	if rest != "" {
		var err error
		page, err = strconv.Atoi(rest)
		if err != nil || page < 1 || page > 2000 {
			http.NotFound(w, r)
			return
		}
	}
	src, err := fs.PDF(r.Context(), n)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	if rest == "" {
		count, err := fs.pages.pageCount(r.Context(), n, src)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"pages": count})
		return
	}
	png, err := fs.pages.page(r.Context(), n, src, page)
	if err != nil {
		http.Error(w, "could not render page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, png)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// PDF resolves only a file enumerated in this submission session, including archive members.
func (fs *Files) PDF(ctx context.Context, n int) (string, error) {
	if fs == nil || n < 0 || n >= len(fs.files) {
		return "", errors.New("unknown submission file")
	}
	f := fs.files[n]
	if f.Kind != "pdf" && f.Kind != "document" {
		return "", errors.New("choose a PDF or Office document")
	}
	src, err := fs.pages.source(n, f)
	if err == nil && f.Kind == "document" {
		return fs.pages.documentPDF(ctx, n, f, src)
	}
	if _, e := os.Stat(fs.pages.recoveredPDF(n)); e == nil && f.Kind == "pdf" {
		return fs.pages.recoveredPDF(n), nil
	}
	return src, err
}
func (fs *Files) servePDF(w http.ResponseWriter, r *http.Request, n int) {
	src, err := fs.PDF(r.Context(), n)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	http.ServeFile(w, r, src)
}
