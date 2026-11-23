// Package tui implements the interactive grading, review, export and usage screens.
package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

type screen int

const (
	home screen = iota
	models
	specPath
	folderPath
	ready
	review
	finished
	homeworks
	students
	questions
	overallFeedback
	detail
	editScore
	confirmScore
	scope
	format
	preview
	destination
	confirmReplace
	usage
	usageDetail
)

var modes = []string{"Grade", "Export", "View", "Usage"}

type model struct {
	ctx             context.Context
	db              *storage.Store
	provider        agent.Provider
	modelChoices    []agent.Model
	preset, modelID string
	page            screen
	mode            string
	width, height   int
	cursor, scroll  int
	field           textinput.Model
	search          string
	editingSearch   bool
	message         string

	busy      string
	cancel    context.CancelFunc
	operation uint64

	hw                                         grader.Homework
	assignments                                []grader.Homework
	records                                    []grader.Record
	studentIndex, studentCursor, questionIndex int
	draft                                      grader.Grade
	gradedOnly                                 bool
	ext                                        string

	spec                    string
	queue                   []grader.Submission
	current, saved, skipped int
	auto                    bool
	timer                   uint64
	result                  grader.Result
	progress                string
}

func New(ctx context.Context, db *storage.Store, provider agent.Provider, preset string) tea.Model {
	return &model{ctx: ctx, db: db, provider: provider, preset: preset, modelID: preset, width: 80, height: 24}
}

func (m *model) Init() tea.Cmd { return nil }

func (m *model) show(page screen) {
	m.page, m.cursor, m.scroll = page, 0, 0
	m.editingSearch = false
	m.field.Blur()
}

func (m *model) form(page screen, value, placeholder string) tea.Cmd {
	m.show(page)
	m.field = textinput.New()
	m.field.Prompt = "› "
	m.field.Placeholder = placeholder
	m.field.Width = max(4, min(m.width-9, 84))
	m.field.SetValue(value)
	m.field.CursorEnd()
	return m.field.Focus()
}

func (m *model) reset() {
	*m = model{ctx: m.ctx, db: m.db, provider: m.provider, preset: m.preset, modelID: m.preset, width: m.width, height: m.height, operation: m.operation + 1, timer: m.timer + 1}
}

type completed struct {
	id    uint64
	apply func(*model) tea.Cmd
	err   error
}

func perform[T any](m *model, label string, work func(context.Context) (T, error), then func(*model, T) tea.Cmd) tea.Cmd {
	m.operation++
	id := m.operation
	ctx, cancel := context.WithCancel(m.ctx)
	m.busy, m.cancel = label, cancel
	return func() tea.Msg {
		value, err := work(ctx)
		return completed{id, func(m *model) tea.Cmd { return then(m, value) }, err}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.field.Width = max(4, min(m.width-9, 84))
	case completed:
		if msg.id != m.operation || m.busy == "" {
			break
		}
		m.cancel()
		m.busy, m.cancel = "", nil
		if msg.err != nil {
			m.auto = false
			if !errors.Is(msg.err, context.Canceled) {
				m.message = msg.err.Error()
			}
			break
		}
		return m, msg.apply(m)
	case progressMsg:
		if m.busy != "" && m.operation == msg.id {
			m.progress = msg.text
			return m, waitProgress(msg.ctx, msg.id, msg.ch)
		}
	case advanceMsg:
		if msg.id == m.timer && m.auto && m.page == review && m.busy == "" {
			return m, m.advance()
		}
	case tea.KeyMsg:
		key := msg.String()
		if key == "ctrl+c" {
			if m.cancel != nil {
				m.cancel()
			}
			return m, tea.Quit
		}
		if m.busy != "" {
			if m.busy == gradingLabel {
				switch key {
				case "shift+tab":
					m.auto = !m.auto
				case "esc":
					m.auto = false
					m.cancel()
					m.busy = "Canceling grading…"
				}
			}
			return m, nil
		}
		if m.message != "" {
			m.message = ""
			return m, nil
		}
		if key == "esc" {
			return m, m.back()
		}
		if m.page == students && m.editingSearch {
			if key == "enter" {
				m.editingSearch = false
				m.field.Blur()
				return m, nil
			}
			var cmd tea.Cmd
			m.field, cmd = m.field.Update(msg)
			m.search = m.field.Value()
			m.cursor = 0
			return m, cmd
		}
		if m.isForm() {
			if (key == "tab" || key == "right" && m.field.Position() == len([]rune(m.field.Value()))) && m.page != editScore {
				m.field.SetValue(completePath(m.field.Value()))
				m.field.CursorEnd()
				break
			}
			if key == "enter" {
				return m, m.submit()
			}
			var cmd tea.Cmd
			m.field, cmd = m.field.Update(msg)
			return m, cmd
		}
		switch key {
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
			m.move(key)
		case "enter", "y", "Y":
			return m, m.selectItem(key)
		case "e", "E":
			if m.page == detail {
				g := m.grade()
				return m, m.form(editScore, fmt.Sprint(g.Score), "Score")
			}
		case "/":
			if m.page == students {
				cmd := m.form(students, m.search, "Student name or ID")
				m.editingSearch = true
				return m, cmd
			}
		case "shift+tab":
			switch m.page {
			case ready:
				m.auto = !m.auto
				return m, m.autoGrade()
			case review:
				m.auto = !m.auto
				return m, m.autoAdvance()
			}
		case "n", "N":
			switch m.page {
			case ready:
				m.skipped++
				return m, m.advance()
			case confirmScore, confirmReplace:
				return m, m.back()
			}
		case "q":
			if m.page == home {
				return m, tea.Quit
			}
			m.reset()
		}
	default:
		if m.isForm() || m.editingSearch {
			var cmd tea.Cmd
			m.field, cmd = m.field.Update(msg)
			if m.editingSearch && m.search != m.field.Value() {
				m.search = m.field.Value()
				m.cursor = 0
			}
			return m, cmd
		}
	}
	return m, nil
}

func (m *model) isForm() bool {
	return m.page == specPath || m.page == folderPath || m.page == editScore || m.page == destination
}

func (m *model) selectItem(key string) tea.Cmd {
	if key != "enter" && m.page != ready && m.page != review && m.page != confirmScore && m.page != confirmReplace {
		return nil
	}
	switch m.page {
	case home:
		m.mode = modes[m.cursor]
		if m.mode == "Grade" {
			if catalog, ok := m.provider.(agent.ModelCatalog); ok && m.preset == "" {
				m.show(models)
				return perform(m, "Loading grading models…", catalog.Models, func(m *model, choices []agent.Model) tea.Cmd {
					m.modelChoices = choices
					return nil
				})
			}
			return m.form(specPath, m.spec, "./homework.yaml")
		}
		return perform(m, "Loading homework…", m.db.Homeworks, func(m *model, hw []grader.Homework) tea.Cmd {
			m.assignments = hw
			m.show(homeworks)
			return nil
		})
	case models:
		m.modelID = ""
		if m.cursor > 0 {
			m.modelID = m.modelChoices[m.cursor-1].ID
		}
		return m.form(specPath, m.spec, "./homework.yaml")
	case homeworks:
		if len(m.assignments) == 0 {
			return nil
		}
		hw := m.assignments[m.cursor]
		db := m.db
		return perform(m, "Loading records…", func(ctx context.Context) ([]grader.Record, error) { return db.Records(ctx, hw.ID) }, func(m *model, records []grader.Record) tea.Cmd {
			m.hw, m.records = hw, records
			m.search = ""
			switch m.mode {
			case "Export":
				m.show(scope)
			case "View":
				m.show(students)
			case "Usage":
				m.show(usage)
			}
			return nil
		})
	case ready:
		return m.startGrade()
	case review:
		return m.advance()
	case finished:
		m.reset()
	default:
		return m.selectRecord()
	}
	return nil
}

func (m *model) back() tea.Cmd {
	switch m.page {
	case home:
		return tea.Quit
	case specPath:
		if _, ok := m.provider.(agent.ModelCatalog); ok && m.preset == "" {
			m.show(models)
		} else {
			m.reset()
		}
	case folderPath:
		return m.form(specPath, m.spec, "./homework.yaml")
	case students:
		if m.editingSearch {
			m.editingSearch = false
			m.field.Blur()
			return nil
		}
		m.show(homeworks)
	case questions:
		m.show(students)
		m.cursor = m.studentCursor
	case overallFeedback:
		m.show(questions)
		m.cursor = len(m.hw.Questions)
	case detail:
		m.show(questions)
		m.cursor = m.questionIndex
	case editScore:
		m.show(detail)
	case confirmScore:
		return m.form(editScore, fmt.Sprint(m.draft.Score), "Score")
	case usageDetail:
		m.show(usage)
		m.cursor = m.studentCursor
	case scope, usage:
		m.show(homeworks)
	case format:
		m.show(scope)
	case preview:
		m.show(format)
	case destination:
		m.show(preview)
	case confirmReplace:
		return m.form(destination, m.field.Value(), "Export path")
	default:
		m.reset()
	}
	return nil
}

func (m *model) submit() tea.Cmd {
	path := strings.TrimSpace(m.field.Value())
	switch m.page {
	case specPath, folderPath:
		if path == "" {
			m.message = "Enter a path to continue."
			return nil
		}
		return m.loadInput(path)
	case editScore:
		return m.prepareEdit(path)
	case destination:
		return m.writeExport(path)
	}
	return nil
}

func completePath(value string) string {
	dir, prefix := filepath.Split(value)
	dirForRead := dir
	if dirForRead == "" {
		dirForRead = "."
	}
	entries, err := os.ReadDir(dirForRead)
	if err != nil {
		return value
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			if e.IsDir() {
				return dir + e.Name() + string(os.PathSeparator)
			}
			return dir + e.Name()
		}
	}
	return value
}

func (m *model) move(key string) {
	n := len(m.items())
	pos := &m.cursor
	if m.page == detail || m.page == review || m.page == overallFeedback || m.page == usageDetail {
		pos = &m.scroll
		n = max(1, len(m.detailLines())-m.listHeight()+1)
	}
	offset := 1
	switch key {
	case "up", "k":
		offset = -1
	case "pgup":
		offset = -m.listHeight()
	case "pgdown":
		offset = m.listHeight()
	case "home":
		offset = -n
	case "end":
		offset = n
	}
	*pos = max(0, min(n-1, *pos+offset))
}

type advanceMsg struct{ id uint64 }

func (m *model) autoAdvance() tea.Cmd {
	m.timer++
	if !m.auto {
		return nil
	}
	id := m.timer
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return advanceMsg{id} })
}
