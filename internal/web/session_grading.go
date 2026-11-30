package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/runner"
)

func (s *Server) grade(r *http.Request, in struct {
	Indices            []int   `json:"indices"`
	SkipCompleted      bool    `json:"skipCompleted"`
	RegradeInstruction string  `json:"regradeInstruction"`
	HomeworkGeneration *uint64 `json:"homeworkGeneration"`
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
	if in.HomeworkGeneration != nil && *in.HomeworkGeneration != sess.generation {
		sess.mu.Unlock()
		return nil, httpError(http.StatusConflict, "the submissions changed; reopen the grading sheet")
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
			if err := db.SaveQuestionGrade(ctx, req.Homework, req.Submission.Student, e.Grade, req.Submission.Files()...); err != nil {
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
			err = db.Save(ctx, req.Homework, req.Submission.Student, result, req.Submission.Files()...)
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
