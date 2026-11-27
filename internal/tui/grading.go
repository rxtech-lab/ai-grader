package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

const (
	gradingLabel       = "Grading submission…"
	cancelGradingLabel = "Canceling grading…"
)

// gradingUpdate is either a status line from the provider or a live agent event.
type gradingUpdate struct {
	status string
	event  agent.Event
}

// gradingEntry is one block in the live grading log. Kind 0 is a status line.
type gradingEntry struct {
	kind   agent.EventKind
	itemID string
	text   string
}

type progressMsg struct {
	ctx    context.Context
	ch     <-chan gradingUpdate
	id     uint64
	update gradingUpdate
}

// animateMsg advances spinners. It is sent by Animate on a fixed cadence.
type animateMsg struct{}

// Animate drives spinner frames until ctx ends. Run it alongside the program.
func Animate(ctx context.Context, send func(tea.Msg)) {
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			send(animateMsg{})
		}
	}
}

func waitProgress(ctx context.Context, id uint64, ch <-chan gradingUpdate) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case update, open := <-ch:
			if !open {
				return nil
			}
			return progressMsg{ctx, ch, id, update}
		}
	}
}

func (m *model) startGrade() tea.Cmd {
	request := agent.Request{Homework: m.hw, Submission: m.queue[m.current], Model: m.modelID}
	classID := m.class.ID
	if m.hw.GroupWork {
		request.ClassMembers, request.GroupReference = m.class.Members, m.groupReference
	}
	db, provider := m.db, m.provider
	m.gradingLog, m.gradingTop, m.followGrading = nil, 0, true
	m.viewer.interrupted, m.viewer.reason = "", ""
	m.liveGrades, m.gradingStarted = map[int]grader.Grade{}, time.Now()
	m.liveDrawings = make(map[int]grader.PDFAnnotations)
	m.liveQuestion = nil
	progress := make(chan gradingUpdate, 1)
	type outcome struct {
		result   grader.Result
		book     storage.Gradebook
		recorded []grader.Grade
		err      error
	}
	cmd := perform(m, gradingLabel, func(ctx context.Context) (outcome, error) {
		defer close(progress)
		var graded outcome
		send := func(u gradingUpdate) {
			select {
			case progress <- u:
			case <-ctx.Done():
			}
		}
		request.Events = func(e agent.Event) error {
			// Group scores are provisional until membership is resolved atomically.
			if e.Kind == agent.EventGrade && !request.Homework.GroupWork {
				if err := db.SaveQuestionGrade(ctx, request.Homework, request.Submission.Student, e.Grade); err != nil {
					return err
				}
				graded.recorded = append(graded.recorded, e.Grade)
			}
			send(gradingUpdate{event: e})
			return nil
		}
		graded.result, graded.err = provider.Grade(ctx, request, func(text string) { send(gradingUpdate{status: text}) })
		if graded.err == nil {
			graded.err = ctx.Err()
		}
		if graded.err == nil {
			if request.Homework.GroupWork {
				graded.book, graded.err = db.SaveGroup(ctx, request.Homework, request.Submission, classID, graded.result)
			} else {
				graded.err = db.Save(ctx, request.Homework, request.Submission.Student, graded.result)
			}
		}
		return graded, nil
	}, func(m *model, graded outcome) tea.Cmd {
		if graded.err != nil {
			if errors.Is(graded.err, context.Canceled) {
				m.auto = false
				m.viewer.interrupted, m.viewer.reason = "canceled", ""
			} else {
				m.viewer.interrupted, m.viewer.reason = "error", graded.err.Error()
				m.message, m.messageKind = graded.err.Error(), gradingErrorMessage
			}
			if len(graded.recorded) > 0 {
				record := m.currentRecord()
				for _, g := range graded.recorded {
					m.liveGrades[g.Index] = g
					index := slices.IndexFunc(record.Grades, func(old grader.Grade) bool { return old.Index == g.Index })
					if index >= 0 {
						record.Grades[index] = g
					} else {
						record.Grades = append(record.Grades, g)
					}
				}
			}
			m.publishViewer(true)
			return nil
		}
		m.result = graded.result
		if m.hw.GroupWork {
			m.class, m.records = graded.book.Class, graded.book.Records
		} else {
			r := m.currentRecord()
			r.Grades, r.Feedback, r.Complete = slices.Clone(m.result.Grades), m.result.Feedback, true
		}
		m.saved++
		m.show(review)
		m.publishViewer(true)
		return m.autoAdvance()
	})
	m.publishViewer(false)
	return tea.Batch(cmd, waitProgress(m.ctx, m.operation, progress))
}

func (m *model) currentRecord() *grader.Record {
	student := m.queue[m.current].Student
	for i := range m.records {
		if m.records[i].Student.ID == student.ID {
			return &m.records[i]
		}
	}
	m.records = append(m.records, grader.Record{Student: student})
	return &m.records[len(m.records)-1]
}

// applyGradingUpdate folds a provider update into the live log. Streamed
// fragments that share an item extend the same block.
func (m *model) applyGradingUpdate(u gradingUpdate) {
	e := u.event
	if e.Kind == agent.EventQuestion || e.Kind == agent.EventGrade || e.Kind == agent.EventAnnotation {
		index := e.Grade.Index
		if index < 0 || index >= len(m.hw.Questions) {
			return
		}
		m.liveQuestion = &index
	}
	switch {
	case e.Kind == 0:
		if line := strings.Trim(clean(u.status), "\n"); strings.TrimSpace(line) != "" {
			m.gradingLog = append(m.gradingLog, gradingEntry{text: line})
		}
	case e.Kind == agent.EventGrade:
		m.liveGrades[e.Grade.Index] = e.Grade
		delete(m.liveDrawings, e.Grade.Index)
		m.gradingLog = append(m.gradingLog, gradingEntry{kind: e.Kind, text: strconv.Itoa(e.Grade.Index)})
	case e.Kind == agent.EventQuestion:
		m.gradingLog = append(m.gradingLog, gradingEntry{kind: e.Kind, text: fmt.Sprintf("Assessing Q%d · %s", e.Grade.Index+1, m.hw.Questions[e.Grade.Index].Title)})
	case e.Kind == agent.EventAnnotation:
		previous := m.liveDrawings[e.Grade.Index]
		m.liveDrawings[e.Grade.Index] = e.Grade.Annotations
		unit := "PDF marks"
		if len(e.Grade.Annotations) == 1 {
			unit = "PDF mark"
		}
		text := fmt.Sprintf("Q%d · %d %s", e.Grade.Index+1, len(e.Grade.Annotations), unit)
		for i, mark := range e.Grade.Annotations {
			if mark.Deducted == nil || *mark.Deducted <= 0 || i < len(previous) && reflect.DeepEqual(previous[i], mark) {
				continue
			}
			text += fmt.Sprintf("\n−%g · %s", *mark.Deducted, strings.TrimSpace(mark.Part+" "+mark.Note))
		}
		m.gradingLog = append(m.gradingLog, gradingEntry{kind: e.Kind, itemID: strconv.Itoa(e.Grade.Index), text: text})
	default:
		if n := len(m.gradingLog); n > 0 && m.gradingLog[n-1].kind == e.Kind && m.gradingLog[n-1].itemID == e.ItemID {
			m.gradingLog[n-1].text += e.Text
		} else if strings.TrimSpace(e.Text) != "" {
			m.gradingLog = append(m.gradingLog, gradingEntry{kind: e.Kind, itemID: e.ItemID, text: strings.TrimLeft(e.Text, "\n")})
		}
	}
}

func (m *model) isGrading() bool {
	return m.busy == gradingLabel || m.busy == cancelGradingLabel
}

func (m *model) gradingHelp() string {
	help := "↑/↓ scroll   End follow   O open in browser"
	if m.busy == gradingLabel {
		help += "   " + m.autoHelp() + "   Esc cancel"
	}
	return help
}

func (m *model) gradingWindow(help string) (lines []string, height, top int) {
	width, height, _ := m.gradingLayout(help)
	lines = m.gradingLines(width)
	last := max(0, len(lines)-height)
	if m.followGrading {
		return lines, height, last
	}
	return lines, height, min(m.gradingTop, last)
}

func (m *model) moveGradingLog(key string) {
	switch key {
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
	default:
		return
	}
	lines, height, top := m.gradingWindow(m.gradingHelp())
	last := max(0, len(lines)-height)
	switch key {
	case "up", "k":
		top--
	case "down", "j":
		top++
	case "pgup":
		top -= height
	case "pgdown":
		top += height
	case "home":
		top = 0
	case "end":
		top = last
	}
	m.gradingTop = max(0, min(top, last))
	m.followGrading = m.gradingTop == last
}

func (m *model) alreadyGraded() bool {
	sub := m.queue[m.current]
	if m.hw.GroupWork {
		found := false
		for _, r := range m.records {
			if r.GroupKey == sub.GroupKey() {
				if !r.Complete {
					return false
				}
				found = true
			}
		}
		return found
	}
	id := sub.Student.ID
	for _, r := range m.records {
		if r.Student.ID == id {
			return r.Complete
		}
	}
	return false
}

func (m *model) advance() tea.Cmd {
	return m.selectSubmission(m.current + 1)
}

func (m *model) skipSubmission() tea.Cmd {
	m.skipped++
	return m.advance()
}

func (m *model) selectSubmission(index int) tea.Cmd {
	m.timer++
	m.viewer.note = ""
	m.viewer.interrupted, m.viewer.reason = "", ""
	m.liveGrades, m.gradingLog, m.liveDrawings = nil, nil, nil
	m.liveQuestion = nil
	m.result = grader.Result{}
	m.current = index
	if m.current == len(m.queue) {
		m.show(finished)
		m.publishViewer(false)
		return nil
	}
	m.show(ready)
	return m.autoGrade()
}

func (m *model) autoGrade() tea.Cmd {
	if !m.auto {
		m.publishViewer(false)
		return nil
	}
	for m.current < len(m.queue) && m.alreadyGraded() {
		m.current++
		m.skipped++
	}
	if m.current == len(m.queue) {
		m.show(finished)
		m.publishViewer(false)
		return nil
	}
	return m.startGrade()
}
