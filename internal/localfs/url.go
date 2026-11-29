package localfs

import (
	"net/url"
	"path/filepath"
)

// FileURL converts an absolute native path to a file URI for SQLite or LibreOffice.
func FileURL(path string) *url.URL {
	path = filepath.ToSlash(path)
	if len(path) >= 3 && path[1] == ':' && path[2] == '/' {
		path = "/" + path
	}
	return &url.URL{Scheme: "file", Path: path}
}
