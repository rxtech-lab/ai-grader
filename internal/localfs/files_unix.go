//go:build !windows

package localfs

import (
	"errors"
	"os"
)

func Private(path string, info os.FileInfo) bool { return info.Mode().Perm()&0077 == 0 }

func EnsureDirectory(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || !Private(path, info) {
		return errors.New("use a private application-support directory (mode 0700)")
	}
	return nil
}
func SyncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
func Replace(from, to string) error { return os.Rename(from, to) }
