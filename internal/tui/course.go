package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
)

type courseNavigation struct {
	enabled   bool
	legacy    bool
	classes   []roster.Summary
	class     roster.Summary
	homeworks []storage.CourseHomework
	grading   bool
	chatBack  screen
}

func (m *model) openClassHome() tea.Cmd {
	type workspace struct {
		classes []roster.Summary
		legacy  bool
	}
	db, selected := m.db, m.course.class.ID
	return perform(m, "Loading classes…", func(ctx context.Context) (workspace, error) {
		classes, err := db.Classes(ctx)
		if err != nil {
			return workspace{}, err
		}
		homeworks, err := db.Homeworks(ctx)
		data := workspace{classes: classes}
		for _, hw := range homeworks {
			if hw.ClassID == 0 {
				data.legacy = true
				break
			}
		}
		return data, err
	}, func(m *model, data workspace) tea.Cmd {
		m.course.classes, m.course.legacy = data.classes, data.legacy
		m.course.class, m.course.homeworks, m.course.grading = roster.Summary{}, nil, false
		m.auto, m.mode, m.search = false, "", ""
		m.timer++
		m.show(classHome)
		for i, class := range data.classes {
			if class.ID == selected {
				m.cursor = i
				break
			}
		}
		return nil
	})
}

func (m *model) returnHome() tea.Cmd {
	if m.course.enabled {
		return m.openClassHome()
	}
	m.reset()
	return nil
}

func (m *model) openCourse(classID int64) tea.Cmd {
	db := m.db
	previous := ""
	if classID == m.course.class.ID {
		previous = m.hw.GradebookID()
	}
	return perform(m, "Loading class homework…", func(ctx context.Context) (storage.CourseWorkspace, error) {
		return db.CourseWorkspace(ctx, classID)
	}, func(m *model, data storage.CourseWorkspace) tea.Cmd {
		m.course.class, m.course.homeworks, m.course.grading = data.Class, data.Homeworks, false
		m.auto = false
		m.timer++
		m.show(classHomework)
		for i, hw := range m.course.homeworks {
			if hw.Homework.GradebookID() == previous {
				m.cursor = i
				break
			}
		}
		return nil
	})
}

func (m *model) courseItems() []string {
	var rows []string
	switch m.page {
	case classHome:
		for _, class := range m.course.classes {
			rows = append(rows, class.Label())
		}
	case classHomework:
		for _, hw := range m.course.homeworks {
			name := hw.Homework.GradebookTitle()
			if !strings.EqualFold(hw.Homework.ID, name) {
				name = hw.Homework.ID + " · " + name
			}
			rows = append(rows, fmt.Sprintf("%s   ·   %d graded", name, hw.Graded))
		}
	case classHomeworkActions:
		return []string{"Grade submissions", "View grades", "Export grades", "Edit homework"}
	}
	return rows
}

func (m *model) chooseCourseItem() tea.Cmd {
	switch m.page {
	case classHome:
		if len(m.course.classes) > 0 {
			return m.openCourse(m.course.classes[m.cursor].ID)
		}
	case classHomework:
		if len(m.course.homeworks) > 0 {
			m.hw = m.course.homeworks[m.cursor].Homework
			m.show(classHomeworkActions)
		}
	case classHomeworkActions:
		switch m.cursor {
		case 0:
			return m.chooseCourseGrader()
		case 1:
			m.mode = "View"
			return m.openRecords(m.hw)
		case 2:
			m.mode = "Export"
			return m.openRecords(m.hw)
		case 3:
			m.spec, m.specBack = input.HomeworkFile{Homework: m.hw}, classHomeworkActions
			return m.editSpec()
		}
	}
	return nil
}

func (m *model) chooseCourseGrader() tea.Cmd {
	m.mode, m.course.grading = "Grade", true
	m.auto, m.groupReference = false, ""
	m.spec, m.specBack = input.HomeworkFile{Homework: m.hw}, classHomeworkActions
	if catalog, ok := m.provider.(agent.ModelCatalog); ok && m.preset == "" {
		m.show(models)
		return perform(m, "Loading grading models…", catalog.Models, func(m *model, choices []agent.Model) tea.Cmd {
			m.modelChoices = choices
			return nil
		})
	}
	return m.loadCourseGradingRoster()
}

func (m *model) loadCourseGradingRoster() tea.Cmd {
	m.classBack = specView
	return m.loadClass(m.course.class, false)
}

func (m *model) showCourseHomeworkActions() {
	m.auto, m.course.grading = false, false
	m.timer++
	m.show(classHomeworkActions)
}

func (m *model) newCourseHomework() tea.Cmd {
	if m.course.class.CourseNumber == "" {
		m.message = "Set the class number, term, and year before adding homework."
		return nil
	}
	m.newSpec()
	class := m.course.class
	m.hw.ClassID, m.hw.CourseNumber, m.hw.Term, m.hw.Year = class.ID, class.CourseNumber, string(class.Term), class.Year
	m.rubric.hw = m.hw
	return nil
}

func (m *model) importCourseHomework(path string) tea.Cmd {
	if path == "" {
		m.message = "Enter a rubric file path."
		return nil
	}
	db, classID := m.db, m.course.class.ID
	return perform(m, "Importing homework…", func(ctx context.Context) (grader.Homework, error) {
		file, err := input.OpenHomework(path)
		if err != nil {
			return grader.Homework{}, err
		}
		hw, err := db.HomeworkForClass(ctx, file.Homework, classID)
		if err != nil {
			return grader.Homework{}, err
		}
		workspace, err := currentWorkspace()
		if err != nil {
			return grader.Homework{}, err
		}
		return hw, db.CreateHomework(ctx, hw, workspace)
	}, func(m *model, hw grader.Homework) tea.Cmd {
		m.hw = hw
		m.message = "Homework imported."
		return m.openCourse(classID)
	})
}

func currentWorkspace() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}

func (m *model) openCourseGrades(forExport bool) tea.Cmd {
	m.cohort = cohortNavigation{back: classHomework, forExport: forExport}
	return m.loadCohortReport(m.course.class)
}

func (m *model) homeworkRecordBack() screen {
	if m.course.class.ID != 0 && m.hw.ClassID == m.course.class.ID {
		return classHomeworkActions
	}
	return homeworks
}

func (m *model) courseKey(key string) (bool, tea.Cmd) {
	switch m.page {
	case classHome:
		switch key {
		case "m", "M":
			if m.mcp != nil {
				m.show(mcpSettings)
				return true, nil
			}
		case "n", "N":
			return true, m.newClass(classHome)
		case "s", "S":
			m.search = ""
			return true, m.loadStudentsFor(classHome)
		case "a", "A":
			return true, m.openExportChat()
		case "l", "L":
			if m.course.legacy {
				m.show(home)
				return true, nil
			}
		}
	case classHomework:
		switch key {
		case "n", "N":
			return true, m.newCourseHomework()
		case "i", "I":
			return true, m.form(classHomeworkImport, "", "./homework.yaml")
		case "e", "E":
			return true, m.editClass(classHomework)
		case "s", "S":
			m.search = ""
			return true, m.loadStudentsFor(classHomework)
		case "r", "R":
			return true, m.importClassRoster(classHomework)
		case "v", "V":
			return true, m.openCourseGrades(false)
		case "x", "X":
			return true, m.openCourseGrades(true)
		}
	case studentDirectory:
		students := m.matchingProfiles()
		if len(students) > 0 {
			switch key {
			case "e", "E":
				return true, m.editStudent(students[m.cursor], studentDirectory)
			case "d", "D":
				return true, m.requestStudentDeletion(students[m.cursor], studentDirectory)
			}
		}
	}
	return false, nil
}

func (m *model) courseView() (title, body, help string) {
	switch m.page {
	case classHome:
		help = "Enter open class   N new class   S student history   A export chat"
		if m.mcp != nil {
			help += "   M MCP settings"
		}
		if m.course.legacy {
			help += "   L legacy workspace"
		}
		return "Classes", m.list("No classes yet."), help + "   Q quit"
	case classHomework:
		return m.course.class.Label() + " · Homework", m.list("No homework in this class."),
			"Enter open   N new homework   I import rubric   E edit class   S students   R import roster   V view grades   X export   Esc back"
	case classHomeworkImport:
		return "Import homework · " + m.course.class.Label(), m.pathView(), "Enter import   " + pathHelp
	default:
		return m.course.class.Label() + " › " + m.hw.GradebookTitle(), m.list(""), "Enter open   Esc back to homework"
	}
}
