package tui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/storage"
)

type specCatalog struct {
	workspace string
	specs     []input.HomeworkFile
}

func (m *model) listSpecs() tea.Cmd {
	db := m.db
	return perform(m, "Loading homework specs…", func(ctx context.Context) (specCatalog, error) {
		workspace, err := currentWorkspace()
		if err != nil {
			return specCatalog{}, err
		}
		files, err := input.HomeworkFiles(ctx, ".")
		if err != nil {
			return specCatalog{}, err
		}
		saved, err := db.WorkspaceSpecs(ctx, workspace)
		if err != nil {
			return specCatalog{}, err
		}
		for _, hw := range saved {
			files = append(files, input.HomeworkFile{Homework: hw})
		}
		slices.SortStableFunc(files, func(a, b input.HomeworkFile) int {
			return strings.Compare(strings.ToLower(a.Homework.Title), strings.ToLower(b.Homework.Title))
		})
		return specCatalog{workspace: workspace, specs: files}, nil
	}, func(m *model, catalog specCatalog) tea.Cmd {
		m.catalog = catalog
		m.show(specPicker)
		return nil
	})
}

func (m *model) listHomework() tea.Cmd {
	selectedID := m.hw.GradebookID()
	return perform(m, "Loading homework…", m.db.Homeworks, func(m *model, hw []grader.Homework) tea.Cmd {
		m.assignments = hw
		m.show(homeworks)
		for i, record := range hw {
			if record.GradebookID() == selectedID {
				m.cursor = i
				break
			}
		}
		return nil
	})
}

func (m *model) openRecords(hw grader.Homework) tea.Cmd {
	type recordsWithFiles struct {
		storage.Gradebook
		files map[string][]string
	}
	db, mode := m.db, m.mode
	return perform(m, "Loading records…", func(ctx context.Context) (recordsWithFiles, error) {
		book, err := db.Gradebook(ctx, hw.GradebookID())
		data := recordsWithFiles{Gradebook: book}
		if err == nil && mode == "View" && !hw.GroupWork && len(book.Records) > 0 {
			data.files = findSavedSubmissions(ctx, db, hw)
		}
		return data, err
	}, func(m *model, data recordsWithFiles) tea.Cmd {
		m.hw, m.class, m.records, m.search = hw, data.Class, data.Records, ""
		m.savedGradeFiles = data.files
		m.cohort.exporting, m.history.openedGrade = false, false
		switch m.mode {
		case "Export":
			m.show(scope)
		case "View":
			m.show(students)
		case "Usage":
			m.show(usage)
		}
		return nil
	})
}

func (m *model) openSpecFile(path string, back screen) tea.Cmd {
	return perform(m, "Reading homework…", func(context.Context) (input.HomeworkFile, error) {
		return input.OpenHomework(path)
	}, func(m *model, file input.HomeworkFile) tea.Cmd {
		return m.showSpec(file, back)
	})
}

func (m *model) showSpec(file input.HomeworkFile, back screen) tea.Cmd {
	if file.Homework.GradebookID() != m.hw.GradebookID() {
		m.groupReference = ""
	}
	m.spec, m.hw, m.specBack = file, file.Homework, back
	m.show(specView)
	return nil
}

func (m *model) specLocation() string {
	if m.spec.Path != "" {
		return m.spec.Path
	}
	if m.course.class.ID != 0 {
		return "Gradebook · " + m.course.class.Label()
	}
	if m.rubric.creating && m.page != specView {
		return "Gradebook · " + m.catalog.workspace
	}
	return "Gradebook · " + m.hw.ID
}

type rubricDraft struct {
	creating         bool
	saveAfterClass   bool
	hw               grader.Homework
	path             []int // Index at each level, starting with a top-level question.
	field            string
	from             screen
	row              int
	option           int
	conflictQuestion int
}

func (m *model) newSpec() tea.Cmd {
	m.specBack = m.page
	m.groupReference = ""
	m.hw = grader.Homework{TotalPoints: 100}
	m.spec = input.HomeworkFile{}
	m.rubric = rubricDraft{hw: m.hw, creating: true}
	m.show(specEdit)
	return nil
}

func cloneQuestions(questions []grader.Question) []grader.Question {
	copy := slices.Clone(questions)
	for i := range copy {
		copy[i].Options = slices.Clone(copy[i].Options)
		copy[i].Questions = cloneQuestions(copy[i].Questions)
	}
	return copy
}

func (r *rubricDraft) question() *grader.Question {
	list := r.hw.Questions
	var q *grader.Question
	for _, i := range r.path {
		q = &list[i]
		list = q.Questions
	}
	return q
}

func (r *rubricDraft) children() *[]grader.Question {
	if q := r.question(); q != nil {
		return &q.Questions
	}
	return &r.hw.Questions
}

func (r *rubricDraft) number() string {
	parts := make([]string, len(r.path))
	for i, index := range r.path {
		parts[i] = strconv.Itoa(index + 1)
	}
	return "Q" + strings.Join(parts, ".")
}

func (m *model) editSpec() tea.Cmd {
	m.rubric = rubricDraft{hw: m.hw}
	m.rubric.hw.Questions = cloneQuestions(m.hw.Questions)
	m.show(specEdit)
	return nil
}

const (
	titleField       = "Title"
	idField          = "Homework ID"
	descriptionField = "Description"
	pointsField      = "Points"
	answerField      = "Answer key"
	optionField      = "Option"
	newQuestion      = "Add question"
	questionsItem    = "Questions"
	optionsItem      = "Options"
	childrenItem     = "Subquestions"
	deleteQuestion   = "Delete question"
	saveItem         = "Save homework spec"
	groupWorkItem    = "Group work"
	specClassItem    = "Class offering"
)

type specProperty struct{ label, value string }

func (m *model) properties() []specProperty {
	r := &m.rubric
	if m.page == specEdit {
		fields := []specProperty{{titleField, r.hw.Title}, {descriptionField, r.hw.Description}, {pointsField, fmt.Sprint(r.hw.TotalPoints)}}
		if m.spec.Path != "" || r.creating {
			fields = append(fields, specProperty{idField, r.hw.ID})
		}
		mode := "Off"
		if r.hw.GroupWork {
			mode = "On"
		}
		return append(fields, specProperty{questionsItem, fmt.Sprint(len(r.hw.Questions))}, specProperty{groupWorkItem, mode},
			specProperty{specClassItem, homeworkOffering(r.hw)}, specProperty{saveItem, ""})
	}
	q := r.question()
	return []specProperty{{titleField, q.Title}, {descriptionField, q.Description}, {pointsField, fmt.Sprint(q.TotalPoints)},
		{answerField, q.Answer}, {optionsItem, fmt.Sprint(len(q.Options))}, {childrenItem, fmt.Sprint(len(q.Questions))}, {deleteQuestion, ""}}
}

func (m *model) isRubricMenu() bool {
	return m.page == specEdit || m.page == specQuestions || m.page == specQuestion || m.page == specOptions
}

func (m *model) rubricRows() []string {
	var rows []string
	switch m.page {
	case specQuestions:
		for i, q := range *m.rubric.children() {
			rows = append(rows, fmt.Sprintf("%d. %s   ·   %g points", i+1, q.Title, q.TotalPoints))
		}
		return append(rows, newQuestion+"…")
	case specOptions:
		for i, option := range m.rubric.question().Options {
			rows = append(rows, fmt.Sprintf("%d. %s", i+1, option))
		}
		return append(rows, "Add option…")
	default:
		for _, prop := range m.properties() {
			label := prop.label
			if prop.value != "" {
				label += "   " + prop.value
			}
			rows = append(rows, label)
		}
	}
	return rows
}

func (m *model) chooseSpecItem() tea.Cmd {
	r := &m.rubric
	switch m.page {
	case specQuestions:
		if m.cursor == len(*r.children()) {
			return m.editProperty(newQuestion, "")
		}
		r.path = append(r.path, m.cursor)
		m.show(specQuestion)
	case specOptions:
		r.option = m.cursor
		options := r.question().Options
		value := ""
		if r.option < len(options) {
			value = options[r.option]
		}
		return m.editProperty(optionField, value)
	default:
		prop := m.properties()[m.cursor]
		switch prop.label {
		case questionsItem, childrenItem:
			m.show(specQuestions)
		case optionsItem:
			m.show(specOptions)
		case groupWorkItem:
			r.hw.GroupWork = !r.hw.GroupWork
		case specClassItem:
			return m.pickClass(specEdit)
		case deleteQuestion:
			r.from, r.row = m.page, m.cursor
			m.show(specDelete)
		case saveItem:
			return m.saveSpec()
		default:
			return m.editProperty(prop.label, prop.value)
		}
	}
	return nil
}

func (m *model) sizeEditor() {
	m.editor.SetWidth(m.contentWidth())
	m.editor.SetHeight(m.listHeight())
}

func (m *model) editProperty(field, value string) tea.Cmd {
	r := &m.rubric
	r.from, r.row, r.field = m.page, m.cursor, field
	multiline := field == descriptionField || field == answerField || field == optionField || (field == titleField && m.page == specQuestion) || strings.ContainsAny(value, "\t\r\n")
	if !multiline {
		return m.form(specValue, value, field)
	}
	editor := textarea.New()
	editor.MaxHeight, editor.Prompt, editor.ShowLineNumbers = 0, "", false
	value = strings.ReplaceAll(value, "\r\n", "\n")
	m.editorTab = ""
	if strings.ContainsRune(value, '\t') {
		glyph := '⇥'
		for strings.ContainsRune(value, glyph) {
			glyph++
		}
		m.editorTab = string(glyph)
		value = strings.ReplaceAll(value, "\t", m.editorTab)
	}
	editor.SetValue(value)
	if editor.Value() != value {
		m.message = "This field exceeds the text editor’s limits."
		return nil
	}
	m.editor = editor
	m.sizeEditor()
	m.show(specParagraph)
	cmd := m.editor.Focus()
	m.editor, _ = m.editor.Update(tea.KeyMsg{Type: tea.KeyCtrlHome})
	return cmd
}

func (m *model) applySpecValue(value string) tea.Cmd {
	r := &m.rubric
	q := r.question()
	switch r.field {
	case idField, titleField, newQuestion, optionField:
		if strings.TrimSpace(value) == "" {
			m.message = "Enter a value for " + strings.ToLower(r.field) + "."
			return nil
		}
	}
	switch r.field {
	case idField:
		r.hw.ID = strings.TrimSpace(value)
	case titleField:
		if q == nil {
			r.hw.Title = value
		} else {
			q.Title = value
		}
	case descriptionField:
		if q == nil {
			r.hw.Description = value
		} else {
			q.Description = value
		}
	case pointsField:
		points, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || math.IsNaN(points) || math.IsInf(points, 0) || points < 0 {
			m.message = "Enter a nonnegative number of points."
			return nil
		}
		if q == nil {
			r.hw.TotalPoints = points
		} else {
			q.TotalPoints = points
		}
	case answerField:
		q.Answer = value
	case optionField:
		if r.option == len(q.Options) {
			q.Options = append(q.Options, value)
		} else {
			q.Options[r.option] = value
		}
	case newQuestion:
		children := r.children()
		*children = append(*children, grader.Question{Title: strings.TrimSpace(value), TotalPoints: 1})
		r.path = append(r.path, len(*children)-1)
		m.show(specQuestion)
		return nil
	}
	m.closeProperty()
	return nil
}

func (m *model) closeProperty() {
	if m.page == specParagraph {
		m.editor.Blur()
	}
	m.show(m.rubric.from)
	m.cursor = m.rubric.row
}

func (m *model) leaveQuestion() int {
	r := &m.rubric
	last := len(r.path) - 1
	i := r.path[last]
	r.path = r.path[:last]
	m.show(specQuestions)
	m.cursor = i
	return i
}

func (m *model) deleteSpecItem() {
	r := &m.rubric
	if r.from == specOptions {
		q := r.question()
		q.Options = slices.Delete(q.Options, r.option, r.option+1)
		m.show(specOptions)
		m.cursor = r.option
		return
	}
	i := m.leaveQuestion()
	children := r.children()
	*children = slices.Delete(*children, i, i+1)
}

func (m *model) moveSpecQuestion(key string) {
	questions := *m.rubric.children()
	i, j := m.cursor, m.cursor+1
	if key == "[" {
		j = i - 1
	}
	if i < len(questions) && j >= 0 && j < len(questions) {
		questions[i], questions[j] = questions[j], questions[i]
		m.cursor = j
	}
}

func (m *model) leaveSpecEditor() tea.Cmd {
	if reflect.DeepEqual(m.hw, m.rubric.hw) {
		return m.closeSpecEditor()
	} else {
		m.rubric.from, m.rubric.row = m.page, m.cursor
		m.show(specDiscard)
	}
	return nil
}

func (m *model) closeSpecEditor() tea.Cmd {
	if m.specBack == classHomework || m.specBack == classHomeworkActions {
		m.show(m.specBack)
		return nil
	}
	if m.rubric.creating {
		if m.specBack == specPath {
			return m.form(specPath, "", "./homework.yaml")
		}
		return m.listSpecs()
	}
	m.show(specView)
	return nil
}

func (m *model) backInSpec() tea.Cmd {
	r := &m.rubric
	switch m.page {
	case specEdit:
		return m.leaveSpecEditor()
	case specQuestions:
		if len(r.path) == 0 {
			m.show(specEdit)
		} else {
			m.show(specQuestion)
		}
	case specQuestion:
		m.leaveQuestion()
	case specOptions:
		m.show(specQuestion)
	case specDelete:
		m.show(r.from)
		m.cursor = r.row
		if r.from == specOptions {
			m.cursor = r.option
		}
	case specDiscard, specValue, specParagraph, specConflict:
		m.closeProperty()
	case specCopy, specReplace:
		replacing := m.page == specReplace
		m.show(specConflict)
		if replacing {
			m.cursor = 1
		}
	}
	return nil
}

func (m *model) saveSpec() tea.Cmd {
	hw, creating := m.rubric.hw, m.rubric.creating
	if err := hw.Validate(); err != nil {
		m.message = err.Error()
		return nil
	}
	if creating && hw.CourseNumber == "" {
		m.rubric.saveAfterClass = true
		return m.pickClass(specEdit)
	}
	if reflect.DeepEqual(hw, m.spec.Homework) {
		return m.closeSpecEditor()
	}
	mode := updateRubric
	if creating {
		mode = createRubric
	}
	return m.persistSpec(hw, mode, "Homework spec saved.")
}

func (m *model) saveSpecCopy(id string) tea.Cmd {
	if id == "" || id == m.spec.Homework.ID {
		m.message, m.messageKind = "Enter a different homework ID.", errorMessage
		return nil
	}
	hw := m.rubric.hw
	hw.ID, hw.RecordID, hw.DisplayTitle = id, "", ""
	return m.persistSpec(hw, createRubric, fmt.Sprintf("Revised homework saved as %s.", id))
}

type rubricSaveMode int

const (
	updateRubric rubricSaveMode = iota
	createRubric
	replaceRubric
)

func (m *model) persistSpec(hw grader.Homework, mode rubricSaveMode, notice string) tea.Cmd {
	type saveResult struct {
		file     input.HomeworkFile
		conflict *storage.GradedQuestionConflict
	}
	file, db, workspace := m.spec, m.db, m.catalog.workspace
	return perform(m, "Saving homework spec…", func(ctx context.Context) (saveResult, error) {
		if file.Path != "" {
			saved, err := file.Save(hw)
			return saveResult{file: saved}, err
		}
		if mode == createRubric {
			if workspace == "" {
				var err error
				workspace, err = currentWorkspace()
				if err != nil {
					return saveResult{}, err
				}
			}
			resolved, err := db.ResolveHomeworkClass(ctx, hw)
			if err != nil {
				return saveResult{}, err
			}
			return saveResult{file: input.HomeworkFile{Homework: resolved}}, db.CreateHomework(ctx, resolved, workspace)
		}
		saved := saveResult{file: input.HomeworkFile{Homework: hw}}
		if mode == replaceRubric {
			return saved, db.ReplaceHomework(ctx, file.Homework, hw)
		}
		err := db.UpdateHomework(ctx, file.Homework, hw)
		if errors.As(err, &saved.conflict) {
			return saved, nil
		}
		return saved, err
	}, func(m *model, saved saveResult) tea.Cmd {
		if saved.conflict != nil {
			m.rubric.from, m.rubric.row = m.page, m.cursor
			m.rubric.conflictQuestion = saved.conflict.Number
			m.show(specConflict)
			return nil
		}
		m.spec, m.hw = saved.file, saved.file.Homework
		m.rubric.creating = false
		if m.specBack == classHomework || m.specBack == classHomeworkActions {
			m.specBack = classHomeworkActions
			m.showCourseHomeworkActions()
		} else {
			m.show(specView)
		}
		m.message = notice
		return nil
	})
}
