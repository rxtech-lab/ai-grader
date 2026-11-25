package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

type cohortNavigation struct {
	back         screen
	forExport    bool
	classes      []roster.Summary
	year         int
	term         roster.Term
	selected     roster.Summary
	exporting    bool
	report       export.Report
	reportTitle  string
	reportReturn screen
}

type studentNavigation struct {
	back             screen
	students         []grader.Student
	profile          grader.Student
	grades           []studentGrade
	directoryCursor  int
	assignmentCursor int
	openedGrade      bool
}

type studentGrade struct {
	homework grader.Homework
	record   grader.Record
}

func homeworkOffering(hw grader.Homework) string {
	if hw.CourseNumber == "" {
		return ""
	}
	return fmt.Sprintf("%d %s %s", hw.Year, hw.Term, hw.CourseNumber)
}

func offeredClasses(classes []roster.Summary) []roster.Summary {
	var offered []roster.Summary
	for _, class := range classes {
		if class.CourseNumber != "" {
			offered = append(offered, class)
		}
	}
	return offered
}

func termLabels(terms []roster.Term) []string {
	labels := make([]string, len(terms))
	for i, term := range terms {
		labels[i] = string(term)
	}
	return labels
}

func (m *model) pickCohort(back screen, forExport bool) tea.Cmd {
	return perform(m, "Loading course offerings…", m.db.Classes, func(m *model, classes []roster.Summary) tea.Cmd {
		m.cohort = cohortNavigation{back: back, forExport: forExport, classes: offeredClasses(classes)}
		m.show(cohortYear)
		return nil
	})
}

func (c cohortNavigation) years() []int {
	var years []int
	for _, offering := range c.classes {
		if !slices.Contains(years, offering.Year) {
			years = append(years, offering.Year)
		}
	}
	slices.Sort(years)
	slices.Reverse(years)
	return years
}

func (c cohortNavigation) terms() []roster.Term {
	var terms []roster.Term
	for _, term := range classTerms {
		for _, offering := range c.classes {
			if offering.Year == c.year && offering.Term == term {
				terms = append(terms, term)
				break
			}
		}
	}
	return terms
}

func (c cohortNavigation) offerings() []roster.Summary {
	var offerings []roster.Summary
	for _, offering := range c.classes {
		if offering.Year == c.year && offering.Term == c.term {
			offerings = append(offerings, offering)
		}
	}
	return offerings
}

func (m *model) chooseDataItem() tea.Cmd {
	switch m.page {
	case cohortYear:
		years := m.cohort.years()
		if len(years) == 0 {
			return nil
		}
		m.cohort.year = years[m.cursor]
		m.show(cohortTerm)
	case cohortTerm:
		m.cohort.term = m.cohort.terms()[m.cursor]
		m.show(cohortClass)
	case cohortClass:
		c := m.cohort.offerings()[m.cursor]
		return m.loadCohortReport(c)
	case studentDirectory:
		profiles := m.matchingProfiles()
		if len(profiles) != 0 {
			return m.loadStudentHistory(profiles[m.cursor])
		}
	case studentHistory:
		if len(m.history.grades) == 0 {
			return nil
		}
		entry := m.history.grades[m.cursor]
		m.history.assignmentCursor, m.history.openedGrade = m.cursor, true
		m.hw, m.records, m.studentIndex = entry.homework, []grader.Record{entry.record}, 0
		m.show(questions)
	}
	return nil
}

func (m *model) backInData() tea.Cmd {
	switch m.page {
	case cohortYear:
		m.show(m.cohort.back)
	case cohortTerm:
		m.show(cohortYear)
		m.cursor = max(0, slices.Index(m.cohort.years(), m.cohort.year))
	case cohortClass:
		m.show(cohortTerm)
		m.cursor = max(0, slices.Index(m.cohort.terms(), m.cohort.term))
	case cohortGrades:
		if m.cohort.back == classHomework {
			m.show(classHomework)
		} else {
			m.showCohortClasses()
		}
	case studentDirectory:
		if m.editingSearch {
			m.editingSearch = false
			m.field.Blur()
			return nil
		}
		m.show(m.history.back)
	case studentHistory:
		m.show(studentDirectory)
		m.cursor = m.history.directoryCursor
	}
	return nil
}

func (m *model) showCohortClasses() {
	m.show(cohortClass)
	for i, offering := range m.cohort.offerings() {
		if offering.ID == m.cohort.selected.ID {
			m.cursor = i
		}
	}
}

func (m *model) loadCohortReport(class roster.Summary) tea.Cmd {
	db := m.db
	plan := export.Plan{ClassIDs: []int64{class.ID}}
	return perform(m, "Loading class grades…", func(ctx context.Context) (export.Report, error) {
		return db.BuildExport(ctx, plan)
	}, func(m *model, report export.Report) tea.Cmd {
		m.cohort.selected = class
		if m.cohort.forExport {
			back := cohortClass
			if m.cohort.back == classHomework {
				back = classHomework
			}
			m.beginReportExport(report, class.Label(), back)
		} else {
			m.cohort.report = report
			m.show(cohortGrades)
		}
		return nil
	})
}

func (m *model) loadStudentDirectory() tea.Cmd {
	m.search = ""
	return m.loadStudentsFor(homeworks)
}

func (m *model) loadStudentsFor(back screen) tea.Cmd {
	db, classID := m.db, m.course.class.ID
	return perform(m, "Loading students…", func(ctx context.Context) ([]grader.Student, error) {
		if back == classHomework {
			class, err := db.Class(ctx, classID, "")
			return class.Members, err
		}
		return db.StudentProfiles(ctx)
	}, func(m *model, profiles []grader.Student) tea.Cmd {
		m.history = studentNavigation{students: profiles, back: back}
		m.show(studentDirectory)
		return nil
	})
}

func (m *model) matchingProfiles() []grader.Student {
	query := strings.ToLower(strings.TrimSpace(m.search))
	if query == "" {
		return m.history.students
	}
	var matches []grader.Student
	for _, student := range m.history.students {
		nameAndID := strings.Join([]string{student.Name, student.FirstName, student.LastName, student.DisplayID(), student.Email}, " ")
		if strings.Contains(strings.ToLower(nameAndID), query) {
			matches = append(matches, student)
		}
	}
	return matches
}

func (m *model) loadStudentHistory(student grader.Student) tea.Cmd {
	db, index := m.db, m.cursor
	return perform(m, "Loading student grade history…", func(ctx context.Context) ([]studentGrade, error) {
		homeworks, err := db.StudentHomeworks(ctx, student.ID)
		if err != nil {
			return nil, err
		}
		var grades []studentGrade
		for _, hw := range homeworks {
			records, err := db.StudentRecords(ctx, hw.GradebookID(), student.ID)
			if err != nil {
				return nil, err
			}
			for _, record := range records {
				grades = append(grades, studentGrade{hw, record})
			}
		}
		return grades, nil
	}, func(m *model, grades []studentGrade) tea.Cmd {
		m.history.profile, m.history.grades, m.history.directoryCursor = student, grades, index
		m.show(studentHistory)
		return nil
	})
}

func reportRows(report export.Report) []string {
	var rows []string
	for _, row := range report.Rows {
		label := studentLabel(row.Student)
		if row.Homework != nil {
			score := "Ungraded"
			if row.Score != nil {
				score = fmt.Sprintf("%.2f/%g", *row.Score, row.Max)
				if !row.Complete {
					score += " partial"
				}
			}
			if row.Virtual {
				score += " virtual"
			}
			label += "   ·   " + row.Homework.Title + "   ·   " + score
		} else if row.Student.Email != "" {
			label += "   ·   " + row.Student.Email
		}
		rows = append(rows, label)
	}
	return rows
}

func (m *model) dataItems() []string {
	var rows []string
	switch m.page {
	case cohortYear:
		for _, year := range m.cohort.years() {
			rows = append(rows, strconv.Itoa(year))
		}
	case cohortTerm:
		return termLabels(m.cohort.terms())
	case cohortClass:
		for _, class := range m.cohort.offerings() {
			rows = append(rows, class.Label())
		}
	case cohortGrades:
		return reportRows(m.cohort.report)
	case studentDirectory:
		for _, student := range m.matchingProfiles() {
			label := studentLabel(student)
			if student.Email != "" {
				label += "   ·   " + student.Email
			}
			rows = append(rows, label)
		}
	case studentHistory:
		for _, entry := range m.history.grades {
			hw, record := entry.homework, entry.record
			label := hw.GradebookTitle()
			if offering := homeworkOffering(hw); offering != "" {
				label = offering + "   ·   " + label
			}
			score := "Ungraded"
			if len(record.Grades) != 0 {
				_, _, final := totals(hw, record.Grades)
				score = fmt.Sprintf("%.2f/%g", final, hw.TotalPoints)
				if !record.Complete {
					score += " partial"
				}
			}
			rows = append(rows, label+"   ·   "+score)
		}
	}
	return rows
}

func (m *model) dataView(help string) (string, string, string) {
	action := "Class grades"
	if m.cohort.forExport {
		action = "Class export"
	}
	switch m.page {
	case cohortYear:
		return action + " · Choose year", m.list("No course offerings. Import a roster from Classes."), help
	case cohortTerm:
		return fmt.Sprintf("%s · %d · Choose term", action, m.cohort.year), m.list(""), help
	case cohortClass:
		return fmt.Sprintf("%s · %d %s · Choose class", action, m.cohort.year, m.cohort.term), m.list(""), help
	case cohortGrades:
		return "Grades · " + m.cohort.selected.Label(), m.list("No grade records."), "↑/↓ scroll   Esc back"
	case studentDirectory:
		body := m.list("No matching students.")
		if m.editingSearch {
			body += "\n\nSearch " + m.field.View()
			help = "Type to filter   Enter finish   Esc close search"
		} else {
			help = "Enter grade history   E edit student   D delete student   / search   Esc back"
			if m.search != "" {
				body += "\n\nSearch  " + clean(m.search)
			}
		}
		title := "Student grade history · Choose student"
		if m.history.back == classHomework {
			title = m.course.class.Label() + " › Students"
		}
		return title, body, help
	default:
		return "Grades · " + studentLabel(m.history.profile), m.list("No grade records for this student."), help
	}
}
