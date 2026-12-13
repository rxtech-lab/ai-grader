package web

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/runner"
)

func (s *Server) grade(r *http.Request, in struct {
	Team               *gradingTeam `json:"gradingTeam"`
	ReviewSaved        bool         `json:"reviewSaved"`
	Indices            []int        `json:"indices"`
	SkipCompleted      bool         `json:"skipCompleted"`
	RegradeInstruction string       `json:"regradeInstruction"`
	HomeworkGeneration *uint64      `json:"homeworkGeneration"`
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
	if in.ReviewSaved && (in.Team == nil || !in.Team.Enabled || len(in.Indices) != 1) {
		return nil, errors.New("select one graded submission and a reviewer")
	}
	if err := s.validateReviewers(in.Team); err != nil {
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
	if in.ReviewSaved && (indices[0] < 0 || indices[0] >= len(sess.queue) || !sess.alreadyGraded(indices[0])) {
		sess.mu.Unlock()
		return nil, httpError(http.StatusConflict, "the saved grades changed; reopen the grading sheet")
	}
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
		// Resolve distinct reports before any of them can score the same team.
		preflight := sess.hw.GroupWork && len(sess.queue) > 1 && len(sess.groupMembers(sess.queue[i].GroupKey())) == 0
		j.issue, j.retry, j.reviewing = "", nil, in.ReviewSaved
		j.status, j.err, j.identifyOnly = jobQueued, "", preflight
		j.rev++
		sess.pending = append(sess.pending, queuedGrade{team: in.Team, reviewSaved: in.ReviewSaved, index: i, gradeAfter: preflight, regradeInstruction: instruction, skipCompleted: in.SkipCompleted})
		added++
	}
	if added > 0 {
		sess.runStopped = false
	}
	sess.touch()
	sess.mu.Unlock()
	if added > 0 && in.Team != nil {
		s.prefs.SetLastReviewers(*in.Team)
	}
	sess.pump()
	return map[string]int{"queued": added}, nil
}

func (s *Server) setGradingPaused(r *http.Request, in struct {
	Paused             *bool  `json:"paused"`
	HomeworkGeneration uint64 `json:"homeworkGeneration"`
}) (any, error) {
	if in.Paused == nil {
		return nil, httpError(http.StatusBadRequest, "specify whether to pause grading")
	}
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	if sess.closed || sess.generation != in.HomeworkGeneration {
		sess.mu.Unlock()
		return nil, httpError(http.StatusConflict, "the submissions changed; reopen the grading controls")
	}
	paused := *in.Paused
	if paused == sess.gradingPaused || (paused && sess.running == 0 && len(sess.pending) == 0) {
		sess.mu.Unlock()
		return nil, nil
	}
	sess.gradingPaused = paused
	sess.touch()
	sess.mu.Unlock()
	if !paused {
		sess.pump()
	}
	return nil, nil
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
	primary, model, limit, defaults := sess.srv.gradingPlan()
	sess.mu.Lock()
	defer sess.mu.Unlock()
	for !sess.closed && !sess.gradingPaused && sess.running < limit && len(sess.pending) > 0 {
		if sess.hw.GroupWork && !sess.nextGroupJob() {
			break
		}
		queued := sess.pending[0]
		team := defaults
		if queued.team != nil {
			team = *queued.team
			team.Instructions = defaults.Instructions
		}
		i := queued.index
		ctx, cancel := context.WithCancel(sess.srv.ctx)
		var attempt *runner.Handle
		identifyOnly := sess.jobs[i].identifyOnly
		if mgr := sess.srv.sandboxes; mgr != nil && (!identifyOnly || mgr.Settings().Enabled && mgr.Admission() == nil) {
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
		j := &job{reviewing: queued.reviewSaved, identifyOnly: identifyOnly, attempt: attempt, done: make(chan struct{}), status: jobGrading, cancel: cancel, startedAt: time.Now().UnixMilli(), grades: map[int]grader.Grade{}, drawings: map[int]grader.PDFAnnotations{}, rev: sess.jobs[i].rev + 1}
		sess.jobs[i] = j
		sess.running++
		req := agent.Request{IdentifyOnly: identifyOnly, Homework: sess.hw, Submission: sess.queue[i], Model: model, RegradeInstruction: queued.regradeInstruction}
		if sess.hw.GroupWork {
			req.ClassMembers, req.GroupReference = sess.class.Members, sess.reference
			req.Clarification = queued.clarification
			if !identifyOnly {
				req.GroupMembers = sess.groupMembers(req.Submission.GroupKey())
			}
		}
		var saved *grader.Result
		if queued.reviewSaved {
			saved = sess.savedAssessment(i)
		}
		sess.srv.workers.Add(1)
		go sess.run(ctx, queued, j, req, primary, team, saved, sess.class.ID, sess.generation)
	}
	sess.touch()
}

func (sess *session) run(ctx context.Context, queued queuedGrade, j *job, req agent.Request, primary string, team gradingTeam, saved *grader.Result, classID int64, generation uint64) {
	defer sess.srv.workers.Done()
	defer close(j.done)
	parentCtx, attempt := ctx, j.attempt
	if attempt != nil {
		var detach context.CancelFunc
		ctx, detach = attempt.Context(ctx)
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
		// Reviewed scores and group scores must be committed atomically.
		streamSave := !req.Homework.GroupWork && !team.Enabled
		if e.Kind == agent.EventGrade && streamSave {
			if err := db.SaveQuestionGrade(ctx, req.Homework, req.Submission.Student, e.Grade, req.Submission.Files()...); err != nil {
				return err
			}
		}
		update(func() { applyEvent(j, req.Homework, "", e) })
		if e.Kind == agent.EventGrade && streamSave {
			sess.refreshRecords(ctx)
		}
		return nil
	}
	progress := func(text string) { update(func() { applyEvent(j, req.Homework, text, agent.Event{}) }) }
	req.AskInstructor = func(ctx context.Context, issue agent.InstructorQuestion) (string, error) {
		return sess.waitForInstructor(ctx, j, issue)
	}
	var result grader.Result
	var err error
	if attempt != nil {
		err = attempt.Start(ctx)
		if err == nil && attempt.Enabled() {
			req.Sandbox = attempt
		} else if err != nil && req.IdentifyOnly && parentCtx.Err() == nil {
			err = errors.Join(err, attempt.Finish(err))
			progress("Identification workspace unavailable. Continuing with the supplied evidence: " + err.Error())
			ctx, attempt, err = parentCtx, nil, nil
		}
	}
	savedSub := req.Submission
	if req.Homework.GroupWork {
		req.Submission.AdditionalPaths = input.DistinctGroupFiles(savedSub.Files(), savedSub.ContentIDs)[1:]
		req.Submission.ContentIDs = nil
	}
	if err == nil && req.IdentifyOnly && req.Sandbox.Enabled() {
		paths := req.Submission.Files()
		if req.GroupReference != "" && !strings.HasPrefix(req.GroupReference, "https://") {
			paths = append(slices.Clone(paths), req.GroupReference)
		}
		if stageErr := req.Sandbox.StageUploads(ctx, paths); stageErr != nil {
			progress("Could not copy files to the identification workspace: " + stageErr.Error())
		}
	}
	if err == nil && queued.reviewSaved && saved == nil {
		err = errors.New("saved grades unavailable; reopen the grading sheet")
	}
	if err == nil {
		result, err = sess.srv.gradeWithTeam(ctx, req, primary, team, saved, progress, func() {
			update(func() {
				j.reviewing = true
				j.grades = map[int]grader.Grade{}
				j.drawings = map[int]grader.PDFAnnotations{}
				j.question = nil
			})
		})
	}
	if err == nil {
		err = ctx.Err()
	}
	req.Submission = savedSub
	if req.Homework.GroupWork {
		sess.groupSave.Lock()
	}
	if err == nil {
		if req.IdentifyOnly {
			err = sess.saveIdentification(ctx, req, classID, result)
		} else if req.Homework.GroupWork {
			err = sess.checkConfirmedTeam(req, result)
			if err == nil && queued.skipCompleted {
				_, err = db.SavePendingGroup(ctx, req.Homework, req.Submission, classID, result)
			} else if err == nil {
				_, err = db.SaveGroup(ctx, req.Homework, req.Submission, classID, result)
			}
		} else {
			err = db.Save(ctx, req.Homework, req.Submission.Student, result, req.Submission.Files()...)
		}
	}
	if attempt != nil {
		err = errors.Join(err, attempt.Finish(err))
	}
	refresh, stopRefresh := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	sess.refreshRecords(refresh)
	stopRefresh()
	if req.Homework.GroupWork {
		sess.groupSave.Unlock()
	}
	sess.mu.Lock()
	canceled := ctx.Err() != nil || j.status == jobCanceling
	j.cancel()
	j.finishedAt = time.Now().UnixMilli()
	settleTools(j, err == nil)
	enqueuedFollowup := false
	switch {
	case err == nil:
		j.status = jobDone
		if queued.gradeAfter && !canceled && sess.generation == generation && !sess.closed {
			i := queued.index
			if owner, ok := sess.joined[i]; ok {
				i = owner
			}
			target := sess.jobs[i]
			if target != j && target.status == jobQueued && queued.clarification != "" {
				for k := range sess.pending {
					if sess.pending[k].index == i {
						sess.pending[k].clarification += queued.clarification
					}
				}
			}
			if target.status == jobIdle || target == j || (target.status == jobDone && target.identifyOnly) {
				if !queued.skipCompleted || !sess.alreadyGraded(i) {
					queued.index, queued.gradeAfter = i, false
					target.status, target.identifyOnly = jobQueued, false
					target.rev++
					sess.pending = append(sess.pending, queued)
					enqueuedFollowup = true
				}
			}
		}
		if result.Usage.Model != "" || result.Usage.InputTokens > 0 {
			j.log = append(j.log, logLine{Kind: "status", Text: fmt.Sprintf("Finished · %d input, %d output tokens", result.Usage.InputTokens, result.Usage.OutputTokens)})
		}
	case canceled || errors.Is(err, context.Canceled):
		j.status = jobCanceled
	default:
		j.status, j.err = jobError, err.Error()
		var question *grader.GroupQuestion
		if errors.As(err, &question) {
			j.issue = question.Reason
		}
		if j.issue != "" {
			j.retry = &queued
		}
	}
	j.rev++
	var completed *gradingCompleteEvent
	if sess.generation == generation {
		switch {
		case err == nil:
			if !req.IdentifyOnly {
				sess.runStats.graded++
			} else if !enqueuedFollowup {
				sess.runStats.identified++
			}
		case canceled || errors.Is(err, context.Canceled):
			sess.runStats.canceled++
		case j.issue != "":
			sess.runStats.needsInput++
		default:
			sess.runStats.failed++
		}
		sess.running--
		if sess.running == 0 && len(sess.pending) == 0 && !sess.closed {
			completed = sess.finishRunLocked()
		}
	}
	sess.touch()
	sess.mu.Unlock()
	if completed != nil {
		sess.srv.publishGradingComplete(*completed)
	}
	sess.pump()
}

// settleTools closes tool lines that never reported a result, so a finished
// job never shows a call as still running.
func settleTools(j *job, ok bool) {
	for i := range j.log {
		if j.log[i].Kind == "tool" && j.log[i].Status == "running" {
			j.log[i].Status = "canceled"
			if ok {
				j.log[i].Status = "succeeded"
			}
		}
	}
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
	case agent.EventTool:
		detail := strings.TrimSpace(e.ToolError)
		// A call reports once when it starts and again when it settles; the
		// second report updates the original line in place.
		for i := len(j.log) - 1; i >= 0 && e.ItemID != ""; i-- {
			if j.log[i].event == agent.EventTool && j.log[i].itemID == e.ItemID {
				j.log[i].Status = e.ToolStatus
				j.log[i].ToolError = detail
				return
			}
		}
		if strings.TrimSpace(e.Text) != "" {
			appendLine(logLine{
				Kind: "tool", Text: e.Text, Status: e.ToolStatus, ToolError: detail, itemID: e.ItemID, event: e.Kind,
			})
		}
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
	Indices            []int   `json:"indices"`
	HomeworkGeneration *uint64 `json:"homeworkGeneration"`
}) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed || (in.HomeworkGeneration != nil && *in.HomeworkGeneration != sess.generation) {
		return nil, httpError(http.StatusConflict, "the submissions changed; reopen the grading controls")
	}
	all := len(in.Indices) == 0
	if all {
		sess.gradingPaused = false
		sess.runStopped = true
	}
	want := map[int]bool{}
	for _, i := range in.Indices {
		want[i] = true
	}
	kept := sess.pending[:0]
	for _, queued := range sess.pending {
		i := queued.index
		if all || want[i] {
			sess.jobs[i].status, sess.jobs[i].identifyOnly = jobIdle, false
			sess.jobs[i].rev++
			continue
		}
		kept = append(kept, queued)
	}
	clear(sess.pending[len(kept):])
	sess.pending = kept
	for i, j := range sess.jobs {
		if (all || want[i]) && j.retry != nil && j.retry.gradeAfter {
			j.retry.gradeAfter = false
		}
		if (all || want[i]) && j.status == jobGrading {
			j.status = jobCanceling
			j.rev++
			j.cancel()
		}
	}
	if sess.running == 0 && len(sess.pending) == 0 {
		sess.runStats = gradingRunStats{}
		sess.runStopped = false
	}
	sess.touch()
	return nil, nil
}

func (sess *session) jobView(i int) jobDTO {
	j := sess.jobs[i]
	// Copy mutable state; the snapshot is encoded after mu is released.
	out := jobDTO{Reviewing: j.reviewing, Index: i, Issue: j.issue, IdentifyOnly: j.identifyOnly, Status: j.status, Error: j.err, Log: append([]logLine{}, j.log...), Drawings: maps.Clone(j.drawings),
		StartedAt: j.startedAt, FinishedAt: j.finishedAt, Grades: []grader.Grade{}}
	if j.instructor != nil {
		out.QuestionID = j.instructor.id
		out.QuestionOptions = j.instructor.options
		out.MultiSelect = j.instructor.multiSelect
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
