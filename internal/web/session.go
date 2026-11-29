package web

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/runner"
	"github.com/sirily11/ai-grader/internal/storage"
	"github.com/sirily11/ai-grader/internal/viewer"
)

// Job states.
const (
	jobIdle      = "idle"
	jobQueued    = "queued"
	jobGrading   = "grading"
	jobCanceling = "canceling"
	jobDone      = "done"
	jobError     = "error"
	jobCanceled  = "canceled"
)

const maxLogLines = 600

type logLine struct {
	Kind   string `json:"kind"` // status, summary, message, question, mark, grade, deduction
	Text   string `json:"text"`
	itemID string
	event  agent.EventKind
}

// job is the grading state of one hand-in in the queue.
type job struct {
	status     string
	attempt    *runner.Handle
	done       chan struct{}
	err        string
	log        []logLine
	grades     map[int]grader.Grade
	drawings   map[int]grader.PDFAnnotations
	question   *int
	startedAt  int64
	finishedAt int64
	rev        uint64
	cancel     context.CancelFunc
}

type jobDTO struct {
	AttemptID  string                        `json:"attemptId,omitempty"`
	Index      int                           `json:"index"`
	Status     string                        `json:"status"`
	Error      string                        `json:"error,omitempty"`
	Log        []logLine                     `json:"log"`
	Grades     []grader.Grade                `json:"grades"`
	Drawings   map[int]grader.PDFAnnotations `json:"drawings"`
	Question   *int                          `json:"question"`
	StartedAt  int64                         `json:"startedAt,omitempty"`
	FinishedAt int64                         `json:"finishedAt,omitempty"`
}

// row is one identity in the student list. Group hand-ins list each member.
type row struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	DisplayID  string `json:"displayId"`
	Submission int    `json:"submission"` // Index into the viewable submissions, or -1.
	Queue      int    `json:"queue"`      // Index of the gradable hand-in, or -1.
	Record     int    `json:"record"`     // Index into records, or -1.
	Kind       string `json:"kind"`       // student, group, record, roster
	Late       bool   `json:"late,omitempty"`
}

type submissionAttempt struct {
	Index      int   `json:"index"` // Index into the viewable submissions.
	Number     int   `json:"number"`
	ModifiedAt int64 `json:"modifiedAt"` // Local file modification time in milliseconds.
	Late       bool  `json:"late"`
}

type pendingMatch struct {
	submissions []grader.Submission
	source      string
	reference   string
	matches     map[string]int
	unresolved  []grader.Student
	roster      []grader.Student
}

type queuedGrade struct {
	index              int
	regradeInstruction string
}

// session is the live workspace for one homework: its gradebook, the
// discovered hand-ins, viewable files and the parallel grading queue.
type session struct {
	srv *Server
	key string
	op  sync.Mutex // Serializes source changes and reloads.

	mu             sync.Mutex
	hw             grader.Homework
	class          roster.Class
	records        []grader.Record
	hiddenStudents map[string]bool
	source         string
	reference      string
	prepared       bool
	closed         bool
	queue          []grader.Submission
	filePaths      [][]string            // Current submissions first, then earlier attempts.
	attempts       [][]submissionAttempt // Indexed by queue position, newest first.
	previousOwners map[int]int           // Viewable index of an earlier attempt to its queue position.
	extras         [][]string            // Saved group uploads outside the queue, viewable only.
	files          *viewer.Files
	rows           []row
	jobs           []*job
	pending        []queuedGrade
	running        int
	waiting        bool
	generation     uint64
	revision       uint64
	changed        chan struct{}
	match          *pendingMatch
	notice         string
}

func (s *Server) existingSession(key string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[key]
}

// session loads the homework and returns its live workspace, creating it on first use.
func (s *Server) session(r *http.Request) (*session, error) {
	classID, err := pathID(r)
	if err != nil {
		return nil, err
	}
	hw, book, err := s.db.HomeworkGradebook(r.Context(), classID, r.PathValue("hid"))
	if err != nil {
		return nil, &statusError{http.StatusNotFound, err}
	}
	key := hw.GradebookID()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, httpError(http.StatusConflict, "the gradebook was switched")
	}
	sess := s.sessions[key]
	created := sess == nil
	if created {
		sess = &session{srv: s, key: key, changed: make(chan struct{})}
		s.sessions[key] = sess
	}
	s.mu.Unlock()
	sess.op.Lock()
	defer sess.op.Unlock()
	sess.mu.Lock()
	sess.hw = hw
	sess.useGradebook(book)
	sess.mu.Unlock()
	if created {
		var source, reference string
		if s.sources != nil {
			source, reference = s.sources.Source(key)
		} else {
			source, reference = s.prefs.Source(key)
			if source == "" {
				source = s.findSavedSubmissions(r.Context(), hw)
			}
		}
		if source != "" {
			if subs, err := sess.discover(source, reference); err == nil {
				sess.install(source, reference, subs, false)
			}
		}
	}
	sess.mu.Lock()
	sess.rebuild()
	sess.mu.Unlock()
	return sess, nil
}

func (sess *session) close() {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	for _, j := range sess.jobs {
		if j.cancel != nil {
			j.cancel()
		}
	}
	sess.files.Close()
	sess.files = nil
	sess.closed = true
	sess.pending = nil
	sess.notify()
}

func (sess *session) busy() bool {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.running > 0 || len(sess.pending) > 0
}

// notify wakes event streams. Callers hold mu.
func (sess *session) notify() {
	close(sess.changed)
	sess.changed = make(chan struct{})
}

func (sess *session) touch() {
	sess.revision++
	sess.notify()
}

// useGradebook refreshes the roster and invalidates choices made against older member indices.
func (sess *session) useGradebook(book storage.Gradebook) {
	if !slices.Equal(sess.class.Members, book.Class.Members) {
		sess.match = nil
	}
	sess.class, sess.records, sess.hiddenStudents = book.Class, book.Records, book.HiddenStudents
}

// reload refreshes the rubric and gradebook after an edit.
func (sess *session) reload(ctx context.Context) error {
	sess.mu.Lock()
	classID, id := sess.hw.ClassID, sess.hw.ID
	sess.mu.Unlock()
	hw, book, err := sess.srv.db.HomeworkGradebook(ctx, classID, id)
	if err != nil {
		return err
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	sess.hw = hw
	sess.useGradebook(book)
	sess.rebuild()
	sess.touch()
	return nil
}

func (sess *session) refreshRecords(ctx context.Context) {
	sess.mu.Lock()
	key := sess.key
	sess.mu.Unlock()
	book, err := sess.srv.db.Gradebook(ctx, key)
	if err != nil {
		return
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	sess.useGradebook(book)
	sess.rebuild()
	sess.touch()
}

// discover lists the hand-ins at source without changing the gradebook.
func (sess *session) discover(source, reference string) ([]grader.Submission, error) {
	path, err := sess.srv.absPath(source)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	group, class := sess.hw.GroupWork, sess.class
	sess.mu.Unlock()
	if group {
		return input.GroupSubmissions(path, class, reference)
	}
	return input.Submissions(path)
}

// install replaces the queue. Callers hold op but not mu.
func (sess *session) install(source, reference string, subs []grader.Submission, prepared bool) {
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
	sess.mu.Lock()
	defer sess.mu.Unlock()
	old := sess.files
	sess.source, sess.reference, sess.queue, sess.prepared = source, reference, subs, prepared
	sess.filePaths, sess.attempts, sess.previousOwners = paths, attempts, owners
	sess.jobs = make([]*job, len(subs))
	for i := range sess.jobs {
		sess.jobs[i] = &job{status: jobIdle}
	}
	sess.pending, sess.match = nil, nil
	sess.generation++
	sess.files, sess.extras = files, nil
	sess.rebuild()
	sess.touch()
	if old != nil {
		old.Close()
	}
}

// rebuild recomputes display names and the student list. Callers hold mu.
func (sess *session) rebuild() {
	for i, sub := range sess.queue {
		if pos, ok := sess.class.Matches[sub.Student.ID]; ok && pos < len(sess.class.Members) {
			sess.queue[i].Student.Name = sess.class.Members[pos].Name
		}
	}
	rows := make([]row, 0)
	seen := map[string]bool{}
	matched := map[int]bool{}
	byID := map[string]int{}
	groups := map[string][]int{}
	for i, r := range sess.records {
		byID[r.Student.ID] = i
		if r.GroupKey != "" {
			groups[r.GroupKey] = append(groups[r.GroupKey], i)
		}
	}
	add := func(r row) {
		rows = append(rows, r)
		seen[r.ID] = true
		if index, ok := sess.class.Matches[r.ID]; ok {
			matched[index] = true
		}
	}
	recordRow := func(i, submission, queue int, kind string) row {
		st := sess.records[i].Student
		return row{ID: st.ID, Name: st.Name, DisplayID: st.DisplayID(), Submission: submission, Queue: queue, Record: i, Kind: kind,
			Late: queue >= 0 && sess.queue[queue].CanvasLate}
	}
	for i, sub := range sess.queue {
		if sess.hw.GroupWork {
			members := groups[sub.GroupKey()]
			if len(members) == 0 {
				rows = append(rows, row{ID: fmt.Sprintf("\x1egroup/%d", i), Name: filepath.Base(sub.Path), Submission: i, Queue: i, Record: -1, Kind: "group", Late: sub.CanvasLate})
			}
			for _, r := range members {
				add(recordRow(r, i, i, "student"))
			}
			continue
		}
		if sess.hiddenSubmission(i) {
			continue
		}
		if r, ok := byID[sub.Student.ID]; ok {
			add(recordRow(r, i, i, "student"))
		} else {
			add(row{ID: sub.Student.ID, Name: sub.Student.Name, DisplayID: sub.Student.DisplayID(), Submission: i, Queue: i, Record: -1, Kind: "student", Late: sub.CanvasLate})
		}
	}
	// Saved group grades retain the absolute path to the shared upload.
	var extras [][]string
	extraIndex := map[string]int{}
	for i, r := range sess.records {
		if seen[r.Student.ID] {
			continue
		}
		submission := -1
		if p := r.GroupKey; filepath.IsAbs(p) {
			if pos, ok := extraIndex[p]; ok {
				submission = pos
			} else if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
				extras = append(extras, []string{p})
				submission = len(sess.filePaths) + len(extras) - 1
				extraIndex[p] = submission
			}
		}
		add(recordRow(i, submission, -1, "record"))
	}
	if !slices.EqualFunc(extras, sess.extras, slices.Equal) {
		all := append(slices.Clone(sess.filePaths), extras...)
		if files, err := viewer.NewFiles(all); err == nil {
			sess.files.Close()
			sess.files = files
		}
	}
	sess.extras = extras
	for i, member := range sess.class.Members {
		if !matched[i] && !seen[member.ID] {
			rows = append(rows, row{ID: fmt.Sprintf("\x1eroster/%d", i), Name: member.Name, DisplayID: member.DisplayID(), Submission: -1, Queue: -1, Record: -1, Kind: "roster"})
		}
	}
	sess.rows = rows
}

func (sess *session) hiddenSubmission(i int) bool {
	return !sess.hw.GroupWork && i >= 0 && i < len(sess.queue) && sess.hiddenStudents[sess.queue[i].Student.ID]
}

func (sess *session) hiddenFiles(submission int) bool {
	if owner, ok := sess.previousOwners[submission]; ok {
		submission = owner
	}
	return sess.hiddenSubmission(submission)
}

func (sess *session) snapshot() map[string]any {
	type submission struct {
		Index    int                 `json:"index"`
		Student  studentDTO          `json:"student"`
		Files    []string            `json:"files"`
		Attempts []submissionAttempt `json:"attempts"`
	}
	subs := make([]submission, 0, len(sess.queue))
	for i, sub := range sess.queue {
		if sess.hiddenSubmission(i) {
			continue
		}
		subs = append(subs, submission{i, studentOf(sub.Student), sub.Files(), sess.attempts[i]})
	}
	var class any
	if sess.class.ID != 0 {
		class = classOf(sess.class.Summary)
	}
	var match any
	if m := sess.match; m != nil {
		match = map[string]any{"unresolved": studentsOf(m.unresolved), "members": studentsOf(sess.class.Members), "matches": m.matches}
	}
	files := slices.DeleteFunc(sess.files.List(), func(file viewer.File) bool {
		return sess.hiddenFiles(file.Submission)
	})
	model, concurrency := sess.srv.gradingSettings()
	return map[string]any{
		"homework": homeworkOf(sess.hw), "class": class, "records": recordsOf(sess.hw, sess.records),
		"source": sess.source, "reference": sess.reference, "prepared": sess.prepared, "generation": sess.generation,
		"submissions": subs, "files": files, "rows": sess.rows, "running": sess.running, "queued": len(sess.pending),
		"concurrency": concurrency, "model": model, "match": match, "notice": sess.notice,
	}
}

func (sess *session) jobView(i int) jobDTO {
	j := sess.jobs[i]
	// Copy mutable state; the snapshot is encoded after mu is released.
	out := jobDTO{Index: i, Status: j.status, Error: j.err, Log: append([]logLine{}, j.log...), Drawings: maps.Clone(j.drawings),
		StartedAt: j.startedAt, FinishedAt: j.finishedAt, Grades: []grader.Grade{}}
	if j.attempt != nil {
		out.AttemptID = j.attempt.ID
	}
	if j.question != nil {
		q := *j.question
		out.Question = &q
	}
	for q := range sess.hw.Questions {
		if g, ok := j.grades[q]; ok {
			out.Grades = append(out.Grades, g)
		}
	}
	return out
}

func (s *Server) getHomework(r *http.Request, _ none) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	out := sess.snapshot()
	jobs := make([]jobDTO, 0, len(sess.jobs))
	for i := range sess.jobs {
		if !sess.hiddenSubmission(i) {
			jobs = append(jobs, sess.jobView(i))
		}
	}
	out["jobs"] = jobs
	return out, nil
}

// --- submissions source and roster matching ---

type sourceInput struct {
	Path      string `json:"path"`
	Reference string `json:"reference"`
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
	subs, err := sess.discover(path, reference)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	hw, class := sess.hw, sess.class
	hidden := sess.hiddenStudents
	sess.mu.Unlock()
	m := &pendingMatch{submissions: subs, source: path, reference: reference, roster: append([]grader.Student{}, class.Members...)}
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
	return nil
}

// Discover the conventional submissions/hw1 folder beside submissions/hw1.yaml.
func (s *Server) findSavedSubmissions(ctx context.Context, hw grader.Homework) string {
	dir := filepath.Join(s.workspace, "submissions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var folder string
	offeringSpecified := false
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !input.IsHomeworkFilename(entry.Name()) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		file, err := input.OpenHomework(path)
		if err != nil || file.Homework.ID != hw.ID || file.Homework.Title != hw.Title {
			continue
		}
		rubric := file.Homework
		if rubric.CourseNumber != "" && (!strings.EqualFold(rubric.CourseNumber, hw.CourseNumber) ||
			!strings.EqualFold(rubric.Term, hw.Term) || rubric.Year != hw.Year) {
			continue
		}
		candidate := strings.TrimSuffix(path, filepath.Ext(path))
		info, err := os.Lstat(candidate)
		if err != nil || !info.IsDir() {
			continue
		}
		if folder != "" && folder != candidate {
			return ""
		}
		folder = candidate
		offeringSpecified = offeringSpecified || rubric.CourseNumber != ""
	}
	if folder != "" && !offeringSpecified {
		assignments, err := s.db.Homeworks(ctx)
		if err != nil {
			return ""
		}
		for _, assignment := range assignments {
			if assignment.ID == hw.ID && assignment.GradebookID() != hw.GradebookID() {
				return ""
			}
		}
	}
	return folder
}

// --- grading queue ---

func (s *Server) grade(r *http.Request, in struct {
	Indices            []int  `json:"indices"`
	SkipCompleted      bool   `json:"skipCompleted"`
	RegradeInstruction string `json:"regradeInstruction"`
}) (any, error) {
	if s.sandboxes != nil {
		if err := s.sandboxes.Admission(); err != nil {
			return nil, &statusError{http.StatusServiceUnavailable, err}
		}
	}
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.op.Lock()
	defer sess.op.Unlock()
	sess.mu.Lock()
	if sess.closed {
		sess.mu.Unlock()
		return nil, httpError(http.StatusConflict, "the gradebook was switched")
	}
	if !sess.prepared {
		sess.mu.Unlock()
		return nil, httpError(http.StatusPreconditionRequired, "confirm the submissions before grading")
	}
	indices := in.Indices
	if len(indices) == 0 {
		for i := range sess.queue {
			indices = append(indices, i)
		}
	}
	instruction := strings.TrimSpace(in.RegradeInstruction)
	added := 0
	for _, i := range indices {
		if i < 0 || i >= len(sess.jobs) {
			continue
		}
		if sess.hiddenSubmission(i) {
			continue
		}
		j := sess.jobs[i]
		if j.status == jobQueued || j.status == jobGrading || j.status == jobCanceling {
			continue
		}
		if in.SkipCompleted && sess.alreadyGraded(i) {
			continue
		}
		j.status, j.err = jobQueued, ""
		j.rev++
		sess.pending = append(sess.pending, queuedGrade{index: i, regradeInstruction: instruction})
		added++
	}
	sess.touch()
	sess.mu.Unlock()
	sess.pump()
	return map[string]int{"queued": added}, nil
}

func (sess *session) alreadyGraded(i int) bool {
	sub := sess.queue[i]
	if sess.hw.GroupWork {
		found := false
		for _, r := range sess.records {
			if r.GroupKey == sub.GroupKey() {
				if !r.Complete {
					return false
				}
				found = true
			}
		}
		return found
	}
	for _, r := range sess.records {
		if r.Student.ID == sub.Student.ID {
			return r.Complete
		}
	}
	return false
}

// pump starts queued hand-ins up to the configured concurrency.
func (sess *session) pump() {
	model, limit := sess.srv.gradingSettings()
	sess.mu.Lock()
	defer sess.mu.Unlock()
	for !sess.closed && sess.running < limit && len(sess.pending) > 0 {
		queued := sess.pending[0]
		i := queued.index
		ctx, cancel := context.WithCancel(sess.srv.ctx)
		var attempt *runner.Handle
		if mgr := sess.srv.sandboxes; mgr != nil {
			var wait <-chan struct{}
			student := sess.queue[i].Student
			who := strings.TrimSpace(student.Name + " " + student.DisplayID())
			attempt, wait = mgr.Reserve(ctx, cancel, sess.hw.GradebookTitle(), who)
			if wait != nil {
				cancel()
				if !sess.waiting {
					sess.waiting = true
					go func() {
						select {
						case <-wait:
						case <-sess.srv.ctx.Done():
							return
						}
						sess.mu.Lock()
						sess.waiting = false
						sess.mu.Unlock()
						sess.pump()
					}()
				}
				break
			}
		}
		sess.pending[0] = queuedGrade{}
		sess.pending = sess.pending[1:]
		j := &job{attempt: attempt, done: make(chan struct{}), status: jobGrading, cancel: cancel, startedAt: time.Now().UnixMilli(), grades: map[int]grader.Grade{}, drawings: map[int]grader.PDFAnnotations{}, rev: sess.jobs[i].rev + 1}
		sess.jobs[i] = j
		sess.running++
		req := agent.Request{Homework: sess.hw, Submission: sess.queue[i], Model: model, RegradeInstruction: queued.regradeInstruction}
		if sess.hw.GroupWork {
			req.ClassMembers, req.GroupReference = sess.class.Members, sess.reference
		}
		sess.srv.workers.Add(1)
		go sess.run(ctx, i, j, req, sess.class.ID, sess.generation)
	}
	sess.touch()
}

func (sess *session) run(ctx context.Context, i int, j *job, req agent.Request, classID int64, generation uint64) {
	defer sess.srv.workers.Done()
	defer close(j.done)
	if j.attempt != nil {
		var detach context.CancelFunc
		ctx, detach = j.attempt.Context(ctx)
		defer detach()
	}
	db := sess.srv.db
	update := func(fn func()) {
		sess.mu.Lock()
		fn()
		j.rev++
		sess.notify()
		sess.mu.Unlock()
	}
	req.Events = func(e agent.Event) error {
		// Group scores are provisional until membership is resolved atomically.
		if e.Kind == agent.EventGrade && !req.Homework.GroupWork {
			if err := db.SaveQuestionGrade(ctx, req.Homework, req.Submission.Student, e.Grade); err != nil {
				return err
			}
		}
		update(func() { applyEvent(j, req.Homework, "", e) })
		if e.Kind == agent.EventGrade && !req.Homework.GroupWork {
			sess.refreshRecords(ctx)
		}
		return nil
	}
	progress := func(text string) { update(func() { applyEvent(j, req.Homework, text, agent.Event{}) }) }
	var result grader.Result
	var err error
	if j.attempt != nil {
		err = j.attempt.Start(ctx)
		if j.attempt.Enabled() {
			req.Sandbox = j.attempt
		}
	}
	if err == nil {
		result, err = sess.srv.provider.Grade(ctx, req, progress)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		if req.Homework.GroupWork {
			_, err = db.SaveGroup(ctx, req.Homework, req.Submission, classID, result)
		} else {
			err = db.Save(ctx, req.Homework, req.Submission.Student, result)
		}
	}
	if j.attempt != nil {
		err = errors.Join(err, j.attempt.Finish(err))
	}
	refresh, stopRefresh := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	sess.refreshRecords(refresh)
	stopRefresh()
	sess.mu.Lock()
	j.cancel()
	j.finishedAt = time.Now().UnixMilli()
	switch {
	case err == nil:
		j.status = jobDone
		if result.Usage.Model != "" || result.Usage.InputTokens > 0 {
			j.log = append(j.log, logLine{Kind: "status", Text: fmt.Sprintf("Finished · %d input, %d output tokens", result.Usage.InputTokens, result.Usage.OutputTokens)})
		}
	case errors.Is(err, context.Canceled):
		j.status = jobCanceled
	default:
		j.status, j.err = jobError, err.Error()
	}
	j.rev++
	if sess.generation == generation {
		sess.running--
	}
	sess.touch()
	sess.mu.Unlock()
	sess.pump()
}

// applyEvent folds a provider update into the live log. Streamed fragments
// that share an item extend the same block.
func applyEvent(j *job, hw grader.Homework, status string, e agent.Event) {
	if e.Kind == agent.EventQuestion || e.Kind == agent.EventGrade || e.Kind == agent.EventAnnotation {
		index := e.Grade.Index
		if index < 0 || index >= len(hw.Questions) {
			return
		}
		j.question = &index
	}
	appendLine := func(l logLine) {
		j.log = append(j.log, l)
		if len(j.log) > maxLogLines {
			j.log = slices.Clone(j.log[len(j.log)-maxLogLines:])
		}
	}
	switch e.Kind {
	case 0:
		if line := strings.Trim(status, "\n"); strings.TrimSpace(line) != "" {
			appendLine(logLine{Kind: "status", Text: line})
		}
	case agent.EventGrade:
		g := e.Grade
		j.grades[g.Index] = g
		delete(j.drawings, g.Index)
		q := hw.Questions[g.Index]
		line := logLine{Kind: "grade", Text: fmt.Sprintf("Q%d · %s · %g/%g", g.Index+1, q.Title, g.Score, q.TotalPoints)}
		if g.Score < q.TotalPoints {
			line.Kind = "deduction"
			line.Text += " · " + g.LossLabel(q.TotalPoints) + "\n" + g.LossComment(q.TotalPoints)
		}
		appendLine(line)
	case agent.EventQuestion:
		appendLine(logLine{Kind: "question", Text: fmt.Sprintf("Assessing Q%d · %s", e.Grade.Index+1, hw.Questions[e.Grade.Index].Title)})
	case agent.EventAnnotation:
		j.drawings[e.Grade.Index] = e.Grade.Annotations
		unit := "marks"
		if len(e.Grade.Annotations) == 1 {
			unit = "mark"
		}
		text := fmt.Sprintf("Q%d · %d %s", e.Grade.Index+1, len(e.Grade.Annotations), unit)
		for _, mark := range e.Grade.Annotations {
			if mark.Deducted != nil && *mark.Deducted > 0 {
				text += fmt.Sprintf("\n−%g · %s", *mark.Deducted, strings.TrimSpace(mark.Part+" "+mark.Note))
			}
		}
		appendLine(logLine{Kind: "mark", Text: text})
	default:
		kind := "message"
		if e.Kind == agent.EventReasoning {
			kind = "summary"
		}
		if n := len(j.log); n > 0 && j.log[n-1].event == e.Kind && j.log[n-1].itemID == e.ItemID {
			j.log[n-1].Text += e.Text
		} else if strings.TrimSpace(e.Text) != "" {
			appendLine(logLine{Kind: kind, Text: strings.TrimLeft(e.Text, "\n"), itemID: e.ItemID, event: e.Kind})
		}
	}
}

func (s *Server) cancel(r *http.Request, in struct {
	Indices []int `json:"indices"`
}) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	all := len(in.Indices) == 0
	want := map[int]bool{}
	for _, i := range in.Indices {
		want[i] = true
	}
	kept := sess.pending[:0]
	for _, queued := range sess.pending {
		i := queued.index
		if all || want[i] {
			sess.jobs[i].status = jobIdle
			sess.jobs[i].rev++
			continue
		}
		kept = append(kept, queued)
	}
	clear(sess.pending[len(kept):])
	sess.pending = kept
	for i, j := range sess.jobs {
		if (all || want[i]) && j.status == jobGrading {
			j.status = jobCanceling
			j.rev++
			j.cancel()
		}
	}
	sess.touch()
	return nil, nil
}

// --- live event stream ---

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	sess, err := s.session(r)
	if err != nil {
		respond(w, nil, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	var revision, generation uint64
	seen := map[int]uint64{}
	for {
		var payloads [][2]any
		sess.mu.Lock()
		if sess.closed {
			sess.mu.Unlock()
			return
		}
		changed := sess.changed
		if generation != sess.generation {
			generation, revision = sess.generation, 0
			clear(seen)
		}
		if revision != sess.revision {
			revision = sess.revision
			payloads = append(payloads, [2]any{"session", sess.snapshot()})
		}
		for i, j := range sess.jobs {
			if !sess.hiddenSubmission(i) && seen[i] != j.rev {
				seen[i] = j.rev
				payloads = append(payloads, [2]any{"job", sess.jobView(i)})
			}
		}
		// Marshal while holding the lock; job logs are mutated in place.
		var out strings.Builder
		for _, p := range payloads {
			if err := writeEvent(&out, p[0].(string), p[1]); err != nil {
				sess.mu.Unlock()
				return
			}
		}
		sess.mu.Unlock()
		if out.Len() > 0 {
			if _, err := w.Write([]byte(out.String())); err != nil {
				return
			}
		} else if _, err := w.Write([]byte(": ping\n\n")); err != nil {
			return
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-s.ctx.Done():
			return
		case <-changed:
		case <-time.After(25 * time.Second):
		}
		// Batch token bursts.
		select {
		case <-time.After(80 * time.Millisecond):
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) serveFiles(w http.ResponseWriter, r *http.Request) {
	classID, err := pathID(r)
	if err != nil {
		respond(w, nil, err)
		return
	}
	var sess *session
	s.mu.Lock()
	for _, candidate := range s.sessions {
		candidate.mu.Lock()
		if candidate.hw.ClassID == classID && candidate.hw.ID == r.PathValue("hid") {
			sess = candidate
		}
		candidate.mu.Unlock()
	}
	s.mu.Unlock()
	if sess == nil {
		http.NotFound(w, r)
		return
	}
	sess.mu.Lock()
	files := sess.files
	rest := r.PathValue("rest")
	fileID, _, _ := strings.Cut(rest, "/")
	index, parseErr := strconv.Atoi(fileID)
	list := files.List()
	hidden := parseErr == nil && index >= 0 && index < len(list) && sess.hiddenFiles(list[index].Submission)
	if want := r.URL.Query().Get("homeworkGeneration"); want != "" && want != strconv.FormatUint(sess.generation, 10) {
		sess.mu.Unlock()
		http.Error(w, "the submission changed; reopen the file", http.StatusConflict)
		return
	}
	if rest == fileID+"/annotated" && !hidden && parseErr == nil && index >= 0 && index < len(list) {
		file := list[index]
		owner := file.Submission
		includeMarks := true
		if latest, previous := sess.previousOwners[file.Submission]; previous {
			owner = latest
			// Earlier attempts may reuse the same filename. Only an unambiguous key
			// can attach a saved mark to a historical file.
			for _, other := range list {
				if other.ID == file.ID || other.Key != file.Key {
					continue
				}
				group, earlier := sess.previousOwners[other.Submission]
				if other.Submission == owner || earlier && group == owner {
					includeMarks = false
					break
				}
			}
		}
		marks := []input.ExportMark{}
		found := false
		for _, row := range sess.rows {
			if row.ID != r.URL.Query().Get("student") || row.Submission != owner || row.Record < 0 {
				continue
			}
			found = true
			if !includeMarks {
				break
			}
			for _, g := range sess.records[row.Record].Grades {
				for _, m := range g.Annotations {
					if m.File != file.Key || m.TextStart != nil {
						continue
					}
					title := fmt.Sprintf("Q%d", g.Index+1)
					if m.Part != "" {
						title += " · " + m.Part
					}
					if m.Deducted != nil && *m.Deducted > 0 {
						unit := "pts"
						if *m.Deducted == 1 {
							unit = "pt"
						}
						title += fmt.Sprintf(" · −%g %s", *m.Deducted, unit)
					}
					if g.Index >= 0 && g.Index < len(sess.hw.Questions) {
						title += " · " + sess.hw.Questions[g.Index].Title
					}
					marks = append(marks, input.ExportMark{Mark: m, Title: title, Feedback: g.Feedback})
				}
			}
		}
		sess.mu.Unlock()
		if !found {
			http.NotFound(w, r)
			return
		}
		src, err := files.PDF(r.Context(), index)
		if err != nil {
			respond(w, nil, err)
			return
		}
		pdf, err := input.AnnotatedPDF(r.Context(), src, marks)
		if err != nil {
			respond(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(pdf)
		return
	}
	sess.mu.Unlock()
	if files == nil || hidden {
		http.NotFound(w, r)
		return
	}
	r2 := r.Clone(r.Context())
	r2.URL.Path = "/" + rest
	w.Header().Set("Cache-Control", "private, max-age=600")
	files.ServeHTTP(w, r2)
}
