package web

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
)

// A group links one hand-in to its selectable rows. Keep the original rows
// for individual edits, exports and clients that predate the hierarchy.
type reviewGroup struct {
	key    string   // Internal submission key, never accepted from a client.
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	File   string   `json:"file"`
	Queue  int      `json:"queue"`
	RowIDs []string `json:"rowIds"`
}

var teamNumber = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(group|team)[ _#-]*([0-9]+[a-z]?|[a-z])(?:[^a-z0-9]|$)`)
var canvasPrefix = regexp.MustCompile(`(?i)^[^_]+_(?:LATE_)?[0-9]+_[0-9]+_`)

// A filename is a label only. Never merge two reports or infer membership
// because of a team number, upload account, or shared filename.
func groupTitle(file string) string {
	stem := strings.TrimSuffix(file, filepath.Ext(file))
	if match := teamNumber.FindStringSubmatch(stem); match != nil {
		label := "Group"
		if strings.EqualFold(match[1], "team") {
			label = "Team"
		}
		return label + " " + strings.ToUpper(match[2])
	}
	if short := canvasPrefix.ReplaceAllString(stem, ""); short != "" {
		stem = short
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(stem, "_", " ")), " ")
}

func groupID(key string) string {
	return fmt.Sprintf("\x1egroup/%x", sha256.Sum256([]byte(key)))
}

// reviewGroups follows source order, then includes saved groups outside the
// current source. Unmatched roster rows never stand in for team members.
func (sess *session) reviewGroups() []reviewGroup {
	groups := make([]reviewGroup, 0, len(sess.queue))
	byKey := map[string]int{}
	for _, r := range sess.rows {
		var key, file string
		switch {
		case r.Queue >= 0:
			key = sess.queue[r.Queue].GroupKey()
			file = filepath.Base(key)
		case r.Record >= 0:
			rec := sess.records[r.Record]
			key, file = rec.GroupKey, rec.GroupFile
		}
		if key == "" {
			continue
		}
		i, ok := byKey[key]
		if !ok {
			i = len(groups)
			byKey[key] = i
			name := sess.groupNames[key]
			if name == "" && r.Record >= 0 {
				name = sess.records[r.Record].GroupName
			}
			if name == "" {
				name = groupTitle(file)
			}
			groups = append(groups, reviewGroup{key: key, ID: groupID(key), Name: name, File: file, Queue: r.Queue})
		}
		groups[i].RowIDs = append(groups[i].RowIDs, r.ID)
	}
	return groups
}

// An explicit selection of displayed reports also works after reopening a
// homework. It doesn't replace the source or prepare it for grading.
func (s *Server) identifyGroups(r *http.Request, in struct {
	HomeworkGeneration uint64   `json:"homeworkGeneration"`
	RowIDs             []string `json:"rowIds"`
}) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.op.Lock()
	defer sess.op.Unlock()
	sess.mu.Lock()
	if sess.closed || sess.generation != in.HomeworkGeneration {
		sess.mu.Unlock()
		return nil, httpError(http.StatusConflict, "the submissions changed; select the reports again")
	}
	if !sess.hw.GroupWork || len(in.RowIDs) == 0 {
		sess.mu.Unlock()
		return nil, httpError(http.StatusBadRequest, "select group reports to identify members")
	}
	selected := make(map[string]bool, len(in.RowIDs))
	for _, id := range in.RowIDs {
		selected[id] = true
	}
	added := 0
	for _, row := range sess.rows {
		if row.Kind == "group" && selected[row.ID] && sess.enqueueIdentification(row.Queue) {
			added++
		}
	}
	sess.mu.Unlock()
	if added > 0 {
		sess.pump()
	}
	return map[string]int{"queued": added}, nil
}

// Caller holds mu. Never convert an existing grading job to identification.
func (sess *session) enqueueIdentification(i int) bool {
	j := sess.jobs[i]
	if j.status == jobQueued || j.status == jobGrading || j.status == jobCanceling {
		return false
	}
	j.issue, j.retry = "", nil
	j.status, j.err, j.identifyOnly = jobQueued, "", true
	j.rev++
	sess.runStopped = false
	sess.pending = append(sess.pending, queuedGrade{index: i})
	return true
}

// Source import may also refresh known teams without any saved marks.
func (sess *session) identifyGroups() {
	sess.mu.Lock()
	marked := map[string]bool{}
	for _, r := range sess.records {
		if len(r.Grades) > 0 || r.Feedback != "" {
			marked[r.GroupKey] = true
		}
	}
	for i, sub := range sess.queue {
		if sess.hiddenSubmission(i) || marked[sub.GroupKey()] {
			continue
		}
		sess.enqueueIdentification(i)
	}
	sess.touch()
	sess.mu.Unlock()
	sess.pump()
}

func (sess *session) groupMembers(key string) []grader.Student {
	var students []grader.Student
	for _, r := range sess.records {
		if r.GroupKey == key {
			students = append(students, grader.Student{ID: r.Student.DisplayID(), Name: r.Student.Name})
		}
	}
	return students
}

// Rebuild from the original local file list. Never send paths from a remote
// gradebook to the provider unless this source actually contains them.
func (sess *session) restoreGroupUploads() {
	sess.joined = map[int]int{}
	owners := map[string]int{}
	for i, sub := range sess.queue {
		if i >= len(sess.filePaths) {
			return
		}
		owners[sub.Path] = i
		sess.queue[i].AdditionalPaths = sess.filePaths[i][1:]
	}
	restored := map[string]bool{}
	for _, r := range sess.records {
		owner, ok := owners[r.GroupKey]
		if !ok || restored[r.GroupKey] {
			continue
		}
		restored[r.GroupKey] = true
		paths := slices.Clone(sess.filePaths[owner])
		for _, p := range r.SubmissionPaths {
			other, ok := owners[p]
			if !ok || other == owner {
				continue
			}
			sess.joined[other] = owner
			paths = append(paths, sess.filePaths[other]...)
			sess.queue[owner].CanvasLate = sess.queue[owner].CanvasLate || sess.queue[other].CanvasLate
		}
		sess.queue[owner].AdditionalPaths = paths[1:]
	}
}

// Caller holds mu. A roster overlap is only a candidate: AttachGroupUpload
// verifies the entire team and its name again inside the write transaction.
func (sess *session) groupUploadOwner(sub grader.Submission, result grader.Result) (int, error) {
	members, _, err := sess.class.ResolveGroup(sess.hw.GradebookID(), sub.GroupKey(), result.Members, sess.records)
	if err != nil {
		return -1, &grader.GroupQuestion{Reason: err.Error()}
	}
	ids := map[string]bool{}
	for _, m := range members {
		ids[m.ID] = true
	}
	for _, r := range sess.records {
		if !ids[r.Student.ID] || r.GroupKey == "" || r.GroupKey == sub.GroupKey() {
			continue
		}
		for i, other := range sess.queue {
			if other.GroupKey() == r.GroupKey {
				return i, nil
			}
		}
		return -1, &grader.GroupQuestion{Reason: fmt.Sprintf("Open the existing team report %q together with this upload to verify the team.", r.GroupFile)}
	}
	return -1, nil
}

func withGroupUpload(owner, upload grader.Submission) grader.Submission {
	owner.AdditionalPaths = append(slices.Clone(owner.AdditionalPaths), upload.Files()...)
	return owner
}

// Called under groupSave so parallel identification results see each other's
// committed memberships. A partial intersection still needs instructor review.
func (sess *session) saveIdentification(ctx context.Context, req agent.Request, classID int64, result grader.Result) error {
	db := sess.srv.db
	sub := req.Submission
	sess.mu.Lock()
	owner, err := sess.groupUploadOwner(sub, result)
	if owner >= 0 {
		sub = withGroupUpload(sess.queue[owner], sub)
	}
	sess.mu.Unlock()
	if err != nil {
		return err
	}
	if owner >= 0 {
		_, err = db.AttachGroupUpload(ctx, req.Homework, sub, classID, result)
	} else {
		_, err = db.SaveGroupMembership(ctx, req.Homework, sub, classID, result)
	}
	return err
}

type instructorQuestion struct {
	options     []string
	multiSelect bool
	id          uint64
	answer      chan string
}

func (sess *session) waitForInstructor(ctx context.Context, j *job, question agent.InstructorQuestion) (string, error) {
	issue := strings.TrimSpace(question.Unresolved)
	if issue == "" || len(issue) > 8000 {
		return "", errors.New("the agent did not provide a short clarification question")
	}
	sess.mu.Lock()
	if sess.closed || j.status != jobGrading || ctx.Err() != nil {
		sess.mu.Unlock()
		return "", context.Canceled
	}
	if j.instructor != nil {
		sess.mu.Unlock()
		return "", errors.New("an instructor question is already pending")
	}
	j.rev++
	pending := &instructorQuestion{id: j.rev, options: question.Options, multiSelect: question.MultiSelect, answer: make(chan string, 1)}
	j.instructor, j.issue = pending, issue
	applyEvent(j, sess.hw, "Waiting for instructor: "+issue, agent.Event{})
	sess.notify()
	sess.mu.Unlock()

	select {
	case answer := <-pending.answer:
		return answer, ctx.Err()
	case <-ctx.Done():
		sess.mu.Lock()
		if j.instructor == pending {
			j.instructor, j.issue = nil, ""
			j.rev++
			sess.notify()
		}
		sess.mu.Unlock()
		return "", ctx.Err()
	}
}

func (s *Server) answerGroupQuestion(r *http.Request, in struct {
	Generation uint64 `json:"homeworkGeneration"`
	QuestionID uint64 `json:"questionId"`
	Index      int    `json:"index"`
	Issue      string `json:"issue"`
	Answer     string `json:"answer"`
}) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	answer := strings.TrimSpace(in.Answer)
	if answer == "" || len(answer) > 8000 {
		return nil, httpError(400, "enter a short clarification")
	}
	sess.op.Lock()
	defer sess.op.Unlock()
	sess.mu.Lock()
	if sess.closed || sess.generation != in.Generation || in.Index < 0 || in.Index >= len(sess.jobs) || sess.hiddenSubmission(in.Index) {
		sess.mu.Unlock()
		return nil, httpError(409, "the hand-in changed. Reopen the question")
	}
	j := sess.jobs[in.Index]
	if pending := j.instructor; pending != nil && j.status == jobGrading && pending.id == in.QuestionID && j.issue == in.Issue {
		j.instructor, j.issue = nil, ""
		j.rev++
		applyEvent(j, sess.hw, "Instructor: "+answer, agent.Event{})
		pending.answer <- answer
		sess.notify()
		sess.mu.Unlock()
		return map[string]bool{"continued": true}, nil
	}
	if in.QuestionID != 0 || !sess.hw.GroupWork || j.retry == nil || j.issue != in.Issue || j.status != jobError {
		sess.mu.Unlock()
		return nil, httpError(409, "this question is no longer pending")
	}
	q := *j.retry
	q.clarification += "\nQuestion: " + j.issue + "\nInstructor: " + answer
	j.status, j.err, j.issue, j.retry = jobQueued, "", "", nil
	j.rev++
	sess.runStopped = false
	sess.pending = append(sess.pending, q)
	sess.touch()
	sess.mu.Unlock()
	sess.pump()
	return map[string]int{"queued": 1}, nil
}

// Prioritize queued identification and keep it from overlapping assessment:
// identification can merge uploads that an assessment is about to save.
// Unanswered questions can rejoin the queue through answerGroupQuestion.
func (sess *session) nextGroupJob() bool {
	next := slices.IndexFunc(sess.pending, func(q queuedGrade) bool { return sess.jobs[q.index].identifyOnly })
	identifying := next >= 0
	for _, j := range sess.jobs {
		if (j.status == jobGrading || j.status == jobCanceling) && j.identifyOnly != identifying {
			return false
		}
	}
	if identifying {
		sess.pending[0], sess.pending[next] = sess.pending[next], sess.pending[0]
	}
	return true
}

// Assessment must supply an individual result for every confirmed member.
// An explicit regrade must not silently drop a teammate or their marks.
func (sess *session) checkConfirmedTeam(req agent.Request, result grader.Result) error {
	if len(req.GroupMembers) == 0 {
		return nil
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	key := req.Submission.GroupKey()
	students, _, err := sess.class.ResolveGroup(req.Homework.GradebookID(), key, result.Members, sess.records)
	if err != nil {
		return &grader.GroupQuestion{Reason: err.Error()}
	}
	confirmed := map[string]bool{}
	for _, r := range sess.records {
		if r.GroupKey == key {
			confirmed[r.Student.ID] = true
		}
	}
	for _, m := range students {
		delete(confirmed, m.ID)
	}
	if len(confirmed) > 0 || len(students) != len(req.GroupMembers) {
		return &grader.GroupQuestion{Reason: "The assessment and the confirmed team have different members. Which students should receive individual scores? Update the team first if the roster has changed."}
	}
	return nil
}

func (s *Server) renameGroup(r *http.Request, in struct {
	HomeworkGeneration uint64 `json:"homeworkGeneration"`
	GroupID            string `json:"groupId"`
	Original           string `json:"original"`
	Name               string `json:"name"`
}) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.op.Lock()
	defer sess.op.Unlock()
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if !sess.closed && sess.hw.GroupWork && sess.generation == in.HomeworkGeneration {
		for _, g := range sess.reviewGroups() {
			if g.ID != in.GroupID || g.Name != in.Original {
				continue
			}
			if g.Queue >= 0 {
				switch sess.jobs[g.Queue].status {
				case jobQueued, jobGrading, jobCanceling:
					return nil, httpError(http.StatusConflict, "finish or cancel this group’s current job before renaming")
				}
			}
			if err := s.db.RenameGroup(r.Context(), sess.hw, g.key, g.Name, in.Name); err != nil {
				return nil, err
			}
			name := strings.TrimSpace(in.Name)
			sess.groupNames[g.key] = name
			for i, record := range sess.records {
				if record.GroupKey == g.key {
					sess.records[i].GroupName = name
				}
			}
			sess.touch()
			return nil, nil
		}
	}
	return nil, httpError(http.StatusConflict, "the group changed; reopen the group menu")
}
