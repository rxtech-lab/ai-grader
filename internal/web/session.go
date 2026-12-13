package web

import (
	"context"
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
	Kind      string `json:"kind"` // status, tool, summary, message, question, mark, grade, deduction
	Text      string `json:"text"`
	Status    string `json:"status,omitempty"` // Tool lines: running, succeeded, failed, canceled.
	ToolError string `json:"toolError,omitempty"`
	itemID    string
	event     agent.EventKind
}

// job is the grading state of one hand-in in the queue.
type job struct {
	retry        *queuedGrade
	instructor   *instructorQuestion
	issue        string
	identifyOnly bool
	status       string
	attempt      *runner.Handle
	done         chan struct{}
	err          string
	log          []logLine
	grades       map[int]grader.Grade
	drawings     map[int]grader.PDFAnnotations
	question     *int
	startedAt    int64
	finishedAt   int64
	rev          uint64
	cancel       context.CancelFunc
}

type jobDTO struct {
	Issue        string                        `json:"issue,omitempty"`
	QuestionID   uint64                        `json:"questionId,omitempty"`
	IdentifyOnly bool                          `json:"identifyOnly,omitempty"`
	AttemptID    string                        `json:"attemptId,omitempty"`
	Index        int                           `json:"index"`
	Status       string                        `json:"status"`
	Error        string                        `json:"error,omitempty"`
	Log          []logLine                     `json:"log"`
	Grades       []grader.Grade                `json:"grades"`
	Drawings     map[int]grader.PDFAnnotations `json:"drawings"`
	Question     *int                          `json:"question"`
	StartedAt    int64                         `json:"startedAt,omitempty"`
	FinishedAt   int64                         `json:"finishedAt,omitempty"`
}

// row is one identity in the student list. Group hand-ins list each member.
type row struct {
	RosterStudent *studentDTO `json:"rosterStudent,omitempty"`
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	DisplayID     string      `json:"displayId"`
	Submission    int         `json:"submission"` // Index into the viewable submissions, or -1.
	Queue         int         `json:"queue"`      // Index of the gradable hand-in, or -1.
	Record        int         `json:"record"`     // Index into records, or -1.
	Kind          string      `json:"kind"`       // student, group, record, roster
	Late          bool        `json:"late,omitempty"`
}

type submissionAttempt struct {
	Index      int   `json:"index"` // Index into the viewable submissions.
	Number     int   `json:"number"`
	ModifiedAt int64 `json:"modifiedAt"` // Local file modification time in milliseconds.
	Late       bool  `json:"late"`
}

type pendingMatch struct {
	identifyGroups bool
	submissions    []grader.Submission
	source         string
	reference      string
	matches        map[string]int
	unresolved     []grader.Student
	roster         []grader.Student
}

type queuedGrade struct {
	gradeAfter         bool
	clarification      string
	skipCompleted      bool
	index              int
	regradeInstruction string
}

// session is the live workspace for one homework: its gradebook, the
// discovered hand-ins, viewable files and the parallel grading queue.
type session struct {
	srv *Server
	key string
	op  sync.Mutex // Serializes source changes and reloads.

	groupSave      sync.Mutex
	joined         map[int]int
	mu             sync.Mutex
	hw             grader.Homework
	class          roster.Class
	records        []grader.Record
	groupNames     map[string]string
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
	gradingPaused  bool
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
	return s.homeworkSession(r.Context(), classID, r.PathValue("hid"))
}

func (s *Server) homeworkSession(ctx context.Context, classID int64, homeworkID string) (*session, error) {
	hw, book, err := s.db.HomeworkGradebook(ctx, classID, homeworkID)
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
				root := filepath.Join(s.workspace, "submissions")
				if folder, err := s.homeworkSource(ctx, hw, root); err == nil && folder != root {
					source = folder
				}
			}
		}
		if source != "" {
			source, err = s.homeworkSource(ctx, hw, source)
			if err != nil {
				sess.mu.Lock()
				sess.notice = err.Error()
				sess.mu.Unlock()
			} else if subs, err := sess.discover(source, reference); err == nil {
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

func (sess *session) belongsToClass(classID int64) bool {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.hw.ClassID == classID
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
	sess.groupNames = book.GroupNames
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
	group, class, records := sess.hw.GroupWork, sess.class, sess.records
	sess.mu.Unlock()
	if group {
		subs, err := input.GroupSubmissions(path, class, reference)
		if err != nil {
			return nil, err
		}
		return input.UniqueGroupUploads(subs, records)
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
	sess.gradingPaused = false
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
	if sess.hw.GroupWork {
		sess.restoreGroupUploads()
	}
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
	byOfficialID := make(map[string]int, len(sess.class.Members))
	for i, member := range sess.class.Members {
		if member.DisplayID() != "" {
			byOfficialID[member.ID] = i
		}
	}
	add := func(r row) {
		index, ok := sess.class.Matches[r.ID]
		if !ok {
			index, ok = byOfficialID[r.ID]
		}
		if ok {
			matched[index] = true
			member := studentOf(sess.class.Members[index])
			if member.DisplayID != "" {
				r.RosterStudent = &member
				r.Name = member.Name
			}
		}
		rows = append(rows, r)
		seen[r.ID] = true
	}
	var extras [][]string
	extraIndex := map[string]int{}
	// Only expose persisted paths that were rediscovered in this local source.
	// A shared gradebook may contain absolute paths from another computer.
	localFiles := map[string]bool{}
	for _, paths := range sess.filePaths {
		for _, path := range paths {
			localFiles[path] = true
		}
	}
	addExtra := func(paths []string) int {
		key := strings.Join(paths, "\x00")
		if idx, ok := extraIndex[key]; ok {
			return idx
		}
		idx := len(sess.filePaths) + len(extras)
		extraIndex[key] = idx
		extras = append(extras, paths)
		return idx
	}
	recordRow := func(i, submission, queue int, kind string) row {
		record := sess.records[i]
		st := record.Student
		if paths := record.SubmissionPaths; len(paths) > 0 &&
			(queue < 0 || !slices.Equal(sess.filePaths[queue], paths)) {
			if queue >= 0 {
				submission = -1
			}
			var available []string
			for _, path := range paths {
				if localFiles[path] {
					available = append(available, path)
				}
			}
			if len(available) > 0 {
				if queue >= 0 && sess.hw.GroupWork {
					available = input.DistinctGroupFiles(available, sess.queue[queue].ContentIDs)
				}
				submission = addExtra(available)
			}
		}
		return row{ID: st.ID, Name: st.Name, DisplayID: st.DisplayID(), Submission: submission, Queue: queue, Record: i, Kind: kind,
			Late: queue >= 0 && sess.queue[queue].CanvasLate}
	}
	for i, sub := range sess.queue {
		if sess.hw.GroupWork {
			if sess.hiddenSubmission(i) {
				continue
			}
			members := groups[sub.GroupKey()]
			if len(members) == 0 {
				rows = append(rows, row{ID: groupID(sub.GroupKey()), Name: filepath.Base(sub.Path), Submission: i, Queue: i, Record: -1, Kind: "group", Late: sub.CanvasLate})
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
	// Group records can still preview their shared upload outside the current source.
	for i, r := range sess.records {
		if seen[r.Student.ID] {
			continue
		}
		submission := -1
		if p := r.GroupKey; filepath.IsAbs(p) && (len(r.SubmissionPaths) == 0 || !localFiles[p]) {
			if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
				submission = addExtra([]string{p})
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
	// Don't reintroduce a removed submission as an unmatched roster row.
	for id := range sess.hiddenStudents {
		if index, ok := sess.class.Matches[id]; ok {
			matched[index] = true
		}
	}
	for i, member := range sess.class.Members {
		if !matched[i] && !seen[member.ID] && !sess.hiddenStudents[member.ID] {
			r := row{ID: fmt.Sprintf("\x1eroster/%d", i), Name: member.Name, DisplayID: member.DisplayID(), Submission: -1, Queue: -1, Record: -1, Kind: "roster"}
			if member.DisplayID() != "" {
				student := studentOf(member)
				r.RosterStudent = &student
			}
			rows = append(rows, r)
		}
	}
	sess.rows = rows
}

func (sess *session) hiddenSubmission(i int) bool {
	if sess.hw.GroupWork {
		_, joined := sess.joined[i]
		return joined
	}
	return i >= 0 && i < len(sess.queue) && sess.hiddenStudents[sess.queue[i].Student.ID]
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
		subs = append(subs, submission{i, studentOf(sub.Student), input.DistinctGroupFiles(sub.Files(), sub.ContentIDs), sess.attempts[i]})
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
	out := map[string]any{
		"homework": homeworkOf(sess.hw), "class": class, "records": recordsOf(sess.hw, sess.records),
		"source": sess.source, "reference": sess.reference, "prepared": sess.prepared, "generation": sess.generation,
		"submissions": subs, "files": files, "rows": sess.rows, "running": sess.running, "queued": len(sess.pending),
		"gradingPaused": sess.gradingPaused,
		"concurrency":   concurrency, "model": model, "match": match, "notice": sess.notice,
	}
	if sess.hw.GroupWork {
		out["groups"] = sess.reviewGroups()
		roster := make([]grader.Student, 0, len(sess.class.Members))
		for _, m := range sess.class.Members {
			roster = append(roster, grader.Student{ID: m.DisplayID(), Name: m.Name})
		}
		out["groupRoster"] = roster
	}
	return out
}

func (sess *session) jobView(i int) jobDTO {
	j := sess.jobs[i]
	// Copy mutable state; the snapshot is encoded after mu is released.
	out := jobDTO{Index: i, Issue: j.issue, IdentifyOnly: j.identifyOnly, Status: j.status, Error: j.err, Log: append([]logLine{}, j.log...), Drawings: maps.Clone(j.drawings),
		StartedAt: j.startedAt, FinishedAt: j.finishedAt, Grades: []grader.Grade{}}
	if j.instructor != nil {
		out.QuestionID = j.instructor.id
	}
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
