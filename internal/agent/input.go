package agent

import (
	"archive/zip"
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

	"github.com/sirily11/ai-grader/internal/grader"
	handin "github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/repository"
)

// Files are read into the request or rendered under generated filenames. Archive
// paths are labels only, never paths to create on the local filesystem.
const (
	maxInputBytes = handin.MaxArchiveBytes
	maxTextBytes  = 1 << 20
	maxPages      = 80
	maxEntries    = handin.MaxArchiveEntries
)

type input struct {
	Type            string `json:"type"`
	Text            string `json:"text,omitempty"`
	Path            string `json:"path,omitempty"`
	pdfText         string // Page text for clients that cannot receive images.
	pdfTextOverflow bool
	file            string // Submission evidence only; never serialized into protocol inputs.
	source          annotationSource
	submitted       bool // Limit repository tools to URLs from the hand-in.
}

type attachments struct {
	ctx                                     context.Context
	dir                                     string
	label                                   string
	parts                                   []input
	unreadable                              []string
	pdfTextBytes                            int
	bytesLeft, textLeft, pagesLeft, entries int
}

func submissionInputs(ctx context.Context, files []string, dir string, references ...string) ([]input, error) {
	a := attachments{ctx: ctx, dir: dir, label: "Submission file", bytesLeft: maxInputBytes, textLeft: maxTextBytes, pagesLeft: maxPages}
	labels := grader.UploadLabels(files)
	for i, name := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := a.readUpload(name, labels[i]); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
		}
	}
	if len(a.parts) == 0 {
		return nil, errors.New("submission has no readable content")
	}
	if len(a.unreadable) > 0 {
		a.parts = append(a.parts, input{Type: "text", Text: fmt.Sprintf("Binary files omitted from the submission evidence: %q", a.unreadable)})
	}
	for i := range a.parts {
		a.parts[i].submitted = true
	}
	a.label = "Instructor group reference"
	for _, ref := range references {
		if ref == "" {
			continue
		}
		start := len(a.parts)
		if err := a.readReference(ref); err != nil {
			return nil, fmt.Errorf("read group reference: %w", err)
		}
		if start == len(a.parts) {
			return nil, errors.New("group reference has no readable content")
		}
	}
	return a.parts, nil
}

func (a *attachments) readUpload(name, label string) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	return a.readFile(label, f)
}

func (a *attachments) readFile(name string, f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > maxInputBytes {
		return fmt.Errorf("submission must be a regular file under %d MiB", maxInputBytes>>20)
	}
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		z, e := zip.NewReader(f, info.Size())
		if e != nil {
			return e
		}
		a.entries += len(z.File)
		if a.entries > maxEntries {
			return errors.New("submission contains too many archive entries")
		}
		for _, entry := range z.File {
			if !entry.Mode().IsRegular() || handin.IgnoreArchiveEntry(entry.Name) {
				continue
			}
			r, e := entry.Open()
			if e != nil {
				return e
			}
			err = a.add(name+"/"+entry.Name, r)
			r.Close()
			if err != nil {
				return err
			}
		}
	case handin.IsTar(lower):
		var count int
		count, err = handin.WalkTar(lower, f, maxEntries-a.entries, func(_ int, entry string, data io.Reader) error {
			return a.add(name+"/"+entry, data)
		})
		a.entries += count
	default:
		err = a.add(name, f)
	}
	return err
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
		if handin.IsDocument(name) {
			return a.addDocument(name, data)
		}
		content, ok := handin.PlainText(data)
		if !ok {
			a.unreadable = append(a.unreadable, name)
			return nil
		}
		a.textLeft -= len(data)
		if a.textLeft < 0 {
			return errors.New("submission exceeds the 1 MiB text limit")
		}
		a.addText(name, "", content, handin.IsText(name))
		return nil
	}
}

// addDocument sends office documents as extracted text plus their embedded
// pictures, since screenshots in a report are often graded evidence.
func (a *attachments) addDocument(name string, data []byte) error {
	text, err := handin.DocumentText(a.ctx, name, data)
	if err != nil || text == "" {
		a.unreadable = append(a.unreadable, name)
		return nil
	}
	a.textLeft -= len(text)
	if a.textLeft < 0 {
		return errors.New("submission exceeds the 1 MiB text limit")
	}
	a.addText(name, " (text extracted from the document)", text, true)
	for _, img := range handin.DocumentImages(name, data, a.pagesLeft) {
		if err := a.addImages(name+"/"+img.Name, img.Ext, img.Data); err != nil {
			return err
		}
	}
	return nil
}

func (a *attachments) addText(name, caption, text string, annotatable bool) {
	part := input{Type: "text", Text: fmt.Sprintf("%s %q%s:\n%s", a.label, name, caption, text)}
	if annotatable && text != "" && a.label == "Submission file" {
		part.file, part.source.text = name, text
	}
	a.parts = append(a.parts, part)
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
	var pages []string
	caption := fmt.Sprintf("%s %q, in page order:", a.label, label)
	if ext == ".pdf" {
		// Include one page past the available budget so excess pages fail visibly.
		source, out, err := handin.RunPoppler(a.ctx, name, stem+"-recovered.pdf", func(src string) *exec.Cmd {
			return exec.CommandContext(a.ctx, "pdftoppm", "-cropbox", "-f", "1", "-l", fmt.Sprint(a.pagesLeft+1), "-scale-to", "1600", "-jpeg", src, stem)
		})
		if err != nil {
			return fmt.Errorf("render PDF %q with pdftoppm (Poppler): %w %s", label, err, strings.TrimSpace(string(out)))
		}
		name = source // Links and annotation coordinates must use the same pages.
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
		links, text := pdfContents(a.ctx, name)
		if len(links) > 0 {
			caption += "\nSubmitted GitHub links:\n" + strings.Join(links, "\n")
		}
		// Only a text-only client needs the extracted pages. Keep their
		// aggregate size bounded without rejecting valid image inputs.
		a.pdfTextBytes += len(text)
		if a.pdfTextBytes <= maxTextBytes {
			pages = strings.SplitN(text, "\f", len(images)+1)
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
	part := input{Type: "text", Text: caption, pdfTextOverflow: a.pdfTextBytes > maxTextBytes}
	if ext == ".pdf" && a.label == "Submission file" {
		part.file, part.source.pdf = label, &pdfEvidence{source: name, images: images, pages: map[int][]pdfWord{}}
	}
	a.parts = append(a.parts, part)
	for i, img := range images {
		page := input{Type: "localImage", Path: img}
		if i < len(pages) && strings.TrimSpace(pages[i]) != "" {
			page.pdfText = fmt.Sprintf("Page %d (extracted PDF text, images omitted):\n%s", i+1, pages[i])
		}
		a.parts = append(a.parts, page)
	}
	return nil
}

// Page images preserve layout, while annotations can contain a repository URL
// behind link text such as "project source". Extract both annotations and text.
func pdfContents(ctx context.Context, name string) ([]string, string) {
	var links []string
	var text string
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
		data, _ := io.ReadAll(io.LimitReader(out, maxTextBytes+1))
		out.Close()
		cmd.Wait()
		contents := string(data)
		links = append(links, repository.Links(contents)...)
		if args[0] == "pdftotext" {
			text = contents
		}
	}
	slices.Sort(links)
	return slices.Compact(links), text
}
