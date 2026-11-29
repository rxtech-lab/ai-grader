// Package input reads homework specifications and discovers student hand-ins.
package input

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
	"gopkg.in/yaml.v3"
)

// ExpandHome resolves a leading home-directory marker in a path.
func ExpandHome(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/")), nil
	}
	return path, nil
}

// ReadHomework reads and parses a homework file.
func ReadHomework(path string) (grader.Homework, error) {
	file, err := OpenHomework(path)
	return file.Homework, err
}

// HomeworkFile contains a parsed homework and its source information.
type HomeworkFile struct {
	Path     string
	Text     string
	Homework grader.Homework
}

// OpenHomework reads a homework file and preserves its path and text.
func OpenHomework(path string) (HomeworkFile, error) {
	path, err := ExpandHome(path)
	if err != nil {
		return HomeworkFile{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return HomeworkFile{}, err
	}
	hw, err := ParseHomework(path, string(data))
	return HomeworkFile{Path: path, Text: string(data), Homework: hw}, err
}

// ParseHomework parses the provided text and uses the path for file context.
func ParseHomework(path, text string) (grader.Homework, error) {
	var h grader.Homework
	data := []byte(text)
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
		var err error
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

// Replace the source only after the complete edit has been written. Follow a
// symlink to preserve the link itself.
func (f HomeworkFile) saveText(text string, expected grader.Homework) (HomeworkFile, error) {
	hw, err := ParseHomework(f.Path, text)
	if err != nil {
		return f, err
	}
	actual, err := json.Marshal(hw)
	if err != nil {
		return f, err
	}
	want, err := json.Marshal(expected)
	if err != nil {
		return f, err
	}
	if !bytes.Equal(actual, want) {
		return f, errors.New("the saved format could not represent this rubric edit")
	}
	path, err := filepath.EvalSymlinks(f.Path)
	if err != nil {
		return f, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return f, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".rubric-*")
	if err != nil {
		return f, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(text); err != nil {
		tmp.Close()
		return f, err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		tmp.Close()
		return f, err
	}
	if err := tmp.Close(); err != nil {
		return f, err
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return f, err
	}
	if string(current) != f.Text {
		return f, errors.New("the spec has changed on disk; reopen it before saving")
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return f, err
	}
	return HomeworkFile{Path: f.Path, Text: text, Homework: hw}, nil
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

// Submissions groups uploads by student and keeps numbered attempts newest first.
func Submissions(path string) ([]grader.Submission, error) {
	return discover(path, nil, nil)
}

// GroupSubmissions also accepts team-named files. Instructor references and
// the homework spec can live in the same directory without entering the queue.
func GroupSubmissions(path string, class roster.Class, exclude ...string) ([]grader.Submission, error) {
	accounts := map[string]bool{}
	for _, member := range class.Members {
		if member.ID != "" {
			accounts[member.ID] = true
		}
	}
	for id := range class.Aliases {
		accounts[id] = true
	}
	for id := range class.Matches {
		accounts[id] = true
	}
	return discover(path, accounts, exclude)
}

func discover(path string, groupAccounts map[string]bool, exclude []string) ([]grader.Submission, error) {
	if path == "" {
		return nil, errors.New("enter a submissions directory or glob")
	}
	path, err := ExpandHome(path)
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	var files []string
	attemptRoot := abs
	info, statErr := os.Stat(abs)
	switch {
	case statErr == nil && info.IsDir():
		err := fs.WalkDir(os.DirFS(abs), ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if name != "." && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "__MACOSX") {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if entry.Type().IsRegular() {
				files = append(files, filepath.Join(abs, name))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	case statErr == nil && info.Mode().IsRegular():
		files = []string{abs}
		attemptRoot = filepath.Dir(abs)
	case os.IsNotExist(statErr) && strings.ContainsAny(abs, "*?[]{"):
		attemptRoot = filepath.Dir(abs[:strings.IndexAny(abs, "*?[]{")])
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
	excluded := map[string]bool{}
	for _, name := range exclude {
		if name != "" {
			p, err := filepath.Abs(name)
			if err != nil {
				return nil, err
			}
			excluded[p] = true
		}
	}
	type handIn struct {
		student  grader.Student
		attempts map[int]*grader.SubmissionAttempt
	}
	byID := make(map[string]*handIn)
	var handIns []*handIn
	for _, file := range files {
		if excluded[file] {
			continue
		}
		entry, err := os.Lstat(file)
		if err != nil {
			return nil, err
		}
		if !entry.Mode().IsRegular() {
			continue
		}
		base := filepath.Base(file)
		if groupAccounts != nil && info != nil && info.IsDir() {
			// A local gradebook and its SQLite sidecars may sit beside the hand-ins.
			ext, _, _ := strings.Cut(strings.ToLower(filepath.Ext(base)), "-")
			switch ext {
			case ".db", ".sqlite", ".sqlite3":
				continue
			}
		}
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		if strings.HasSuffix(strings.ToLower(base), ".tar.gz") || strings.HasSuffix(strings.ToLower(base), ".tar.bz2") {
			stem = strings.TrimSuffix(stem, filepath.Ext(stem))
		}
		parts := strings.SplitN(stem, "_", 4)
		var student grader.Student
		late := false
		if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			if groupAccounts == nil {
				if info != nil && info.IsDir() && !strings.EqualFold(filepath.Ext(base), ".pdf") {
					continue // Ignore unrelated files such as README.txt in an LMS directory.
				}
				return nil, fmt.Errorf("%q must be named Name_StudentID.ext (an underscore suffix is optional)", base)
			}
		} else {
			student = grader.Student{Name: parts[0], ID: parts[1]}
			// Canvas inserts LATE before its numeric user ID. Keep the ID as
			// text, including leading zeroes, when combining uploads.
			if parts[1] == grader.CanvasLateMarker && len(parts) >= 3 && parts[2] != "" && strings.Trim(parts[2], "0123456789") == "" {
				student.ID, late = parts[2], true
			}
		}
		id := student.ID
		number := 0
		if groupAccounts == nil {
			number = submissionAttemptNumber(attemptRoot, file)
		}
		// Team filenames may freely contain underscores. Only combine separate
		// group uploads when the account is known to the attached class.
		combine := groupAccounts == nil || groupAccounts[id]
		if groupAccounts != nil {
			id = student.Name + "\x00" + id
		}
		handInEntry := byID[id]
		if handInEntry == nil {
			handInEntry = &handIn{student: student, attempts: make(map[int]*grader.SubmissionAttempt)}
			handIns = append(handIns, handInEntry)
			if combine {
				byID[id] = handInEntry
			}
		}
		attempt := handInEntry.attempts[number]
		if attempt == nil {
			attempt = &grader.SubmissionAttempt{Number: number}
			handInEntry.attempts[number] = attempt
		}
		attempt.Paths = append(attempt.Paths, file)
		attempt.CanvasLate = attempt.CanvasLate || late
		if modified := entry.ModTime(); modified.After(attempt.ModifiedAt) {
			attempt.ModifiedAt = modified
		}
	}
	if len(handIns) == 0 {
		return nil, fmt.Errorf("no submissions found for %q", path)
	}
	subs := make([]grader.Submission, 0, len(handIns))
	for _, handInEntry := range handIns {
		attempts := make([]grader.SubmissionAttempt, 0, len(handInEntry.attempts))
		for _, attempt := range handInEntry.attempts {
			attempts = append(attempts, *attempt)
		}
		sort.Slice(attempts, func(i, j int) bool { return attempts[i].Number > attempts[j].Number })
		latest := attempts[0]
		subs = append(subs, grader.Submission{Student: handInEntry.student, Path: latest.Paths[0], AdditionalPaths: latest.Paths[1:],
			CanvasLate: latest.CanvasLate, AttemptNumber: latest.Number, ModifiedAt: latest.ModifiedAt, EarlierAttempts: attempts[1:]})
	}
	return subs, nil
}

// A Canvas file ID identifies an attachment. A numbered folder identifies the
// attempt so several attachments can stay together even if their times differ.
func submissionAttemptNumber(root, file string) int {
	path, err := filepath.Rel(root, file)
	if err != nil || !filepath.IsLocal(path) {
		return 0
	}
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		if suffix, ok := strings.CutPrefix(filepath.Base(dir), "attempt-"); ok {
			if n, err := strconv.Atoi(suffix); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}
