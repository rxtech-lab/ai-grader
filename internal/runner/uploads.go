package runner

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
)

// StageUploads copies regular uploads into a fresh attempt. Archive contents
// remain inside their original upload and can be inspected in the sandbox.
func (h *Handle) StageUploads(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	file, err := os.CreateTemp("", "grader-uploads-*.tar")
	if err != nil {
		return errors.New("could not prepare the submission uploads")
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := packUploads(ctx, file, paths); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return errors.New("could not open the prepared submission uploads")
	}
	_, err = h.Exec(ctx, []string{"/usr/bin/tar", "--extract", "--file=-", "--no-same-owner", "--no-same-permissions"}, file)
	if err != nil {
		return fmt.Errorf("stage the submission in the grading container: %w", err)
	}
	return nil
}

func packUploads(ctx context.Context, dst io.Writer, paths []string) error {
	tw := tar.NewWriter(dst)
	names := grader.UploadLabels(paths)
	remaining := int64(input.MaxArchiveBytes)
	for i, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
			return errors.New("the submission has an invalid upload name")
		}
		size, err := packUpload(tw, paths[i], name, remaining)
		if err != nil {
			return fmt.Errorf("stage upload %q: %w", name, err)
		}
		remaining -= size
	}
	return tw.Close()
}

func packUpload(tw *tar.Writer, path, name string, remaining int64) (int64, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return 0, errors.New("expected a regular upload file")
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, errors.New("could not open the upload")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return 0, errors.New("the upload changed while opening it")
	}
	size := opened.Size()
	if size > remaining {
		return 0, errors.New("uploads exceed the 48 MiB workspace transfer limit")
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: size, Typeflag: tar.TypeReg}); err != nil {
		return 0, err
	}
	_, err = io.CopyN(tw, file, size)
	return size, err
}
