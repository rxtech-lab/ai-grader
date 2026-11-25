package tui

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

type studentManagement struct {
	original, draft grader.Student
	back            screen
	listCursor      int
	fieldCursor     int
	impact          storage.StudentImpact
}

func (m *model) editStudent(student grader.Student, back screen) tea.Cmd {
	if student.DisplayID() == "" {
		m.message = "This legacy roster entry needs an official student ID in its roster CSV."
		return nil
	}
	m.studentManagement = studentManagement{original: student, draft: student, back: back, listCursor: m.cursor}
	m.show(manageStudent)
	return nil
}

func (m *model) studentManagementRows() []string {
	draft := m.studentManagement.draft
	return []string{
		studentFieldLabel("First name", draft.FirstName),
		studentFieldLabel("Last name", draft.LastName),
		studentFieldLabel("Email", draft.Email),
		studentFieldLabel("Student ID", draft.ID),
		"Save changes",
	}
}

func studentFieldLabel(label, value string) string {
	if value == "" {
		value = "—"
	}
	return label + "   " + value
}

func (m *model) chooseStudentManagement() tea.Cmd {
	state := &m.studentManagement
	state.fieldCursor = m.cursor
	switch m.cursor {
	case 0:
		return m.form(studentFirstName, state.draft.FirstName, "First name")
	case 1:
		return m.form(studentLastName, state.draft.LastName, "Last name")
	case 2:
		return m.form(studentEmail, state.draft.Email, "Email address (optional)")
	case 3:
		return m.form(studentID, state.draft.ID, "Student ID")
	case 4:
		return m.saveStudent()
	}
	return nil
}

func (m *model) submitStudentManagement(value string) tea.Cmd {
	draft := &m.studentManagement.draft
	switch m.page {
	case studentFirstName:
		draft.FirstName = value
	case studentLastName:
		draft.LastName = value
	case studentEmail:
		draft.Email = value
	case studentID:
		if value == "" {
			m.message = "Enter a student ID."
			return nil
		}
		draft.ID = value
	}
	return m.studentManagementBack()
}

func (m *model) studentManagementBack() tea.Cmd {
	state := m.studentManagement
	if m.page == manageStudent || m.page == confirmStudentDelete {
		m.show(state.back)
		m.cursor = state.listCursor
		m.studentManagement = studentManagement{}
		return nil
	}
	m.show(manageStudent)
	m.cursor = state.fieldCursor
	return nil
}

func (m *model) saveStudent() tea.Cmd {
	db, state := m.db, m.studentManagement
	if state.original == state.draft {
		return m.studentManagementBack()
	}
	return perform(m, "Saving student…", func(ctx context.Context) (grader.Student, error) {
		return db.UpdateStudent(ctx, state.original, state.draft)
	}, func(m *model, saved grader.Student) tea.Cmd {
		m.studentManagement = studentManagement{}
		m.message = fmt.Sprintf("Saved %s.", saved.Name)
		return m.loadStudentsFor(m.history.back)
	})
}

func (m *model) requestStudentDeletion(student grader.Student, back screen) tea.Cmd {
	if student.DisplayID() == "" {
		m.message = "This legacy roster entry needs an official student ID in its roster CSV."
		return nil
	}
	db, listCursor := m.db, m.cursor
	return perform(m, "Checking affected classes and grades…", func(ctx context.Context) (storage.StudentImpact, error) {
		return db.StudentImpact(ctx, student.ID)
	}, func(m *model, impact storage.StudentImpact) tea.Cmd {
		m.studentManagement = studentManagement{original: student, back: back, listCursor: listCursor, impact: impact}
		m.show(confirmStudentDelete)
		return nil
	})
}

func (m *model) studentDeletionBody() string {
	state := m.studentManagement
	body := fmt.Sprintf("%s\n\nPermanently delete this student from all classes and remove their grades?\n\nAffected classes   %d\nGraded homework records   %d",
		studentLabel(state.original), state.impact.Classes, state.impact.Grades)
	return ansi.Hardwrap(clean(body), m.dialogWidth()-2, true)
}

func (m *model) confirmStudentDeletion(key string) tea.Cmd {
	switch key {
	case "enter", "n", "N":
		return m.studentManagementBack()
	case "y", "Y":
		db, state := m.db, m.studentManagement
		return perform(m, "Deleting student…", func(ctx context.Context) (string, error) {
			return state.original.Name, db.DeleteStudent(ctx, state.original.ID, state.impact)
		}, func(m *model, name string) tea.Cmd {
			m.studentManagement = studentManagement{}
			m.message = fmt.Sprintf("Deleted %s.", name)
			return m.loadStudentsFor(m.history.back)
		})
	}
	return nil
}
