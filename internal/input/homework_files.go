package input

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
)

// IsHomeworkFilename reports whether the name matches a supported homework file.
func IsHomeworkFilename(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".yaml", ".yml", ".json":
		return true
	}
	return false
}

// HomeworkFiles finds valid rubric documents in the directory tree. WalkDir
// does not follow symlinks, so a linked directory cannot expand the search.
func HomeworkFiles(ctx context.Context, dir string) ([]HomeworkFile, error) {
	var files []HomeworkFile
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path != dir && (errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist)) {
				return nil
			}
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != dir && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "__MACOSX") {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() && !strings.HasPrefix(name, ".") && IsHomeworkFilename(name) {
			if file, err := OpenHomework(path); err == nil {
				files = append(files, file)
			}
		}
		return nil
	})
	return files, err
}
