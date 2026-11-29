package storage

import "golang.org/x/sys/windows"

func canWrite(path string, directory bool) bool {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	access, flags := uint32(windows.GENERIC_WRITE), uint32(windows.FILE_ATTRIBUTE_NORMAL)
	if directory {
		access = windows.FILE_WRITE_DATA | windows.FILE_TRAVERSE
		flags = windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	h, err := windows.CreateFile(p, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}
