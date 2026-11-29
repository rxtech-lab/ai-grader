//go:build !windows

package runner

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Remove only the directory entry named by a verified resource ID, through
// directory descriptors. The container has already been removed. A symlink
// anywhere in the tree is unlinked as an entry, including at the root.
func removeWorkspace(parent, id string) error {
	if !resourceID.MatchString(id) {
		return errors.New("invalid workspace identity")
	}
	fd, err := unix.Open(parent, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if err := removeAt(fd, id); err != nil {
		return err
	}
	var st unix.Stat_t
	if err := unix.Fstatat(fd, id, &st, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("removed workspace is still present or inaccessible: %v", err)
	}
	return unix.Fsync(fd)
}

func removeAt(parent int, name string) error {
	var st unix.Stat_t
	if err := unix.Fstatat(parent, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return err
	}
	if (st.Mode & unix.S_IFMT) != unix.S_IFDIR {
		return unix.Unlinkat(parent, name, 0)
	}
	if st.Mode&0700 != 0700 {
		if err := unix.Fchmodat(parent, name, 0700, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return fmt.Errorf("unlock workspace directory: %w", err)
		}
	}
	fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	dir := os.NewFile(uintptr(fd), name)
	defer dir.Close()
	for {
		entries, err := dir.ReadDir(128)
		for _, entry := range entries {
			if err := removeAt(fd, entry.Name()); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	return unix.Unlinkat(parent, name, unix.AT_REMOVEDIR)
}

// Open only actual private directories owned by this user.
func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if int(stat.Uid) != os.Getuid() {
		return errors.New("sandbox directory belongs to another OS user")
	}
	if err := unix.Fchmod(fd, 0700); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

func installationLock(dir string) (*os.File, error) {
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "owner.lock"), os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("another Grader service owns this installation or its lock is unavailable: %w", err)
	}
	return lock, nil
}

func openCatalogFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0600)
}
