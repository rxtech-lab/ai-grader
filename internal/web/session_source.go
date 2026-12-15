package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/storage"
	"github.com/sirily11/ai-grader/internal/viewer"
)

type sourceInput struct {
	IdentifyGroups bool   `json:"identifyGroups"`
	Path           string `json:"path"`
	Reference      string `json:"reference"`
}

func (s *Server) setSource(r *http.Request, in sourceInput) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Path) == "" {
		return nil, errors.New("choose a submissions folder, archive or file")
	}
	reference := strings.TrimSpace(in.Reference)
	if reference != "" {
		if strings.HasPrefix(reference, "https://") {
			reference, err = input.GroupReference(reference)
		} else if reference, err = s.absPath(reference); err == nil {
			reference, err = input.GroupReference(reference)
		}
		if err != nil {
			return nil, err
		}
	}
	sess.op.Lock()
	defer sess.op.Unlock()
	path, err := s.absPath(in.Path)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	hw, class := sess.hw, sess.class
	sess.mu.Unlock()
	if in.IdentifyGroups && !hw.GroupWork {
		return nil, errors.New("enable group work in the rubric before identifying teams")
	}
	path, err = s.homeworkSource(r.Context(), hw, path)
	if err != nil {
		return nil, err
	}
	subs, err := sess.discover(path, reference)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	hidden := sess.hiddenStudents
	sess.mu.Unlock()
	m := &pendingMatch{identifyGroups: in.IdentifyGroups, submissions: subs, source: path, reference: reference, roster: append([]grader.Student{}, class.Members...)}
	if class.ID != 0 {
		previous, err := s.db.BatchSubmissionStudents(r.Context(), storage.Batch{Homework: hw, ClassID: class.ID, Submissions: subs})
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		var students []grader.Student
		if !hw.GroupWork {
			for _, sub := range subs {
				if hidden[sub.Student.ID] {
					continue
				}
				students = append(students, sub.Student)
				seen[sub.Student.ID] = true
			}
		}
		for _, student := range previous {
			if !seen[student.ID] {
				students = append(students, student)
			}
		}
		m.matches, m.unresolved = class.Match(students)
	}
	if len(m.unresolved) > 0 {
		sess.mu.Lock()
		sess.match = m
		sess.touch()
		sess.mu.Unlock()
		return map[string]any{"needsMatch": true}, nil
	}
	return map[string]any{"needsMatch": false}, sess.apply(r.Context(), m)
}

// confirmSource applies the instructor's roster choices. -1 keeps the recorded name.
func (s *Server) confirmSource(r *http.Request, in struct {
	Matches map[string]int `json:"matches"`
}) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.op.Lock()
	defer sess.op.Unlock()
	sess.mu.Lock()
	m := sess.match
	members := len(sess.class.Members)
	sess.mu.Unlock()
	if m == nil {
		return nil, httpError(http.StatusConflict, "choose the submissions again")
	}
	if in.Matches == nil && m.matches == nil {
		return nil, nil
	}
	merged := map[string]int{}
	for id, pos := range m.matches {
		merged[id] = pos
	}
	taken := map[int]bool{}
	for _, pos := range merged {
		taken[pos] = true
	}
	for _, st := range m.unresolved {
		pos, ok := in.Matches[st.ID]
		if !ok || pos < 0 {
			continue
		}
		if pos >= members || taken[pos] {
			return nil, fmt.Errorf("choose a different roster student for %s", st.Name)
		}
		merged[st.ID], taken[pos] = pos, true
	}
	m.matches = merged
	return nil, sess.apply(r.Context(), m)
}

// Source replacement holds op, so a new grade request cannot enqueue work
// between cancellation and installing the new source generation.
func (sess *session) stopForReplacement(ctx context.Context) error {
	sess.mu.Lock()
	var done []<-chan struct{}
	for _, j := range sess.jobs {
		if j.status == jobQueued {
			j.status = jobIdle
			j.rev++
		}
		if j.cancel != nil && j.finishedAt == 0 {
			j.status = jobCanceling
			j.rev++
			j.cancel()
			done = append(done, j.done)
		}
	}
	sess.pending = nil
	sess.gradingPaused = false
	sess.runStopped = true
	if sess.running == 0 {
		sess.runStats = gradingRunStats{}
		sess.runStopped = false
	}
	sess.touch()
	sess.mu.Unlock()
	for _, ch := range done {
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (sess *session) apply(ctx context.Context, m *pendingMatch) error {
	if err := sess.stopForReplacement(ctx); err != nil {
		return err
	}
	sess.mu.Lock()
	hw, class := sess.hw, sess.class
	sess.mu.Unlock()
	db := sess.srv.db
	err := db.PrepareBatch(ctx, storage.Batch{Homework: hw, UseSavedSpec: true, Submissions: m.submissions, ClassID: class.ID, Matches: m.matches, ExpectedRoster: m.roster})
	if err != nil {
		return err
	}
	book, err := db.Gradebook(ctx, hw.GradebookID())
	if err != nil {
		return err
	}
	sess.mu.Lock()
	sess.useGradebook(book)
	sess.mu.Unlock()
	sess.install(m.source, m.reference, m.submissions, true)
	if sess.srv.sources != nil {
		if err := sess.srv.sources.SetSource(sess.key, m.source, m.reference); err != nil {
			return fmt.Errorf("submissions opened, but their location could not be saved: %w", err)
		}
	} else {
		sess.srv.prefs.SetSource(sess.key, m.source, m.reference)
	}
	if m.identifyGroups && hw.GroupWork {
		sess.identifyGroups()
	}
	return nil
}

// A directory with sibling rubric/file-folder pairs contains separate homeworks.
// Resolve it before recursive Canvas discovery can combine the same student's uploads.
func (s *Server) homeworkSource(ctx context.Context, hw grader.Homework, root string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return root, nil
	} // Discovery also accepts files and globs.
	var folder string
	var paired, offeringSpecified bool
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !input.IsHomeworkFilename(entry.Name()) {
			continue
		}
		path := filepath.Join(root, entry.Name())
		candidate := strings.TrimSuffix(path, filepath.Ext(path))
		info, err := os.Lstat(candidate)
		if err != nil || !info.IsDir() {
			continue
		}
		file, err := input.OpenHomework(path)
		if err != nil {
			continue
		}
		paired = true
		rubric := file.Homework
		if rubric.ID != hw.ID {
			continue
		}
		if rubric.CourseNumber != "" && (!strings.EqualFold(rubric.CourseNumber, hw.CourseNumber) ||
			!strings.EqualFold(rubric.Term, hw.Term) || rubric.Year != hw.Year) {
			continue
		}
		if folder != "" && folder != candidate {
			return "", errors.New("choose the folder for this homework")
		}
		folder = candidate
		offeringSpecified = offeringSpecified || rubric.CourseNumber != ""
	}
	if !paired {
		return root, nil
	}
	if folder == "" {
		return "", errors.New("choose the folder for this homework")
	}
	if !offeringSpecified {
		assignments, err := s.db.Homeworks(ctx)
		if err != nil {
			return "", err
		}
		for _, assignment := range assignments {
			if assignment.ID == hw.ID && assignment.GradebookID() != hw.GradebookID() {
				return "", errors.New("choose the homework folder for this class offering")
			}
		}
	}
	return folder, nil
}

// install replaces the queue. Callers hold op but not mu.
func (sess *session) install(source, reference string, subs []grader.Submission, prepared bool) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	sess.source, sess.reference, sess.sourceQueue, sess.prepared = source, reference, subs, prepared
	sess.pending, sess.match = nil, nil
	sess.gradingPaused = false
	sess.runStats, sess.runStopped = gradingRunStats{}, false
	sess.setQueue(sess.withIndividualUploads(subs), nil)
}

// setQueue rebuilds the viewer indices. Callers hold mu and op and have stopped grading.
func (sess *session) setQueue(subs []grader.Submission, retained map[string]*job) {
	paths := make([][]string, len(subs))
	attempts := make([][]submissionAttempt, len(subs))
	owners := make(map[int]int)
	for i, sub := range subs {
		paths[i] = sub.Files()
		attempts[i] = []submissionAttempt{{Index: i, Number: sub.AttemptNumber, ModifiedAt: sub.ModifiedAt.UnixMilli(), Late: sub.CanvasLate}}
		for _, previous := range sub.EarlierAttempts {
			index := len(paths)
			owners[index] = i
			paths = append(paths, previous.Paths)
			attempts[i] = append(attempts[i], submissionAttempt{Index: index, Number: previous.Number, ModifiedAt: previous.ModifiedAt.UnixMilli(), Late: previous.CanvasLate})
		}
	}
	files, _ := viewer.NewFiles(paths)
	old := sess.files
	sess.queue = subs
	sess.filePaths, sess.attempts, sess.previousOwners = paths, attempts, owners
	sess.jobs = make([]*job, len(subs))
	for i, sub := range subs {
		sess.jobs[i] = retained[sub.Student.ID]
		if sess.jobs[i] == nil {
			sess.jobs[i] = &job{status: jobIdle}
		}
	}
	sess.generation++
	sess.files, sess.extras = files, nil
	sess.rebuild()
	sess.touch()
	if old != nil {
		old.Close()
	}
}
