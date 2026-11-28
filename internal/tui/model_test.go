package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

type fixtureProvider struct {
	calls []string
	model string
	err   error
}

func (p *fixtureProvider) Grade(_ context.Context, req agent.Request, progress func(string)) (grader.Result, error) {
	p.calls = append(p.calls, req.Submission.Student.ID)
	p.model = req.Model
	progress("Reading submission")
	if p.err != nil {
		return grader.Result{}, p.err
	}
	return grader.Result{Grades: []grader.Grade{{Index: 0, Score: 6, Feedback: "Reasoned answer."}}, Usage: grader.Usage{InputTokens: 10, Model: "fixture"}}, nil
}

func fixture(t *testing.T) (*model, *fixtureProvider) {
	t.Helper()
	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(workspace)
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "grades.db"), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	p := new(fixtureProvider)
	m := New(ctx, db, p, "", nil).(*model)
	m.hw = grader.Homework{ID: "hw", Title: "Homework", TotalPoints: 20, Questions: []grader.Question{{Title: "Question", TotalPoints: 10}}}
	m.queue = []grader.Submission{{Student: grader.Student{ID: "1", Name: "Alex"}}, {Student: grader.Student{ID: "2", Name: "Blair"}}}
	if err := db.CreateHomework(ctx, m.hw, workspace); err != nil {
		t.Fatal(err)
	}
	if err := db.Prepare(ctx, m.hw, m.queue); err != nil {
		t.Fatal(err)
	}
	return m, p
}

func key(m *model, k tea.KeyType) tea.Cmd {
	_, cmd := m.Update(tea.KeyMsg{Type: k})
	return cmd
}

func letter(m *model, s string) tea.Cmd {
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	return cmd
}

type selectableProvider struct{ *fixtureProvider }

func (selectableProvider) Models(context.Context) ([]agent.Model, error) {
	return []agent.Model{{ID: "choice", Name: "Example model"}}, nil
}

func TestModelPickerPassesSelectionToProvider(t *testing.T) {
	m, p := fixture(t)
	m.provider = selectableProvider{p}
	cmd := key(m, tea.KeyEnter)
	m.Update(cmd())
	if m.page != models || !strings.Contains(m.View(), "Example model") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyDown)
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != specPicker {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	if m.page != models {
		t.Fatal(m.View())
	}
	choose(t, m, "choice")
	choose(t, m, "Homework")
	m.show(ready)
	batch := key(m, tea.KeyEnter)().(tea.BatchMsg)
	m.Update(batch[0]())
	if p.model != "choice" || m.page != review {
		t.Fatalf("provider received %q: %s", p.model, m.View())
	}
	m = New(m.ctx, m.db, m.provider, "preset", nil).(*model)
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != specPicker || m.modelID != "preset" {
		t.Fatal("CLI model did not bypass the picker")
	}
	key(m, tea.KeyEsc)
	if m.page != home {
		t.Fatal(m.View())
	}
}

func TestAutoGradeResumesThenPauses(t *testing.T) {
	m, p := fixture(t)
	r := grader.Result{Grades: []grader.Grade{{Index: 0, Score: 0}}}
	if err := m.db.Save(m.ctx, m.hw, m.queue[0].Student, r); err != nil {
		t.Fatal(err)
	}
	var err error
	m.records, err = m.db.Records(m.ctx, m.hw.ID)
	if err != nil {
		t.Fatal(err)
	}
	m.show(ready)
	cmd := key(m, tea.KeyShiftTab)
	if m.current != 1 || m.skipped != 1 || cmd == nil {
		t.Fatalf("auto did not skip completed zero score")
	}
	// Bubble Tea runs both batch members concurrently. Finish the grading command
	// here and deliver its completion without consuming the optional progress stream.
	batch := cmd().(tea.BatchMsg)
	m.Update(batch[0]())
	if m.page != review || len(p.calls) != 1 || p.calls[0] != "2" {
		t.Fatalf("grading failed: %s", m.View())
	}
	oldTimer := advanceMsg{m.timer}
	key(m, tea.KeyShiftTab)
	m.Update(oldTimer)
	if m.page != review || m.auto {
		t.Fatal("pending timer advanced after pausing")
	}
	key(m, tea.KeyEnter)
	if m.page != finished || m.saved != 1 || m.skipped != 1 || !strings.Contains(m.View(), "2 students") {
		t.Fatalf("wrong summary: %s", m.View())
	}
}

func TestReviewEditAndExport(t *testing.T) {
	m, _ := fixture(t)
	m.show(home)
	m.cursor = 2
	cmd := key(m, tea.KeyEnter)
	m.Update(cmd())
	cmd = key(m, tea.KeyEnter)
	m.Update(cmd())
	letter(m, "/")
	letter(m, "blair")
	key(m, tea.KeyEnter)
	if strings.Contains(m.View(), "Alex") || !strings.Contains(m.View(), "Blair") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	letter(m, "e")
	m.field.SetValue("NaN")
	key(m, tea.KeyEnter)
	if m.message == "" || m.page != editScore {
		t.Fatal("accepted invalid score")
	}
	key(m, tea.KeyEnter)
	m.field.SetValue("8.5")
	key(m, tea.KeyEnter)
	if m.page != confirmScore {
		t.Fatal("missing score confirmation")
	}
	cmd = letter(m, "y")
	m.Update(cmd())
	key(m, tea.KeyEnter)
	if m.grade().Score != 8.5 || m.page != detail {
		t.Fatal(m.View())
	}
	records, err := m.db.Records(m.ctx, m.hw.ID)
	if err != nil || records[1].Grades[0].Score != 8.5 {
		t.Fatalf("score did not persist: %v", err)
	}
	m.records = records
	m.show(scope)
	key(m, tea.KeyEnter)
	key(m, tea.KeyEnter)
	if strings.Contains(m.View(), "Alex") || !strings.Contains(m.View(), "Blair") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	out := filepath.Join(t.TempDir(), "grades.csv")
	if err := os.WriteFile(out, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	m.field.SetValue(out)
	key(m, tea.KeyEnter)
	if m.page != confirmReplace {
		t.Fatal("missing export confirmation")
	}
	cmd = letter(m, "y")
	m.Update(cmd())
	data, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(data), "Blair") || strings.Contains(string(data), "Alex") {
		t.Fatalf("wrong export: %s %v", data, err)
	}
}
