//go:build !windows

package storage

import "golang.org/x/sys/unix"

func canWrite(path string, directory bool) bool {
	mode := uint32(unix.W_OK)
	if directory {
		mode |= unix.X_OK
	}
	return unix.Access(path, mode) == nil
}
