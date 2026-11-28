// Package tui implements the interactive grading, review, export and usage screens.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/gradebookmcp"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
	"github.com/sirily11/ai-grader/internal/viewer"
)

type screen int

const (
	home screen = iota
	models
	specPicker
	specPath
	specView
	specEdit
	specQuestions
	specQuestion
	specOptions
	specValue
	specParagraph
	specDelete
	specDiscard
	specConflict
	specCopy
	specReplace
	classes
	rosterPath
	className
	classNumber
	classTerm
	classYear
	classMembers
	matchStudent
	groupReferencePath
	folderPath
	ready
	review
	finished
	homeworks
	renameHomework
	confirmHomeworkDelete
	students
	savedSubmissionPath
	questions
	overallFeedback
	detail
	editScore
	confirmScore
	scope
	format
	preview
	destination
	confirmReplace
	usage
	usageDetail
	cohortYear
	cohortTerm
	cohortClass
	cohortGrades
	studentDirectory
	studentHistory
	exportChat
	exportChatSave
	exportChatSaved
	classHome
	classHomework
	classHomeworkActions
	classHomeworkImport
	classCreateRoster
	manageStudent
	studentFirstName
	studentLastName
	studentEmail
	studentID
	confirmStudentDelete
	mcpSettings
	mcpPort
)

var modes = []string{"Grade", "Export", "View", "Usage", "Homework specs", "Classes"}

type messageKind int

const (
	noticeMessage messageKind = iota
	errorMessage
	gradingErrorMessage
)

type model struct {
	ctx             context.Context
	db              *storage.Store
	provider        agent.Provider
	modelChoices    []agent.Model
	preset, modelID string
	page            screen
	mode            string
	width, height   int
	cursor, scroll  int
	field           textinput.Model
	paths           pathDropdown
	search          string
	editingSearch   bool
	message         string
	messageKind     messageKind

	busy      string
	cancel    context.CancelFunc
	operation uint64

	hw                                         grader.Homework
	assignments                                []grader.Homework
	records                                    []grader.Record
	savedGradeFiles                            map[string][]string
	studentIndex, studentCursor, questionIndex int
	draft                                      grader.Grade
	gradedOnly                                 bool
	ext                                        string

	catalog                 specCatalog
	spec                    input.HomeworkFile
	specBack                screen
	editor                  textarea.Model
	editorTab               string
	rubric                  rubricDraft
	class, chosenClass      roster.Class
	classChoices            []roster.Summary
	classBack               screen
	rosterFile              string
	imported                input.RosterCSV
	classDraft              roster.Summary
	batch                   rosterBatch
	groupReference          string
	referenceBack           screen
	queue                   []grader.Submission
	current, saved, skipped int
	auto                    bool
	timer                   uint64
	result                  grader.Result
	gradingLog              []gradingEntry
	gradingTop              int
	followGrading           bool
	liveGrades              map[int]grader.Grade // Question grades the agent recorded during this turn.
	liveDrawings            map[int]grader.PDFAnnotations
	liveQuestion            *int
	gradingStarted          time.Time
	spinFrame               int // Spinner animation frame.
	viewer                  reviewViewer
	openBrowser             func(string) error
	cohort                  cohortNavigation
	history                 studentNavigation
	chat                    exportConversation
	course                  courseNavigation
	classManagement         classManagement
	studentManagement       studentManagement
	mcp                     *gradebookmcp.Service
}

func New(ctx context.Context, db *storage.Store, provider agent.Provider, preset string, mcp *gradebookmcp.Service) tea.Model {
	return &model{ctx: ctx, db: db, provider: provider, preset: preset, modelID: preset, width: 80, height: 24, openBrowser: viewer.OpenBrowser, mcp: mcp}
}

func (m *model) Init() tea.Cmd {
	m.course.enabled = true
	m.show(classHome)
	return m.openClassHome()
}

func (m *model) show(page screen) {
	if (m.page.batchReview() && !page.batchReview()) || (m.page.savedGradeReview() && !page.savedGradeReview()) {
		m.closeViewer()
	}
	m.page, m.cursor, m.scroll = page, 0, 0
	m.editingSearch = false
	m.field.Blur()
}

func (m *model) form(page screen, value, placeholder string) tea.Cmd {
	m.show(page)
	m.field = textinput.New()
	m.field.Prompt = "› "
	m.field.Placeholder = placeholder
	m.field.Width = m.fieldWidth()
	m.field.SetValue(value)
	m.field.CursorEnd()
	m.paths = pathDropdown{}
	if m.isPathForm() {
		m.updatePaths()
	}
	return m.field.Focus()
}

func (m *model) fieldWidth() int {
	if m.page == specCopy || m.page == mcpPort {
		return m.dialogWidth() - 4
	}
	return max(4, min(m.width-9, 84))
}

func (m *model) reset() {
	m.closeViewer()
	*m = model{ctx: m.ctx, db: m.db, provider: m.provider, preset: m.preset, modelID: m.preset, width: m.width, height: m.height, operation: m.operation + 1, timer: m.timer + 1, openBrowser: m.openBrowser, mcp: m.mcp}
}

type completed struct {
	id    uint64
	apply func(*model) tea.Cmd
	err   error
}

func perform[T any](m *model, label string, work func(context.Context) (T, error), then func(*model, T) tea.Cmd) tea.Cmd {
	m.operation++
	id := m.operation
	ctx, cancel := context.WithCancel(m.ctx)
	m.busy, m.cancel = label, cancel
	return func() tea.Msg {
		value, err := work(ctx)
		return completed{id, func(m *model) tea.Cmd { return then(m, value) }, err}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.field.Width = m.fieldWidth()
		if m.page == specParagraph {
			m.sizeEditor()
		}
		if m.page == exportChat {
			m.sizeChatEditor()
		}
	case completed:
		if msg.id != m.operation || m.busy == "" {
			break
		}
		m.cancel()
		m.busy, m.cancel = "", nil
		if msg.err != nil {
			m.auto = false
			if !errors.Is(msg.err, context.Canceled) {
				m.message, m.messageKind = msg.err.Error(), errorMessage
			}
			break
		}
		return m, msg.apply(m)
	case progressMsg:
		if m.isGrading() && m.operation == msg.id {
			m.applyGradingUpdate(msg.update)
			m.publishViewer(false)
			return m, waitProgress(msg.ctx, msg.id, msg.ch)
		}
	case viewerEditMsg:
		if msg.server != m.viewer.server {
			return m, nil
		}
		m.applyViewerEdit(msg.edit)
		return m, waitViewerEdit(msg.server)
	case animateMsg:
		if m.busy != "" {
			m.spinFrame++
		}
		return m, nil
	case advanceMsg:
		if msg.id == m.timer && m.auto && m.page == review && m.busy == "" {
			return m, m.advance()
		}
	case tea.KeyMsg:
		key := msg.String()
		if key == "ctrl+c" {
			m.closeViewer()
			if m.cancel != nil {
				m.cancel()
			}
			return m, tea.Quit
		}
		if m.busy != "" {
			if m.busy == namingLabel && key == "esc" {
				m.cancel()
				m.operation++
				m.busy, m.cancel = "", nil
				return m, nil
			}
			if m.busy == gradingLabel {
				switch key {
				case "shift+tab":
					m.auto = !m.auto
				case "esc":
					m.auto = false
					m.cancel()
					m.busy = cancelGradingLabel
					m.publishViewer(false)
				}
			}
			if m.isGrading() {
				if key == "o" || key == "O" {
					return m, m.openReviewViewer()
				}
				m.moveGradingLog(key)
			}
			if m.busy == exportPlanningLabel && key == "esc" {
				m.cancel()
			}
			return m, nil
		}
		if m.message != "" {
			kind := m.messageKind
			m.message, m.messageKind = "", noticeMessage
			if kind == gradingErrorMessage {
				if key == "n" || key == "N" {
					return m, m.skipSubmission()
				}
				m.auto = false
			}
			return m, nil
		}
		if key == "esc" {
			if m.isPathForm() && len(m.paths.matches) > 0 {
				m.paths.matches = nil
				m.paths.selected = -1
				return m, nil
			}
			return m, m.back()
		}
		if m.page == exportChat {
			return m, m.updateExportChat(msg)
		}
		if m.page == confirmHomeworkDelete {
			switch key {
			case "y", "Y":
				return m, m.changeHomeworkRecord()
			case "enter", "n", "N":
				return m, m.back()
			}
			return m, nil
		}
		if m.page == specReplace {
			switch key {
			case "y", "Y":
				return m, m.persistSpec(m.rubric.hw, replaceRubric, "Homework spec replaced.")
			case "enter", "n", "N":
				return m, m.backInSpec()
			}
			return m, nil
		}
		if m.page == confirmStudentDelete {
			return m, m.confirmStudentDeletion(key)
		}
		if m.page == specParagraph {
			if key == "ctrl+s" {
				value := m.editor.Value()
				if m.editorTab != "" {
					value = strings.ReplaceAll(value, m.editorTab, "\t")
				}
				return m, m.applySpecValue(value)
			}
			if key == "tab" {
				indent := m.editorTab
				if indent == "" {
					indent = "  "
				}
				m.editor.InsertString(indent)
				return m, nil
			}
			var cmd tea.Cmd
			m.editor, cmd = m.editor.Update(msg)
			return m, cmd
		}
		if m.page == specPath && key == "ctrl+n" {
			return m, m.newSpec()
		}
		if (m.page == students || m.page == studentDirectory) && m.editingSearch {
			if key == "enter" {
				m.editingSearch = false
				m.field.Blur()
				if m.page == students {
					m.publishSavedGradeSelection()
				}
				return m, nil
			}
			var cmd tea.Cmd
			m.field, cmd = m.field.Update(msg)
			m.search = m.field.Value()
			m.cursor = 0
			return m, cmd
		}
		if m.isForm() {
			if m.isPathForm() {
				if handled, cmd := m.pathKey(key); handled {
					return m, cmd
				}
			}
			if key == "enter" {
				return m, m.submit()
			}
			return m, m.updateField(msg)
		}
		if handled, cmd := m.courseKey(key); handled {
			return m, cmd
		}
		if m.page == mcpSettings {
			return m, m.mcpKey(key)
		}
		switch key {
		case "left", "right":
			if m.page == ready || m.page == review {
				next := m.current + 1
				if key == "left" {
					next = m.current - 1
				}
				if next >= 0 && next < len(m.queue) {
					m.auto = false
					return m, m.selectSubmission(next)
				}
			}
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
			cursor := m.cursor
			m.move(key)
			if m.page == students && m.cursor != cursor {
				m.publishSavedGradeSelection()
			}
		case "enter", "y", "Y":
			return m, m.selectItem(key)
		case "ctrl+s":
			if m.isRubricMenu() {
				return m, m.saveSpec()
			}
		case "[", "]":
			if m.page == specQuestions {
				m.moveSpecQuestion(key)
			}
		case "r", "R":
			if m.canManageHomework() {
				m.hw = m.assignments[m.cursor]
				return m, m.form(renameHomework, m.hw.GradebookTitle(), "Homework name")
			}
		case "d", "D":
			if m.canManageHomework() {
				m.hw = m.assignments[m.cursor]
				m.show(confirmHomeworkDelete)
				return m, nil
			}
			if m.page == specOptions && m.cursor < len(m.rubric.question().Options) {
				m.rubric.from, m.rubric.option = specOptions, m.cursor
				m.show(specDelete)
			}
		case "e", "E":
			if m.page == specView {
				return m, m.editSpec()
			}
			if m.page == detail && !m.history.openedGrade {
				g := m.grade()
				return m, m.form(editScore, fmt.Sprint(g.Score), "Score")
			}
		case "s", "S":
			if m.page == homeworks && m.mode == "View" {
				return m, m.loadStudentDirectory()
			}
			if m.page == students {
				return m, m.showSpec(input.HomeworkFile{Homework: m.hw}, students)
			}
		case "g", "G":
			if m.page == ready && m.hw.GroupWork {
				return m, m.groupReferenceForm(ready)
			}
		case "c", "C":
			if m.page == homeworks && (m.mode == "Export" || m.mode == "View") {
				return m, m.pickCohort(homeworks, m.mode == "Export")
			}
			if (m.page == students || m.page == scope) && m.hw.CourseNumber == "" {
				return m, m.pickClass(m.page)
			}
		case "a", "A":
			if m.page == homeworks && m.mode == "Export" {
				return m, m.openExportChat()
			}
		case "o", "O":
			if (m.page.batchReview() && len(m.queue) > 0) || m.canOpenSavedGradesViewer() {
				return m, m.openReviewViewer()
			}
			if m.page == specPicker && m.mode == "Homework specs" {
				return m, m.form(specPath, "", "./homework.yaml")
			}
		case "f", "F":
			if m.page == students && !m.hw.GroupWork && len(m.records) > 0 {
				m.studentCursor = m.cursor
				return m, m.form(savedSubmissionPath, "", "./submissions")
			}
		case "/":
			if m.page == students || m.page == studentDirectory {
				cmd := m.form(m.page, m.search, "Student name, ID, or email")
				m.editingSearch = true
				return m, cmd
			}
		case "shift+tab":
			switch m.page {
			case ready:
				m.auto = !m.auto
				return m, m.autoGrade()
			case review:
				m.auto = !m.auto
				return m, m.autoAdvance()
			}
		case "n", "N":
			switch m.page {
			case ready:
				return m, m.skipSubmission()
			case confirmScore, confirmReplace, specDelete, specDiscard:
				return m, m.back()
			}
		case "q":
			if m.page == specConflict {
				return m, m.backInSpec()
			}
			if m.isRubricMenu() {
				return m, m.leaveSpecEditor()
			}
			if m.page == home || m.page == classHome {
				return m, tea.Quit
			}
			return m, m.returnHome()
		}
	default:
		if m.page == exportChat {
			return m, m.updateExportChat(msg)
		}
		if m.page == specParagraph {
			var cmd tea.Cmd
			m.editor, cmd = m.editor.Update(msg)
			return m, cmd
		}
		if m.isForm() || m.editingSearch {
			cmd := m.updateField(msg)
			if m.editingSearch && m.search != m.field.Value() {
				m.search = m.field.Value()
				m.cursor = 0
			}
			return m, cmd
		}
	}
	return m, nil
}

func (m *model) isForm() bool {
	switch m.page {
	case editScore, className, classNumber, classYear, specValue, specCopy, renameHomework, exportChatSave, studentFirstName, studentLastName, studentEmail, studentID, mcpPort:
		return true
	}
	return m.isPathForm()
}

func (m *model) selectItem(key string) tea.Cmd {
	if key != "enter" && m.page != ready && m.page != review && m.page != confirmScore && m.page != confirmReplace && m.page != specDelete && m.page != specDiscard {
		return nil
	}
	switch m.page {
	case home:
		m.mode = modes[m.cursor]
		switch m.mode {
		case "Classes":
			return m.pickClass(home)
		case "Grade":
			if catalog, ok := m.provider.(agent.ModelCatalog); ok && m.preset == "" {
				m.show(models)
				return perform(m, "Loading grading models…", catalog.Models, func(m *model, choices []agent.Model) tea.Cmd {
					m.modelChoices = choices
					return nil
				})
			}
			return m.listSpecs()
		case "Homework specs":
			return m.listSpecs()
		}
		return m.listHomework()
	case models:
		m.modelID = ""
		if m.cursor > 0 {
			m.modelID = m.modelChoices[m.cursor-1].ID
		}
		if m.course.grading {
			return m.loadCourseGradingRoster()
		}
		return m.listSpecs()
	case specPicker:
		if m.cursor == len(m.catalog.specs) {
			return m.newSpec()
		}
		file := m.catalog.specs[m.cursor]
		if file.Path != "" {
			return m.openSpecFile(file.Path, specPicker)
		}
		return m.showSpec(file, specPicker)
	case homeworks:
		if len(m.assignments) == 0 {
			return nil
		}
		return m.openRecords(m.assignments[m.cursor])
	case specView:
		if m.mode == "Grade" {
			return m.pickClass(specView)
		}
	case specEdit, specQuestion, specQuestions, specOptions:
		return m.chooseSpecItem()
	case specDelete:
		m.deleteSpecItem()
	case specDiscard:
		return m.closeSpecEditor()
	case specConflict:
		if m.cursor == 0 {
			return m.form(specCopy, "", "New homework ID")
		}
		m.show(specReplace)
	case classes:
		return m.chooseClass()
	case classTerm:
		return m.chooseClassTerm()
	case classCreateRoster:
		return m.chooseClassCreateRoster()
	case classHome, classHomework, classHomeworkActions:
		return m.chooseCourseItem()
	case manageStudent:
		return m.chooseStudentManagement()
	case cohortYear, cohortTerm, cohortClass, cohortGrades, studentDirectory, studentHistory:
		return m.chooseDataItem()
	case exportChatSaved:
		return m.loadSavedExport()
	case matchStudent:
		return m.confirmMatch()
	case ready:
		return m.startGrade()
	case review:
		return m.advance()
	case finished:
		if m.course.grading {
			m.showCourseHomeworkActions()
			return nil
		}
		return m.returnHome()
	default:
		return m.selectRecord()
	}
	return nil
}

func (m *model) back() tea.Cmd {
	switch m.page {
	case mcpSettings:
		return m.openClassHome()
	case mcpPort:
		m.show(mcpSettings)
	case classHome:
		return tea.Quit
	case home:
		if m.course.enabled {
			return m.openClassHome()
		}
		return tea.Quit
	case classHomework:
		return m.openClassHome()
	case classHomeworkActions:
		return m.openCourse(m.course.class.ID)
	case classHomeworkImport:
		m.show(classHomework)
	case models:
		if m.course.grading {
			m.showCourseHomeworkActions()
			return nil
		}
		return m.returnHome()
	case specPath:
		return m.listSpecs()
	case specPicker:
		if _, ok := m.provider.(agent.ModelCatalog); m.mode == "Grade" && ok && m.preset == "" {
			m.show(models)
		} else {
			return m.returnHome()
		}
	case folderPath:
		if m.hw.GroupWork {
			return m.groupReferenceForm(classes)
		}
		if m.course.grading {
			m.showCourseHomeworkActions()
			return nil
		}
		return m.pickClass(specView)
	case groupReferencePath:
		if m.referenceBack == ready {
			m.show(ready)
			return nil
		}
		if m.course.grading {
			m.showCourseHomeworkActions()
			return nil
		}
		return m.pickClass(specView)
	case classes:
		m.rubric.saveAfterClass = false
		m.show(m.classBack)
	case classMembers:
		return m.pickClass(home)
	case rosterPath:
		return m.backFromRosterPath()
	case className:
		return m.backFromClassName()
	case classNumber:
		return m.form(className, m.classDraft.Name, "Class name")
	case classTerm:
		return m.form(classNumber, m.classDraft.CourseNumber, "MSBD5017")
	case classYear:
		m.showClassTerms()
	case classCreateRoster:
		return m.backFromClassCreateRoster()
	case manageStudent, studentFirstName, studentLastName, studentEmail, studentID, confirmStudentDelete:
		return m.studentManagementBack()
	case matchStudent:
		if m.batch.step > 0 {
			delete(m.batch.matches, m.batch.unresolved[m.batch.step].ID)
			m.batch.step--
			m.show(matchStudent)
		} else if m.classBack == specView {
			return m.form(folderPath, m.batch.path, "./submissions")
		} else {
			return m.pickClass(m.classBack)
		}
	case specView:
		switch m.specBack {
		case specPath:
			return m.form(specPath, m.spec.Path, "./homework.yaml")
		case students:
			return m.openRecords(m.hw)
		case classHomeworkActions:
			m.showCourseHomeworkActions()
		default:
			return m.listSpecs()
		}
	case specEdit, specQuestion, specQuestions, specOptions, specValue, specParagraph, specDelete, specDiscard, specConflict, specCopy, specReplace:
		return m.backInSpec()
	case renameHomework, confirmHomeworkDelete:
		return m.listHomework()
	case savedSubmissionPath:
		m.show(students)
		m.cursor = m.studentCursor
	case students:
		if m.editingSearch {
			m.editingSearch = false
			m.field.Blur()
			m.publishSavedGradeSelection()
			return nil
		}
		m.show(m.homeworkRecordBack())
	case questions:
		if m.history.openedGrade {
			m.history.openedGrade = false
			m.show(studentHistory)
			m.cursor = m.history.assignmentCursor
		} else {
			m.show(students)
			m.cursor = m.studentCursor
			m.publishSavedGradeSelection()
		}
	case overallFeedback:
		m.show(questions)
		m.cursor = len(m.hw.Questions)
	case detail:
		m.show(questions)
		m.cursor = m.questionIndex
	case editScore:
		m.show(detail)
	case confirmScore:
		return m.form(editScore, fmt.Sprint(m.draft.Score), "Score")
	case usageDetail:
		m.show(usage)
		m.cursor = m.studentCursor
	case scope, usage:
		m.show(m.homeworkRecordBack())
	case format:
		if m.cohort.exporting {
			return m.returnToReport()
		}
		m.show(scope)
	case preview:
		m.show(format)
	case destination:
		m.show(preview)
	case confirmReplace:
		return m.form(destination, m.field.Value(), "Export path")
	case cohortYear, cohortTerm, cohortClass, cohortGrades, studentDirectory, studentHistory:
		return m.backInData()
	case exportChat:
		m.show(m.course.chatBack)
	case exportChatSaved, exportChatSave:
		return m.focusExportChat()
	case ready:
		if m.course.grading {
			return m.form(folderPath, m.batch.path, "./submissions")
		}
		return m.returnHome()
	case review, finished:
		if m.course.grading {
			m.showCourseHomeworkActions()
			return nil
		}
		return m.returnHome()
	default:
		return m.returnHome()
	}
	return nil
}

func (m *model) submit() tea.Cmd {
	path := strings.TrimSpace(m.field.Value())
	switch m.page {
	case mcpPort:
		return m.saveMCPPort(path)
	case savedSubmissionPath:
		return m.selectSavedSubmissionFiles(path)
	case specPath, folderPath:
		if path == "" {
			m.message = "Enter a path to continue."
			return nil
		}
		if m.page == specPath {
			return m.openSpecFile(path, specPath)
		}
		return m.matchRoster(path)
	case editScore:
		return m.prepareEdit(path)
	case renameHomework:
		return m.changeHomeworkRecord()
	case specValue:
		return m.applySpecValue(m.field.Value())
	case specCopy:
		return m.saveSpecCopy(path)
	case rosterPath:
		return m.importRoster(path)
	case classHomeworkImport:
		return m.importCourseHomework(path)
	case groupReferencePath:
		ref, err := input.GroupReference(path)
		if err != nil {
			m.message = err.Error()
			return nil
		}
		m.groupReference = ref
		if m.referenceBack == ready {
			m.show(ready)
			return nil
		}
		return m.form(folderPath, "", "./submissions")
	case className:
		return m.enterClassNumber(path)
	case classNumber:
		return m.enterClassTerm(path)
	case classYear:
		return m.createCourseClass(path)
	case exportChatSave:
		return m.saveChatExport(path)
	case studentFirstName, studentLastName, studentEmail, studentID:
		return m.submitStudentManagement(path)
	case destination:
		return m.writeExport(path)
	}
	return nil
}

func (m *model) move(key string) {
	n := len(m.items())
	pos := &m.cursor
	if m.page == detail || m.page == review || m.page == overallFeedback || m.page == usageDetail || m.page == specView {
		pos = &m.scroll
		n = max(1, len(m.detailLines())-m.detailHeight()+1)
	}
	offset := 1
	switch key {
	case "up", "k":
		offset = -1
	case "pgup":
		offset = -m.listHeight()
	case "pgdown":
		offset = m.listHeight()
	case "home":
		offset = -n
	case "end":
		offset = n
	}
	*pos = max(0, min(n-1, *pos+offset))
}

type advanceMsg struct{ id uint64 }

func (m *model) autoAdvance() tea.Cmd {
	m.timer++
	if !m.auto {
		return nil
	}
	id := m.timer
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return advanceMsg{id} })
}
