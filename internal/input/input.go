// Package input reads homework specifications and discovers student hand-ins.
package input

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/sirily11/ai-grader/internal/grader"
	"gopkg.in/yaml.v3"
)

func expandHome(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/")), nil
	}
	return path, nil
}

func ReadHomework(path string) (grader.Homework, error) {
	var h grader.Homework
	path, err := expandHome(path)
	if err != nil {
		return h, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return h, err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		var spec map[string]any
		if err := decoder.Decode(&spec); err != nil {
			return h, err
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return h, errors.New("expected one YAML document per homework")
		}
		data, err = json.Marshal(spec)
		if err != nil {
			return h, err
		}
	case ".json":
	default:
		return h, errors.New("choose a .yaml, .yml, or .json homework spec")
	}

	if err := json.Unmarshal(data, &h); err != nil {
		return h, err
	}
	// A missing total would otherwise decode as a valid zero-point rubric.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return h, err
	}
	if err := requiredFields(fields, true); err != nil {
		return h, err
	}
	return h, h.Validate()
}

func requiredFields(fields map[string]json.RawMessage, homework bool) error {
	keys := []string{"title", "description", "totalPoints"}
	if homework {
		keys = append(keys, "id", "questions")
	}
	for _, k := range keys {
		if len(fields[k]) == 0 || string(fields[k]) == "null" {
			return fmt.Errorf("missing required field %q", k)
		}
	}
	if fields["questions"] != nil {
		var questions []map[string]json.RawMessage
		if err := json.Unmarshal(fields["questions"], &questions); err != nil {
			return err
		}
		for i, q := range questions {
			if err := requiredFields(q, false); err != nil {
				return fmt.Errorf("question %d: %w", i+1, err)
			}
		}
	}
	return nil
}

// Submissions accepts a directory (PDFs recursively), a glob, or a single file.
// The first two underscore-delimited components identify a student. LMS suffixes
// after the student ID do not change their identity.
func Submissions(path string) ([]grader.Submission, error) {
	if path == "" {
		return nil, errors.New("enter a submissions directory or glob")
	}
	path, err := expandHome(path)
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	var files []string
	info, statErr := os.Stat(abs)
	switch {
	case statErr == nil && info.IsDir():
		matches, err := doublestar.Glob(os.DirFS(abs), "**/*.[pP][dD][fF]", doublestar.WithFilesOnly(), doublestar.WithNoFollow(), doublestar.WithFailOnIOErrors())
		if err != nil {
			return nil, err
		}
		for _, m := range matches {
			files = append(files, filepath.Join(abs, m))
		}
	case statErr == nil && info.Mode().IsRegular():
		files = []string{abs}
	case os.IsNotExist(statErr) && strings.ContainsAny(abs, "*?[]{"):
		files, err = doublestar.FilepathGlob(abs, doublestar.WithFilesOnly(), doublestar.WithNoFollow(), doublestar.WithFailOnIOErrors())
		if err != nil {
			return nil, err
		}
	case statErr != nil:
		return nil, statErr
	default:
		return nil, fmt.Errorf("expected a file or directory: %s", path)
	}
	sort.Strings(files)
	seen := make(map[string]string)
	var subs []grader.Submission
	for _, file := range files {
		entry, err := os.Lstat(file)
		if err != nil {
			return nil, err
		}
		if !entry.Mode().IsRegular() {
			continue
		}
		base := filepath.Base(file)
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		if strings.HasSuffix(strings.ToLower(base), ".tar.gz") || strings.HasSuffix(strings.ToLower(base), ".tar.bz2") {
			stem = strings.TrimSuffix(stem, filepath.Ext(stem))
		}
		parts := strings.SplitN(stem, "_", 3)
		if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return nil, fmt.Errorf("%q must be named Name_StudentID.ext (an underscore suffix is optional)", base)
		}
		id := parts[1]
		if prev, ok := seen[id]; ok {
			return nil, fmt.Errorf("student %s has two submissions: %s and %s; narrow the glob", id, prev, file)
		}
		seen[id] = file
		subs = append(subs, grader.Submission{Student: grader.Student{Name: parts[0], ID: id}, Path: file})
	}
	if len(subs) == 0 {
		return nil, fmt.Errorf("no submissions found for %q", path)
	}
	return subs, nil
}
