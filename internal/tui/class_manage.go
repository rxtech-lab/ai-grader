package tui

import (
	"context"
	"fmt"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

type classManagementAction int

const (
	classManagementNone classManagementAction = iota
	classManagementCreate
	classManagementEdit
	classManagementImport
)

type classManagement struct {
	action classManagementAction
	back   screen
}

var classCreateRosterItems = []string{"Create empty class", "Import roster CSV…"}

func (m *model) newClass(back screen) tea.Cmd {
	m.classManagement = classManagement{action: classManagementCreate, back: back}
	m.classDraft = roster.Summary{}
	m.rosterFile = ""
	return m.form(className, "", "Class name")
}

func (m *model) editClass(back screen) tea.Cmd {
	m.classManagement = classManagement{action: classManagementEdit, back: back}
	m.classDraft = m.course.class
	return m.form(className, m.classDraft.Name, "Class name")
}

func (m *model) importClassRoster(back screen) tea.Cmd {
	m.classManagement = classManagement{action: classManagementImport, back: back}
	m.classDraft = m.course.class
	return m.form(rosterPath, "", "./class.csv")
}

func (m *model) chooseClassCreateRoster() tea.Cmd {
	if m.cursor == 0 {
		return m.saveManagedClass(nil)
	}
	return m.form(rosterPath, m.rosterFile, "./class.csv")
}

func (m *model) backFromClassCreateRoster() tea.Cmd {
	return m.form(classYear, strconv.Itoa(m.classDraft.Year), "2027")
}

func (m *model) backFromClassName() tea.Cmd {
	if m.classManagement.action == classManagementNone {
		return m.form(rosterPath, m.rosterFile, "./class.csv")
	}
	m.leaveClassManagement()
	return nil
}

func (m *model) backFromRosterPath() tea.Cmd {
	switch m.classManagement.action {
	case classManagementCreate:
		m.show(classCreateRoster)
	case classManagementImport:
		m.leaveClassManagement()
	default:
		return m.pickClass(m.classBack)
	}
	return nil
}

func (m *model) leaveClassManagement() {
	back := m.classManagement.back
	m.classManagement = classManagement{}
	m.show(back)
}

func (m *model) saveManagedClass(members []grader.Student) tea.Cmd {
	action, draft, db := m.classManagement.action, m.classDraft, m.db
	label, saved := "Saving class…", "Class updated."
	switch action {
	case classManagementCreate:
		label, saved = "Creating class…", "Class created."
	case classManagementImport:
		label, saved = "Importing class roster…", "Class roster imported."
	}
	return perform(m, label, func(ctx context.Context) (roster.Summary, error) {
		switch action {
		case classManagementCreate:
			return db.NewCourseClass(ctx, draft, members...)
		case classManagementEdit:
			return db.UpdateCourseClass(ctx, draft)
		case classManagementImport:
			return db.ImportClassRoster(ctx, draft.ID, members)
		default:
			return roster.Summary{}, fmt.Errorf("choose a class action")
		}
	}, func(m *model, c roster.Summary) tea.Cmd {
		m.classManagement = classManagement{}
		m.message = saved
		return m.openCourse(c.ID)
	})
}
