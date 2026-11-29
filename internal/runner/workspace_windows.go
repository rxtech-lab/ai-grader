package runner

import (
	"errors"
	"fmt"
	"github.com/sirily11/ai-grader/internal/localfs"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
)

func removeWorkspace(parent, id string) error {
	if !resourceID.MatchString(id) {
		return errors.New("invalid workspace identity")
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(id)
}
func privateDir(path string) error { return localfs.EnsureDirectory(path) }
func openCatalogFile(path string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_ALWAYS, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &info); err != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		windows.CloseHandle(h)
		return nil, errors.New("choose a regular catalog or lock file")
	}
	return os.NewFile(uintptr(h), path), nil
}
func installationLock(dir string) (*os.File, error) {
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	file, err := openCatalogFile(filepath.Join(dir, "owner.lock"))
	if err != nil {
		return nil, err
	}
	if err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{}); err != nil {
		file.Close()
		return nil, fmt.Errorf("another Grader service owns this installation or its lock is unavailable: %w", err)
	}
	return file, nil
}
