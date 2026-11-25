package input

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// GroupReference resolves a local reference before submission discovery so the
// same file can be excluded from a folder or glob. URLs are fetched at grading.
func GroupReference(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if strings.Contains(value, "://") {
		u, err := url.Parse(value)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return "", errors.New("choose a local group reference file or a direct HTTPS link")
		}
		return value, nil
	}
	name, err := ExpandHome(value)
	if err != nil {
		return "", err
	}
	name, err = filepath.Abs(name)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("choose a file containing group information")
	}
	return name, nil
}
