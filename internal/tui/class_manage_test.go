package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestClassWorkspaceCreatesEditsAndRefreshesRoster(t *testing.T) {
	m, _ := fixture(t)
	m.course.enabled = true
	finishOps(t, m, m.openClassHome())
	dir := t.TempDir()
	firstRoster := putFile(t, dir, "first.csv", "Student ID,First Name,Last Name,Email\n001,Ada,Chan,ada@example.test\n")
	secondRoster := putFile(t, dir, "second.csv", "Student ID,First Name,Last Name,Email\n002,Blair,Lee,blair@example.test\n")

	letter(m, "n")
	if m.page != className {
		t.Fatal(m.View())
	}
	m.field.SetValue("Algebra")
	key(m, tea.KeyEnter)
	m.field.SetValue("MSBD5017")
	key(m, tea.KeyEnter)
	choose(t, m, "Fall")
	m.field.SetValue("2027")
	key(m, tea.KeyEnter)
	if m.page != classCreateRoster || !strings.Contains(m.View(), "Create empty class") {
		t.Fatal(m.View())
	}
	choose(t, m, "Import roster CSV")
	m.field.SetValue(firstRoster)
	finishOps(t, m, key(m, tea.KeyEnter))
	key(m, tea.KeyEnter)
	class := m.course.class
	if m.page != classHomework || class.Size != 1 || class.Label() != "2027 Fall MSBD5017 · Algebra" {
		t.Fatalf("created class %+v: %s", class, m.View())
	}

	letter(m, "e")
	if m.page != className || m.field.Value() != "Algebra" {
		t.Fatal(m.View())
	}
	m.field.SetValue("Applied Algebra")
	key(m, tea.KeyEnter)
	if m.field.Value() != "MSBD5017" {
		t.Fatal(m.View())
	}
	m.field.SetValue("MSBD5018")
	key(m, tea.KeyEnter)
	choose(t, m, "Winter")
	if m.field.Value() != "2027" {
		t.Fatal(m.View())
	}
	m.field.SetValue("2028")
	finishOps(t, m, key(m, tea.KeyEnter))
	key(m, tea.KeyEnter)
	if m.page != classHomework || m.course.class.ID != class.ID || m.course.class.Label() != "2028 Winter MSBD5018 · Applied Algebra" {
		t.Fatalf("edited class %+v: %s", m.course.class, m.View())
	}

	letter(m, "r")
	if m.page != rosterPath {
		t.Fatal(m.View())
	}
	m.field.SetValue(secondRoster)
	finishOps(t, m, key(m, tea.KeyEnter))
	key(m, tea.KeyEnter)
	updated, err := m.db.Class(m.ctx, class.ID, "")
	if err != nil || m.page != classHomework || m.course.class.Size != 2 || len(updated.Members) != 2 ||
		updated.Members[0].ID != "001" || updated.Members[1].Email != "blair@example.test" {
		t.Fatalf("refreshed roster %+v, %v: %s", updated, err, m.View())
	}
}
