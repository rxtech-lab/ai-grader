package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
)

func TestClassStudentEditorAndDefaultDeleteCancellation(t *testing.T) {
	m, _ := fixture(t)
	m.course.enabled = true
	student := grader.Student{ID: "001", Name: "Ada Lee", FirstName: "Ada", LastName: "Lee", Email: "ada@example.test"}
	peer := grader.Student{ID: "002", Name: "Blair"}
	class, err := m.db.CreateCourseClass(m.ctx, roster.Summary{CourseNumber: "MSBD5017", Term: roster.Fall, Year: 2027}, []grader.Student{student, peer})
	if err != nil {
		t.Fatal(err)
	}
	hw, err := m.db.HomeworkForClass(m.ctx, m.hw, class.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.db.PrepareBatch(m.ctx, storage.Batch{Homework: hw, ClassID: class.ID, Submissions: []grader.Submission{{Student: student}}, Matches: map[string]int{student.ID: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := m.db.Save(m.ctx, hw, student, grader.Result{Grades: []grader.Grade{{Index: 0, Score: 4}}}); err != nil {
		t.Fatal(err)
	}

	finishOps(t, m, m.openClassHome())
	choose(t, m, "2027 Fall MSBD5017")
	finishOps(t, m, letter(m, "s"))
	if m.page != studentDirectory || m.history.back != classHomework || len(m.items()) != 2 {
		t.Fatal(m.View())
	}
	letter(m, "e")
	for _, edit := range []struct{ field, value string }{
		{"First name", "Adele"}, {"Last name", "Lim"}, {"Email", "adele@example.test"}, {"Student ID", "0001"},
	} {
		choose(t, m, edit.field)
		m.field.SetValue(edit.value)
		key(m, tea.KeyEnter)
	}
	choose(t, m, "Save changes")
	if m.page != studentDirectory || m.message != "Saved Adele Lim." || m.history.students[0].ID != "0001" || m.history.students[0].Email != "adele@example.test" {
		t.Fatal(m.View())
	}
	key(m, tea.KeyEnter) // Dismiss save status.
	finishOps(t, m, letter(m, "d"))
	view := m.View()
	if m.page != confirmStudentDelete || !strings.Contains(view, "Adele Lim") || !strings.Contains(view, "Affected classes   1") || !strings.Contains(view, "Graded homework records   1") {
		t.Fatal(view)
	}
	key(m, tea.KeyEnter)
	if m.page != studentDirectory || len(m.history.students) != 2 {
		t.Fatal(m.View())
	}
	finishOps(t, m, letter(m, "d"))
	finishOps(t, m, letter(m, "y"))
	if m.page != studentDirectory || m.message != "Deleted Adele Lim." || len(m.history.students) != 1 || m.history.students[0].ID != peer.ID {
		t.Fatal(m.View())
	}
}
