package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
)

func (m *model) loadInput(path string) tea.Cmd {
	if m.page == specPath {
		return perform(m, "Reading homework…", func(context.Context) (grader.Homework, error) { return input.ReadHomework(path) }, func(m *model, hw grader.Homework) tea.Cmd {
			m.spec, m.hw = path, hw
			return m.form(folderPath, "", "./submissions")
		})
	}
	type roster struct {
		submissions []grader.Submission
		records     []grader.Record
	}
	db, hw := m.db, m.hw
	return perform(m, "Loading submissions…", func(ctx context.Context) (roster, error) {
		subs, err := input.Submissions(path)
		if err != nil {
			return roster{}, err
		}
		if err := db.Prepare(ctx, hw, subs); err != nil {
			return roster{}, err
		}
		records, err := db.Records(ctx, hw.ID)
		return roster{subs, records}, err
	}, func(m *model, data roster) tea.Cmd {
		m.queue, m.records = data.submissions, data.records
		m.current, m.saved, m.skipped = 0, 0, 0
		m.show(ready)
		return nil
	})
}

const gradingLabel = "Grading submission…"

type progressMsg struct {
	ctx  context.Context
	ch   <-chan string
	id   uint64
	text string
}

func waitProgress(ctx context.Context, id uint64, ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case text, open := <-ch:
			if !open {
				return nil
			}
			return progressMsg{ctx, ch, id, text}
		}
	}
}

func (m *model) startGrade() tea.Cmd {
	request := agent.Request{Homework: m.hw, Submission: m.queue[m.current], Model: m.modelID}
	db, provider := m.db, m.provider
	m.progress = ""
	progress := make(chan string, 1)
	cmd := perform(m, gradingLabel, func(ctx context.Context) (grader.Result, error) {
		defer close(progress)
		result, err := provider.Grade(ctx, request, func(text string) {
			select {
			case progress <- text:
			case <-ctx.Done():
			}
		})
		if err != nil {
			return grader.Result{}, err
		}
		if err := ctx.Err(); err != nil {
			return grader.Result{}, err
		}
		return result, db.Save(ctx, request.Homework, request.Submission.Student, result)
	}, func(m *model, result grader.Result) tea.Cmd {
		m.result = result
		m.saved++
		m.show(review)
		return m.autoAdvance()
	})
	return tea.Batch(cmd, waitProgress(m.ctx, m.operation, progress))
}

func (m *model) alreadyGraded() bool {
	id := m.queue[m.current].Student.ID
	for _, r := range m.records {
		if r.Student.ID == id {
			return r.Complete
		}
	}
	return false
}

func (m *model) advance() tea.Cmd {
	m.timer++
	m.current++
	if m.current == len(m.queue) {
		m.show(finished)
		return nil
	}
	m.show(ready)
	return m.autoGrade()
}

func (m *model) autoGrade() tea.Cmd {
	if !m.auto {
		return nil
	}
	for m.current < len(m.queue) && m.alreadyGraded() {
		m.current++
		m.skipped++
	}
	if m.current == len(m.queue) {
		m.show(finished)
		return nil
	}
	return m.startGrade()
}
