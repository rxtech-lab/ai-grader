package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestWorkspaceSpecPickerAndGradebookHistory(t *testing.T) {
	m, _ := fixture(t)
	otherFolder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other := m.hw
	other.ID, other.Title = "other", "Other course"
	if err := m.db.CreateHomework(m.ctx, other, otherFolder); err != nil {
		t.Fatal(err)
	}
	legacy := m.hw
	legacy.ID, legacy.Title = "legacy", "Historical project"
	if err := m.db.Prepare(m.ctx, legacy, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("submissions", 0700); err != nil {
		t.Fatal(err)
	}
	const spec = "id: lab\ntitle: Lab\ndescription: ''\ntotalPoints: 2\nquestions: [{title: Q, description: '', answer: Blue, totalPoints: 2}]\n"
	path := putFile(t, "submissions", "lab.yaml", spec)
	want := []string{"Homework   ·   hw   ·   Gradebook", "Lab   ·   lab   ·   " + path, "New homework spec…"}

	for _, mode := range []string{"Homework specs", "Grade"} {
		choose(t, m, mode)
		if m.page != specPicker || !slices.Equal(m.items(), want) {
			t.Fatal(m.View())
		}
		key(m, tea.KeyEsc)
	}
	choose(t, m, "Grade")
	putFile(t, "submissions", "lab.yaml", strings.Replace(spec, "Blue", "Green", 1))
	choose(t, m, "Lab")
	if m.page != specView || m.spec.Path != path || m.hw.Questions[0].Answer != "Green" {
		t.Fatal(m.View())
	}
	finishOps(t, m, key(m, tea.KeyEsc))
	if m.page != specPicker {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)

	t.Chdir(otherFolder)
	choose(t, m, "Homework specs")
	if got := m.items(); !slices.Equal(got, []string{"Other course   ·   other   ·   Gradebook", "New homework spec…"}) {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	t.Chdir(t.TempDir())
	choose(t, m, "Grade")
	if len(m.items()) != 1 || !strings.Contains(m.View(), "No homework specs in this folder.") {
		t.Fatal(m.View())
	}
	choose(t, m, "New homework spec")
	if m.page != specEdit {
		t.Fatal(m.View())
	}
	finishOps(t, m, key(m, tea.KeyEsc))
	if m.page != specPicker {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	for _, mode := range []string{"View", "Export", "Usage"} {
		choose(t, m, mode)
		if m.page != homeworks || len(m.items()) != 3 || !strings.Contains(m.View(), "Historical project") {
			t.Fatal(m.View())
		}
		key(m, tea.KeyEsc)
	}
}
