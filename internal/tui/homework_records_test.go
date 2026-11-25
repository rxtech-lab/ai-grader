package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestExportHomeworkManagement(t *testing.T) {
	m, _ := fixture(t)
	choose(t, m, "Export")
	if !strings.Contains(m.View(), "R rename   D delete") {
		t.Fatal(m.View())
	}
	letter(m, "r")
	if m.page != renameHomework || m.field.Value() != "Homework" {
		t.Fatal(m.View())
	}
	m.field.SetValue("Discard")
	finishOps(t, m, key(m, tea.KeyEsc))
	if !strings.Contains(m.View(), "Homework   ·   hw") {
		t.Fatal(m.View())
	}
	letter(m, "R")
	m.field.SetValue("Fall results")
	finishOps(t, m, key(m, tea.KeyEnter))
	if m.page != homeworks || m.message != "Homework renamed." {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	choose(t, m, "Fall results")
	if m.page != scope || !strings.Contains(m.View(), "Fall results") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	for _, cancel := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyEsc}, {Type: tea.KeyRunes, Runes: []rune{'n'}}} {
		letter(m, "d")
		if m.page != confirmHomeworkDelete || !strings.Contains(m.View(), "Fall results") || !strings.Contains(m.View(), "Homework ID   hw") {
			t.Fatal(m.View())
		}
		_, cmd := m.Update(cancel)
		finishOps(t, m, cmd)
		if m.page != homeworks || len(m.items()) != 1 {
			t.Fatal(m.View())
		}
	}
	letter(m, "D")
	finishOps(t, m, letter(m, "Y"))
	if m.page != homeworks || m.message != "Homework deleted." || len(m.items()) != 0 {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter)
	letter(m, "d")
	letter(m, "r")
	if m.page != homeworks || strings.Contains(m.View(), "D delete") {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEsc)
	for _, mode := range []string{"View", "Usage", "Export", "Homework specs", "Grade"} {
		choose(t, m, mode)
		if strings.Contains(m.View(), "Fall results") || strings.Contains(m.View(), "Homework   ·   hw") {
			t.Fatal(m.View())
		}
		key(m, tea.KeyEsc)
	}
}
