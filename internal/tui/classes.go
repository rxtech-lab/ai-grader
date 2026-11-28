package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
)

func (m *model) pickClass(back screen) tea.Cmd {
	type choices struct {
		classes []roster.Summary
		current int64
	}
	db, hw := m.db, m.hw
	if back == specView && m.spec.Homework.ID != "" {
		hw = m.spec.Homework
	} else if back == specEdit {
		hw = m.rubric.hw
	}
	return perform(m, "Loading classes…", func(ctx context.Context) (choices, error) {
		list, err := db.Classes(ctx)
		if err != nil || back == home {
			return choices{classes: list}, err
		}
		if hw.CourseNumber != "" {
			owned, err := db.ResolveHomeworkClass(ctx, hw)
			if err != nil {
				return choices{}, err
			}
			for _, c := range list {
				if c.ID == owned.ClassID {
					return choices{[]roster.Summary{c}, c.ID}, nil
				}
			}
			return choices{}, fmt.Errorf("class %s is missing", homeworkOffering(hw))
		}
		if back == specEdit {
			return choices{classes: offeredClasses(list)}, nil
		}
		current, err := db.HomeworkClassID(ctx, hw.GradebookID())
		return choices{list, current}, err
	}, func(m *model, data choices) tea.Cmd {
		m.classBack, m.classChoices = back, data.classes
		m.show(classes)
		for i, c := range data.classes {
			if c.ID == data.current {
				m.cursor = i
				if m.classCanSkip() {
					m.cursor++
				}
			}
		}
		return nil
	})
}

func (m *model) classCanSkip() bool {
	if m.classBack == home || m.classBack == specEdit {
		return false
	}
	if m.classBack == specView && m.spec.Homework.ID != "" {
		return m.spec.Homework.CourseNumber == ""
	}
	return m.hw.CourseNumber == ""
}

func (m *model) classCanImport() bool {
	switch m.classBack {
	case home:
		return true
	case specEdit:
		return m.rubric.hw.CourseNumber == ""
	default:
		return m.classCanSkip()
	}
}

func (m *model) chooseClass() tea.Cmd {
	i := m.cursor
	if m.classCanSkip() {
		if i == 0 {
			return m.useClass(roster.Class{})
		}
		i--
	}
	if i == len(m.classChoices) {
		if m.classCanImport() {
			return m.form(rosterPath, "", "./class.csv")
		}
		return nil
	}
	return m.loadClass(m.classChoices[i], false)
}

func (m *model) loadClass(summary roster.Summary, imported bool) tea.Cmd {
	type selection struct {
		class roster.Class
		hw    grader.Homework
	}
	db, back, hw := m.db, m.classBack, m.hw
	if back == specView && m.spec.Homework.ID != "" {
		hw = m.spec.Homework
	} else if back == specEdit {
		hw = m.rubric.hw
	}
	return perform(m, "Loading class roster…", func(ctx context.Context) (selection, error) {
		if (back == specView || back == specEdit) && summary.CourseNumber != "" {
			var err error
			hw, err = db.HomeworkForClass(ctx, hw, summary.ID)
			if err != nil {
				return selection{}, err
			}
		}
		c, err := db.Class(ctx, summary.ID, hw.GradebookID())
		return selection{c, hw}, err
	}, func(m *model, selected selection) tea.Cmd {
		if imported {
			m.message = fmt.Sprintf("Imported %s · %d students enrolled.", selected.class.Label(), selected.class.Size)
		}
		switch back {
		case specEdit:
			m.rubric.hw = selected.hw
			m.show(specEdit)
			if m.rubric.saveAfterClass {
				m.rubric.saveAfterClass = false
				return m.saveSpec()
			}
			return nil
		case specView:
			m.hw = selected.hw
		}
		return m.useClass(selected.class)
	})
}

func (m *model) useClass(c roster.Class) tea.Cmd {
	m.chosenClass = c
	switch m.classBack {
	case home:
		m.show(classMembers)
	case specView:
		if c.ID == 0 && m.spec.Homework.ID != "" {
			m.hw = m.spec.Homework
		}
		if m.hw.GroupWork {
			return m.groupReferenceForm(classes)
		}
		return m.form(folderPath, "", "./submissions")
	default:
		return m.matchRoster("")
	}
	return nil
}

func (m *model) groupReferenceForm(back screen) tea.Cmd {
	m.referenceBack = back
	return m.form(groupReferencePath, m.groupReference, "Optional file or HTTPS link")
}

const namingLabel = "Suggesting a class name…"

func (m *model) importRoster(path string) tea.Cmd {
	return perform(m, "Reading class CSV…", func(context.Context) (input.RosterCSV, error) {
		return input.ReadRoster(path)
	}, func(m *model, csv input.RosterCSV) tea.Cmd {
		m.rosterFile, m.imported = path, csv
		if m.classManagement.action != classManagementNone {
			return m.saveManagedClass(csv.Members)
		}
		m.classDraft = roster.Summary{CourseNumber: csv.CourseNumber, Term: csv.Term, Year: csv.Year}
		filename := filepath.Base(path)
		name := csv.ClassHint
		if name == "" {
			name = strings.TrimSuffix(filename, filepath.Ext(filename))
			name = strings.NewReplacer("_", " ", "-", " ").Replace(name)
		}
		focus := m.form(className, name, "Class name")
		namer, ok := m.provider.(agent.ClassNamer)
		if !ok {
			return focus
		}
		req := agent.ClassNameRequest{Model: m.modelID, Filename: filename, ClassHint: csv.ClassHint}
		return perform(m, namingLabel, func(ctx context.Context) (string, error) {
			name, err := namer.SuggestClassName(ctx, req)
			if err != nil {
				return "", fmt.Errorf("Could not suggest a class name. Enter one to save the roster.\n\n%w", err)
			}
			return name, nil
		}, func(m *model, name string) tea.Cmd {
			m.field.SetValue(name)
			m.field.CursorEnd()
			return nil
		})
	})
}

var classTerms = []roster.Term{roster.Fall, roster.Spring, roster.Summer, roster.Winter}

func (m *model) enterClassNumber(name string) tea.Cmd {
	if name == "" {
		m.message = "Enter a class name."
		return nil
	}
	m.classDraft.Name = name
	return m.form(classNumber, m.classDraft.CourseNumber, "MSBD5017")
}

func (m *model) enterClassTerm(number string) tea.Cmd {
	if number == "" {
		m.message = "Enter a course number."
		return nil
	}
	m.classDraft.CourseNumber = strings.ToUpper(number)
	m.showClassTerms()
	return nil
}

func (m *model) showClassTerms() {
	m.show(classTerm)
	for i, term := range classTerms {
		if term == m.classDraft.Term {
			m.cursor = i
		}
	}
}

func (m *model) chooseClassTerm() tea.Cmd {
	m.classDraft.Term = classTerms[m.cursor]
	year := ""
	if m.classDraft.Year != 0 {
		year = strconv.Itoa(m.classDraft.Year)
	}
	return m.form(classYear, year, "2027")
}

func (m *model) createCourseClass(value string) tea.Cmd {
	year, err := strconv.Atoi(value)
	if err != nil || len(value) != 4 || year < 1000 {
		m.message = "Enter a four-digit academic year."
		return nil
	}
	m.classDraft.Year = year
	switch m.classManagement.action {
	case classManagementCreate:
		m.show(classCreateRoster)
		return nil
	case classManagementEdit:
		return m.saveManagedClass(nil)
	}
	db, draft, members := m.db, m.classDraft, m.imported.Members
	return perform(m, "Saving class roster…", func(ctx context.Context) (roster.Summary, error) {
		return db.CreateCourseClass(ctx, draft, members)
	}, func(m *model, c roster.Summary) tea.Cmd {
		return m.loadClass(c, true)
	})
}

type rosterBatch struct {
	path        string
	submissions []grader.Submission
	matches     map[string]int
	unresolved  []grader.Student
	step        int
}

// Reconcile the entire homework, even when the instructor reopens just one
// hand-in or attaches a class for the first time during export.
func (m *model) matchRoster(path string) tea.Cmd {
	db, hw, c := m.db, m.hw, m.chosenClass
	group, reference, spec := m.hw.GroupWork, m.groupReference, m.spec.Path
	return perform(m, "Loading homework students…", func(ctx context.Context) (rosterBatch, error) {
		b := rosterBatch{path: path}
		if path != "" {
			var err error
			if group {
				b.submissions, err = input.GroupSubmissions(path, c, reference, spec)
			} else {
				b.submissions, err = input.Submissions(path)
			}
			if err != nil {
				return b, err
			}
		}
		if c.ID == 0 {
			return b, nil
		}
		previous, err := db.BatchSubmissionStudents(ctx, storage.Batch{Homework: hw, ClassID: c.ID, Submissions: b.submissions})
		if err != nil {
			return b, err
		}
		seen := map[string]bool{}
		var students []grader.Student
		if !group {
			for _, sub := range b.submissions {
				students = append(students, sub.Student)
				seen[sub.Student.ID] = true
			}
		}
		for _, student := range previous {
			if !seen[student.ID] {
				students = append(students, student)
			}
		}
		b.matches, b.unresolved = c.Match(students)
		return b, nil
	}, func(m *model, b rosterBatch) tea.Cmd {
		m.batch = b
		if len(b.unresolved) > 0 {
			m.show(matchStudent)
			return nil
		}
		return m.applyRoster()
	})
}

func (m *model) matchOptions() []int {
	id := m.batch.unresolved[m.batch.step].ID
	taken := map[int]bool{}
	for studentID, pos := range m.batch.matches {
		if studentID != id {
			taken[pos] = true
		}
	}
	options := []int{-1} // Keep the original name for a nonmember.
	for i := range m.chosenClass.Members {
		if !taken[i] {
			options = append(options, i)
		}
	}
	return options
}

func (m *model) confirmMatch() tea.Cmd {
	id := m.batch.unresolved[m.batch.step].ID
	i := m.matchOptions()[m.cursor]
	if i >= 0 {
		m.batch.matches[id] = i
	} else {
		delete(m.batch.matches, id)
	}
	if m.batch.step+1 == len(m.batch.unresolved) {
		return m.applyRoster()
	}
	m.batch.step++
	m.show(matchStudent)
	return nil
}

func (m *model) applyRoster() tea.Cmd {
	db, hw, b, c, back := m.db, m.hw, m.batch, m.chosenClass, m.classBack
	fromGradebook := m.spec.Path == ""
	return perform(m, "Preparing homework…", func(ctx context.Context) (storage.Gradebook, error) {
		var err error
		if back == specView {
			err = db.PrepareBatch(ctx, storage.Batch{Homework: hw, UseSavedSpec: fromGradebook, Submissions: b.submissions, ClassID: c.ID, Matches: b.matches})
		} else {
			err = db.LinkClass(ctx, hw.GradebookID(), c.ID, b.matches)
		}
		if err != nil {
			return storage.Gradebook{}, err
		}
		return db.Gradebook(ctx, hw.GradebookID())
	}, func(m *model, data storage.Gradebook) tea.Cmd {
		m.class, m.records = data.Class, data.Records
		if back != specView {
			if data.Class.CourseNumber != "" {
				m.hw.RecordID = hw.GradebookID()
				m.hw.ClassID, m.hw.CourseNumber = data.Class.ID, data.Class.CourseNumber
				m.hw.Term, m.hw.Year = string(data.Class.Term), data.Class.Year
			}
			m.show(back)
			m.message = "Homework roster saved."
			return nil
		}
		m.queue = b.submissions
		for i, sub := range m.queue {
			if pos, ok := data.Class.Matches[sub.Student.ID]; ok {
				m.queue[i].Student.Name = data.Class.Members[pos].Name
			}
		}
		m.current, m.saved, m.skipped = 0, 0, 0
		m.gradingLog, m.liveGrades, m.liveDrawings = nil, nil, nil
		m.show(ready)
		return nil
	})
}

func studentLabel(s grader.Student) string {
	if s.DisplayID() == "" {
		return s.Name
	}
	return s.Name + "  ·  " + s.DisplayID()
}
