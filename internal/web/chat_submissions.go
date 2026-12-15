package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
)

type individualUpload struct {
	Student  grader.Student `json:"student"`
	RosterID string         `json:"rosterId"`
	Path     string         `json:"-"`
}

func (s *Server) chatSubmissionTool(files []agent.ChatAttachment) agent.ChatTool {
	return agent.ChatTool{
		Name:        agent.AddSubmissionFileToolName,
		Description: "Add one file from the instructor's current message to one student's individual homework submission. Use get_class to find the exact student ID. This appends a file and preserves saved grades.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"classId":{"type":"integer","description":"Class ID, or 0 for legacy homework"},"homeworkId":{"type":"string"},"studentId":{"type":"string","description":"Exact student ID, including leading zeros"},"filename":{"type":"string","description":"Exact name of the attachment in the current message"}},"required":["classId","homeworkId","studentId","filename"],"additionalProperties":false}`),
		Call: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				ClassID    *int64 `json:"classId"`
				HomeworkID string `json:"homeworkId"`
				StudentID  string `json:"studentId"`
				Filename   string `json:"filename"`
			}
			dec := json.NewDecoder(bytes.NewReader(args))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&in); err != nil {
				return "", err
			}
			if in.ClassID == nil || *in.ClassID < 0 || in.HomeworkID == "" || in.StudentID == "" {
				return "", errors.New("choose a class, homework and exact student ID")
			}
			var selected *agent.ChatAttachment
			for _, file := range files {
				if file.Name != in.Filename {
					continue
				}
				if selected != nil {
					return "", errors.New("multiple attachments have this name; attach the intended file separately")
				}
				selected = &file
			}
			if selected == nil {
				return "", fmt.Errorf("attach %q to the current message or paste its full local path at the start of a line", in.Filename)
			}
			student, added, err := s.AddSubmissionFile(ctx, *in.ClassID, in.HomeworkID, in.StudentID, *selected)
			if err != nil {
				return "", err
			}
			result, err := json.Marshal(map[string]any{
				"added": added, "filename": selected.Name, "studentId": in.StudentID, "studentName": student.Name,
				"classId": *in.ClassID, "homeworkId": in.HomeworkID,
			})
			return string(result), err
		},
	}
}

// AddSubmissionFile attaches an uploaded snapshot through the live homework session.
func (s *Server) AddSubmissionFile(ctx context.Context, classID int64, homeworkID, studentID string, file agent.ChatAttachment) (grader.Student, bool, error) {
	if classID < 0 || homeworkID == "" || studentID == "" {
		return grader.Student{}, false, errors.New("choose a class, homework and exact student ID")
	}
	sess, err := s.homeworkSession(ctx, classID, homeworkID)
	if err != nil {
		return grader.Student{}, false, err
	}
	return sess.addSubmissionFile(ctx, studentID, file)
}

// Resolve roster aliases through the same rows that the homework shows.
func (sess *session) individualStudent(id string) (grader.Student, map[string]int, error) {
	var matches []row
	for _, item := range sess.rows {
		switch {
		case item.RosterStudent != nil && item.RosterStudent.DisplayID == id:
			matches = append(matches, item)
		case item.RosterStudent == nil && item.DisplayID == id:
			matches = append(matches, item)
		}
	}
	if len(matches) != 1 {
		return grader.Student{}, nil, errors.New("choose an exact student ID with one active record in this homework")
	}
	item := matches[0]
	if item.Kind == "roster" {
		return item.RosterStudent.Student, nil, nil
	}
	student := grader.Student{ID: item.ID, Name: item.Name}
	if pos, ok := sess.class.Matches[student.ID]; ok {
		return student, map[string]int{student.ID: pos}, nil
	}
	return student, nil, nil
}

func (sess *session) addSubmissionFile(ctx context.Context, id string, file agent.ChatAttachment) (grader.Student, bool, error) {
	if !validSubmissionFile(file.Name) || len(file.Data) == 0 || len(file.Data) > agent.MaxChatAttachmentBytes {
		return grader.Student{}, false, errors.New("choose a nonempty attachment with a valid filename, up to 4 MiB")
	}
	sess.op.Lock()
	defer sess.op.Unlock()
	if err := sess.reload(ctx); err != nil {
		return grader.Student{}, false, err
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed || sess.hw.GroupWork || sess.individualRoot == "" {
		return grader.Student{}, false, errors.New("choose an active individual homework")
	}
	if sess.running != 0 || len(sess.pending) != 0 {
		return grader.Student{}, false, errors.New("finish or cancel grading before adding a submission file")
	}
	if sess.match != nil {
		return grader.Student{}, false, errors.New("finish matching the open submissions before adding a file")
	}
	student, matches, err := sess.individualStudent(id)
	if err != nil {
		return grader.Student{}, false, err
	}
	digest := sha256.Sum256(file.Data)
	key := hashUploadKey(id, file.Name, fmt.Sprintf("%x", digest))
	path := filepath.Join(sess.individualRoot, key, "file", file.Name)
	if slices.ContainsFunc(sess.individualUploads, func(upload individualUpload) bool { return upload.Path == path }) {
		return student, false, nil
	}
	// Prepare the identity for normal grading before publishing the local file.
	if err := sess.srv.db.PrepareBatch(ctx, storage.Batch{Homework: sess.hw, ClassID: sess.class.ID, UseSavedSpec: true,
		ExpectedRoster: sess.class.Members, Submissions: []grader.Submission{{Student: student}}, Matches: matches,
	}); err != nil {
		return grader.Student{}, false, err
	}
	upload := individualUpload{Student: student, RosterID: id, Path: path}
	added, err := saveIndividualUpload(sess.individualRoot, key, upload, file)
	if err != nil {
		return grader.Student{}, false, fmt.Errorf("save submission file: %w", err)
	}
	sess.individualUploads = append(sess.individualUploads, upload)
	sess.updateIndividualQueue()
	return student, added, nil
}

// mergeIndividualUploads adds explicitly assigned files after Canvas discovery,
// keeping the existing queue order and attempt history.
func mergeIndividualUploads(base []grader.Submission, uploads []individualUpload, class roster.Class) []grader.Submission {
	result := slices.Clone(base)
	byID := make(map[string]int, len(base))
	for i, sub := range base {
		id := sub.Student.ID
		if pos, ok := class.Matches[id]; ok && pos < len(class.Members) && class.Members[pos].ID != "" {
			id = class.Members[pos].ID
		}
		byID[id] = i
	}
	for _, upload := range uploads {
		id := upload.RosterID
		if pos, ok := byID[id]; ok {
			sub := &result[pos]
			sub.AdditionalPaths = append(slices.Clone(sub.AdditionalPaths), upload.Path)
			continue
		}
		byID[id] = len(result)
		result = append(result, grader.Submission{Student: upload.Student, Path: upload.Path})
	}
	return result
}

func validSubmissionFile(name string) bool {
	return filepath.IsLocal(name) && name != "." && !strings.ContainsAny(name, `/\:<>"|?*`) &&
		!strings.ContainsFunc(name, unicode.IsControl) && strings.TrimSpace(name) == name && !strings.HasSuffix(name, ".")
}

func hashUploadKey(parts ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\x00"))))
}

func saveIndividualUpload(root, key string, upload individualUpload, file agent.ChatAttachment) (bool, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return false, err
	}
	dir, err := os.MkdirTemp(root, ".upload-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	info, err := json.Marshal(upload)
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(dir, "student.json"), info, 0600); err != nil {
		return false, err
	}
	if err := os.Mkdir(filepath.Join(dir, "file"), 0700); err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(dir, "file", file.Name), file.Data, 0600); err != nil {
		return false, err
	}
	if err := os.Rename(dir, filepath.Join(root, key)); err != nil {
		// Another local session can publish the same content while this one writes.
		if data, readErr := os.ReadFile(upload.Path); readErr == nil && bytes.Equal(data, file.Data) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (sess *session) loadIndividualUploads(ctx context.Context) error {
	if sess.hw.GroupWork {
		return nil
	}
	id, err := sess.srv.db.Identity(ctx)
	if err != nil {
		return err
	}
	sess.individualRoot, err = filepath.Abs(filepath.Join(sess.srv.submissionDirectory, hashUploadKey(id, sess.key)))
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(sess.individualRoot)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(sess.individualRoot, entry.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "student.json"))
		if err != nil {
			return err
		}
		var upload individualUpload
		if err := json.Unmarshal(raw, &upload); err != nil {
			return err
		}
		files, err := os.ReadDir(filepath.Join(dir, "file"))
		if err != nil {
			return err
		}
		if len(files) == 1 && files[0].Type().IsRegular() && validSubmissionFile(files[0].Name()) {
			upload.Path = filepath.Join(dir, "file", files[0].Name())
			sess.individualUploads = append(sess.individualUploads, upload)
		}
	}
	return nil
}

// withIndividualUploads leaves shared group submissions to the group workflow.
func (sess *session) withIndividualUploads(base []grader.Submission) []grader.Submission {
	if sess.hw.GroupWork || len(sess.individualUploads) == 0 {
		return base
	}
	return mergeIndividualUploads(base, sess.individualUploads, sess.class)
}

func (sess *session) updateIndividualQueue() {
	retained := make(map[string]*job, len(sess.queue))
	for i, sub := range sess.queue {
		retained[sub.Student.ID] = sess.jobs[i]
	}
	if sess.source == "" {
		sess.prepared = true
	}
	slices.SortFunc(sess.individualUploads, func(a, b individualUpload) int { return strings.Compare(a.Path, b.Path) })
	sess.setQueue(sess.withIndividualUploads(sess.sourceQueue), retained)
}

func (sess *session) hasIndividualUpload(queue int) bool {
	if queue < 0 || sess.hw.GroupWork || len(sess.individualUploads) == 0 {
		return false
	}
	for _, path := range sess.filePaths[queue] {
		if strings.HasPrefix(path, sess.individualRoot+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
