package input

import (
	"archive/tar"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"io"
	"strings"
)

// MaxArchiveBytes caps the expanded archive stream, including padding.
const MaxArchiveBytes = 48 << 20

// MaxArchiveEntries caps the number of entries read from an archive.
const MaxArchiveEntries = 512

// IsTar reports whether a filename has a supported tar archive suffix.
func IsTar(name string) bool {
	name = strings.ToLower(name)
	return strings.HasSuffix(name, ".tar") || strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tgz") || strings.HasSuffix(name, ".tar.bz2")
}

// WalkTar reads regular entries in hand-in order. Padding and skipped entries
// count toward the expanded size limit. Archive names are used only as labels.
func WalkTar(name string, src io.Reader, remaining int, visit func(int, string, io.Reader) error) (int, error) {
	name = strings.ToLower(name)
	switch {
	case strings.HasSuffix(name, ".gz"), strings.HasSuffix(name, ".tgz"):
		z, err := gzip.NewReader(src)
		if err != nil {
			return 0, err
		}
		defer z.Close()
		src = z
	case strings.HasSuffix(name, ".bz2"):
		src = bzip2.NewReader(src)
	}
	limit := &io.LimitedReader{R: src, N: MaxArchiveBytes + 1}
	reader := tar.NewReader(limit)
	for i := 0; ; i++ {
		h, err := reader.Next()
		if limit.N == 0 {
			return i, errors.New("expanded archive exceeds size limit")
		}
		if err == io.EOF {
			return i, nil
		}
		if err != nil {
			return i, err
		}
		if i >= remaining {
			return i, errors.New("submission contains too many archive entries")
		}
		if h.Typeflag == tar.TypeReg && !IgnoreArchiveEntry(h.Name) {
			if err := visit(i, h.Name, reader); err != nil {
				return i + 1, err
			}
		}
	}
}

// IgnoreArchiveEntry reports whether an archive member contains ignorable metadata.
func IgnoreArchiveEntry(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if part == "__MACOSX" || part == ".DS_Store" || part == ".git" || part == "node_modules" || strings.HasPrefix(part, "._") {
			return true
		}
	}
	return false
}
