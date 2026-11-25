package agent

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Only the reference explicitly supplied by the instructor is downloaded.
// Keep remote bytes under the same limits and archive reader as local files.
func (a *attachments) readReference(ref string) error {
	if !strings.HasPrefix(ref, "https://") {
		return a.readUpload(ref, filepath.Base(ref))
	}
	req, err := http.NewRequestWithContext(a.ctx, http.MethodGet, ref, nil)
	if err != nil || req.URL.User != nil {
		return errors.New("invalid group reference URL")
	}
	client := http.Client{Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.User != nil || len(via) >= 10 {
			return errors.New("unsupported group reference redirect")
		}
		return nil
	}}
	response, err := client.Do(req)
	if err != nil {
		if a.ctx.Err() != nil {
			return a.ctx.Err()
		}
		return fmt.Errorf("could not download the group reference from %s", req.URL.Hostname())
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("group reference download returned HTTP %d", response.StatusCode)
	}
	file, err := os.CreateTemp(a.dir, "group-reference-*")
	if err != nil {
		return err
	}
	defer file.Close()
	n, err := io.Copy(file, io.LimitReader(response.Body, maxInputBytes+1))
	if err != nil {
		return err
	}
	if n > maxInputBytes {
		return errors.New("group reference exceeds the 48 MiB file limit")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	label := path.Base(req.URL.Path)
	if label == "" || label == "." || label == "/" {
		label = "group-reference"
	}
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	switch mediaType {
	case "application/pdf":
		if !strings.HasSuffix(strings.ToLower(label), ".pdf") {
			label += ".pdf"
		}
	case "application/zip", "application/x-zip-compressed":
		if !strings.HasSuffix(strings.ToLower(label), ".zip") {
			label += ".zip"
		}
	}
	return a.readFile(label, file)
}
