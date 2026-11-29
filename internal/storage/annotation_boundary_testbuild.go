//go:build grader_fault_test

package storage

import (
	"os"
	"path/filepath"
	"strings"
)

// Compiled only into the disposable desktop verification service.
func annotationBoundary(stage string) {
	dir := os.Getenv("GRADER_PROBE_DIR")
	if dir == "" {
		return
	}
	path := filepath.Join(dir, "crash-at")
	if b, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(b)) == stage {
		if os.Remove(path) == nil {
			os.Exit(87)
		}
	}
}
