//go:build !windows

package vault

import "os"

func makePublic(path string) error { return os.Chmod(path, 0644) }
