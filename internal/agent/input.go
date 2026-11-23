package agent

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sirily11/ai-grader/internal/repository"
)

// Files are read into the request or rendered under generated filenames. Archive
// paths are labels only, never paths to create on the local filesystem.
const (
	maxInputBytes = 48 << 20
	maxTextBytes  = 1 << 20
	maxPages      = 80
	maxEntries    = 512
)

type input struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	Path string `json:"path,omitempty"`
}

type attachments struct {
	ctx                                     context.Context
	dir                                     string
	parts                                   []input
	unreadable                              []string
	bytesLeft, textLeft, pagesLeft, entries int
}

func submissionInputs(ctx context.Context, name, dir string) ([]input, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxInputBytes {
		return nil, fmt.Errorf("submission must be a regular file under %d MiB", maxInputBytes>>20)
	}
	a := attachments{ctx: ctx, dir: dir, bytesLeft: maxInputBytes, textLeft: maxTextBytes, pagesLeft: maxPages}
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		z, e := zip.NewReader(f, info.Size())
		if e != nil {
			return nil, e
		}
		if len(z.File) > maxEntries {
			return nil, fmt.Errorf("archive contains too many entries")
		}
		for _, entry := range z.File {
			if !entry.Mode().IsRegular() || ignoreEntry(entry.Name) {
				continue
			}
			r, e := entry.Open()
			if e != nil {
				return nil, e
			}
			err = a.add(entry.Name, r)
			r.Close()
			if err != nil {
				return nil, err
			}
		}
	case strings.HasSuffix(lower, ".tar"), strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"), strings.HasSuffix(lower, ".tar.bz2"):
		var r io.Reader = f
		if strings.HasSuffix(lower, ".gz") || strings.HasSuffix(lower, ".tgz") {
			g, e := gzip.NewReader(f)
			if e != nil {
				return nil, e
			}
			defer g.Close()
			r = g
		} else if strings.HasSuffix(lower, ".bz2") {
			r = bzip2.NewReader(f)
		}
		// Bound discarded data too, including padding and ignored members.
		limit := &io.LimitedReader{R: r, N: maxInputBytes + 1}
		t := tar.NewReader(limit)
		for {
			h, e := t.Next()
			if limit.N == 0 {
				return nil, errors.New("expanded archive exceeds size limit")
			}
			if e == io.EOF {
				break
			}
			if e != nil {
				return nil, e
			}
			a.entries++
			if a.entries > maxEntries {
				return nil, errors.New("archive contains too many entries")
			}
			if h.Typeflag != tar.TypeReg || ignoreEntry(h.Name) {
				continue
			}
			if err = a.add(h.Name, t); err != nil {
				return nil, err
			}
		}
	default:
		err = a.add(filepath.Base(name), f)
	}
	if err != nil {
		return nil, err
	}
	if len(a.parts) == 0 {
		return nil, errors.New("submission has no readable content")
	}
	if len(a.unreadable) > 0 {
		a.parts = append(a.parts, input{Type: "text", Text: fmt.Sprintf("Binary files omitted from the submission evidence: %q", a.unreadable)})
	}
	return a.parts, nil
}

func ignoreEntry(name string) bool {
	for _, part := range strings.Split(name, "/") {
		switch part {
		case "__MACOSX", ".git", "node_modules", ".DS_Store":
			return true
		}
		if strings.HasPrefix(part, "._") {
			return true
		}
	}
	return false
}

func (a *attachments) add(name string, r io.Reader) error {
	if err := a.ctx.Err(); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(r, int64(a.bytesLeft)+1))
	if err != nil {
		return fmt.Errorf("read %q: %w", name, err)
	}
	a.bytesLeft -= len(data)
	if a.bytesLeft < 0 {
		return errors.New("expanded submission exceeds size limit")
	}
	if len(data) == 0 {
		return nil
	}
	switch ext := strings.ToLower(path.Ext(name)); ext {
	case ".pdf", ".png", ".jpeg", ".jpg", ".webp":
		return a.addImages(name, ext, data)
	default:
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			a.unreadable = append(a.unreadable, name)
			return nil
		}
		a.textLeft -= len(data)
		if a.textLeft < 0 {
			return errors.New("submission exceeds the 1 MiB text limit")
		}
		a.parts = append(a.parts, input{Type: "text", Text: fmt.Sprintf("Submission file %q:\n%s", name, data)})
		return nil
	}
}

func (a *attachments) addImages(label, ext string, data []byte) error {
	if a.pagesLeft == 0 {
		return errors.New("submission exceeds the 80 page/image limit")
	}
	stem := filepath.Join(a.dir, fmt.Sprintf("attachment-%d", len(a.parts)))
	name := stem + ext
	if err := os.WriteFile(name, data, 0600); err != nil {
		return err
	}
	images := []string{name}
	caption := fmt.Sprintf("Submission file %q, in page order:", label)
	if ext == ".pdf" {
		// Include one page past the available budget so excess pages fail visibly.
		cmd := exec.CommandContext(a.ctx, "pdftoppm", "-f", "1", "-l", fmt.Sprint(a.pagesLeft+1), "-scale-to", "1600", "-jpeg", name, stem)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("render PDF %q with pdftoppm (Poppler): %w %s", label, err, strings.TrimSpace(string(out)))
		}
		// pdftoppm zero-pads page numbers to the same width.
		entries, err := os.ReadDir(a.dir)
		if err != nil {
			return err
		}
		images = nil
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), filepath.Base(stem)+"-") && strings.HasSuffix(entry.Name(), ".jpg") {
				images = append(images, filepath.Join(a.dir, entry.Name()))
			}
		}
		if len(images) == 0 {
			return fmt.Errorf("no pages rendered from %q", label)
		}
		if links := pdfLinks(a.ctx, name); len(links) > 0 {
			caption += "\nSubmitted GitHub links:\n" + strings.Join(links, "\n")
		}
	}
	a.pagesLeft -= len(images)
	if a.pagesLeft < 0 {
		return errors.New("submission exceeds the 80 page/image limit")
	}
	a.textLeft -= len(caption)
	if a.textLeft < 0 {
		return errors.New("submission exceeds the 1 MiB text limit")
	}
	a.parts = append(a.parts, input{Type: "text", Text: caption})
	for _, img := range images {
		a.parts = append(a.parts, input{Type: "localImage", Path: img})
	}
	return nil
}

// Page images preserve layout, while annotations can contain a repository URL
// behind link text such as "project source". Extract both annotations and text.
func pdfLinks(ctx context.Context, name string) []string {
	var links []string
	for _, args := range [][]string{{"pdfinfo", "-url", name}, {"pdftotext", name, "-"}} {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		out, err := cmd.StdoutPipe()
		if err != nil {
			continue
		}
		if err := cmd.Start(); err != nil {
			out.Close()
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(out, maxTextBytes))
		out.Close()
		cmd.Wait()
		links = append(links, repository.Links(string(data))...)
	}
	slices.Sort(links)
	return slices.Compact(links)
}
