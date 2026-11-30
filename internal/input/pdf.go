package input

import (
	"bytes"
	"context"
	_ "embed" // import enables the go:embed directive for the PDF preview helper.
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// PDFLib is the bundled pdf-lib 1.17.1 (MIT) used for catalog recovery and annotated downloads.
//
//go:embed third_party/pdf-lib/pdf-lib.min.js
var PDFLib string

//go:embed recover_pdf.cjs
var recoverPDFScript string

// RunPoppler retries a missing page catalog against a private, recovered PDF.
// The returned path is the document Poppler actually read. Callers supply a
// cache path unique to the upload inside their temporary working directory.
func RunPoppler(ctx context.Context, source, recovered string, command func(string) *exec.Cmd) (string, []byte, error) {
	run := func(path string) ([]byte, error) {
		out, err := command(path).CombinedOutput()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return out, err
	}
	if _, err := os.Stat(recovered); err == nil {
		out, err := run(recovered)
		return recovered, out, err
	}
	out, err := run(source)
	if err == nil || !bytes.Contains(out, []byte("Couldn't read page catalog")) {
		return source, out, err
	}

	// Page requests can arrive concurrently. Publish only a fully written copy
	// that succeeded with the same Poppler command that rejected the original.
	dir, err := os.MkdirTemp(filepath.Dir(recovered), "pdf-catalog-*")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "recovered.pdf")
	if err := recoverPDFCatalog(ctx, source, tmp); err != nil {
		return "", out, fmt.Errorf("could not recover the PDF page catalog: %w", err)
	}
	out, err = run(tmp)
	if err != nil {
		return "", out, fmt.Errorf("read recovered PDF: %w", err)
	}
	if err := os.Rename(tmp, recovered); err != nil {
		return "", nil, err
	}
	return recovered, out, nil
}

func recoverPDFCatalog(ctx context.Context, source, dest string) error {
	source, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxArchiveBytes {
		return fmt.Errorf("PDF recovery requires a regular file up to %d MiB", MaxArchiveBytes>>20)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	bin, err := exec.LookPath("node")
	args := []string{"--input-type=commonjs", "-", source, filepath.Base(dest)}
	if err != nil {
		bin, err = exec.LookPath("bun")
		if err != nil {
			return errors.New("install Node.js or Bun for automatic recovery, or re-export this submission as a PDF")
		}
		args = []string{"run", "-", source, filepath.Base(dest)}
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = filepath.Dir(dest)
	cmd.Stdin = io.MultiReader(strings.NewReader(PDFLib), strings.NewReader("\n"), strings.NewReader(recoverPDFScript))
	if msg, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %s", err, bytes.TrimSpace(msg))
	}
	return nil
}
