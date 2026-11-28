package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirily11/ai-grader/internal/grader"
)

// Rubrics, student names, provider output, and errors can all contain terminal controls.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(s))
}

func (m *model) listHeight() int {
	height := m.height - 10
	if m.canOpenSavedGradesViewer() && m.viewer.note != "" {
		height -= lipgloss.Height(m.wrap(m.viewer.note)) + 1
	}
	return max(1, height)
}

func (m *model) contentWidth() int    { return max(8, m.width-4) }
func (m *model) wrap(s string) string { return ansi.Hardwrap(clean(s), m.contentWidth(), true) }

func (m *model) items() []string {
	var rows []string
	switch m.page {
	case home:
		return modes
	case classHome, classHomework, classHomeworkActions:
		return m.courseItems()
	case classCreateRoster:
		return classCreateRosterItems
	case manageStudent:
		return m.studentManagementRows()
	case specEdit, specQuestion, specQuestions, specOptions:
		return m.rubricRows()
	case specConflict:
		return []string{"Save as new homework", "Replace existing homework"}
	case ready:
		for _, path := range m.queue[m.current].Files() {
			rows = append(rows, filepath.Base(path))
		}
	case classes:
		if m.classCanSkip() {
			if m.hw.GroupWork {
				rows = append(rows, "Use names from group evidence")
			} else {
				rows = append(rows, "Use submission names")
			}
		}
		for _, c := range m.classChoices {
			rows = append(rows, fmt.Sprintf("%s   ·   %d students", c.Label(), c.Size))
		}
		if m.classCanImport() {
			rows = append(rows, "Import class CSV…")
		}
		return rows
	case classTerm:
		return termLabels(classTerms)
	case classMembers:
		for _, member := range m.chosenClass.Members {
			rows = append(rows, studentLabel(member))
		}
	case matchStudent:
		for _, i := range m.matchOptions() {
			if i < 0 {
				rows = append(rows, "Keep the recorded name")
			} else {
				rows = append(rows, studentLabel(m.chosenClass.Members[i]))
			}
		}
	case models:
		rows = append(rows, "Use configured default")
		for _, model := range m.modelChoices {
			label := model.ID
			if model.Name != "" && model.Name != model.ID {
				label += "   ·   " + model.Name
			}
			rows = append(rows, label)
		}
	case specPicker:
		for _, file := range m.catalog.specs {
			source := file.Path
			if source == "" {
				source = "Gradebook"
			}
			if file.Homework.CourseNumber != "" {
				source = homeworkOffering(file.Homework) + "   ·   " + source
			}
			rows = append(rows, fmt.Sprintf("%s   ·   %s   ·   %s", file.Homework.Title, file.Homework.ID, source))
		}
		return append(rows, "New homework spec…")
	case homeworks:
		for _, h := range m.assignments {
			label := fmt.Sprintf("%s   ·   %s", h.GradebookTitle(), h.ID)
			if h.CourseNumber != "" {
				label += "   ·   " + homeworkOffering(h)
			}
			rows = append(rows, label)
		}
	case students:
		for _, i := range m.filteredStudents() {
			r := m.records[i]
			status := "partial"
			if r.Complete {
				status = "graded"
			} else if len(r.Grades) == 0 {
				status = "ungraded"
			}
			rows = append(rows, m.studentRow(r)+"   "+status)
		}
	case questions:
		grades := make(map[int]grader.Grade)
		for _, g := range m.records[m.studentIndex].Grades {
			grades[g.Index] = g
		}
		for i, q := range m.hw.Questions {
			score := "ungraded"
			if g, ok := grades[i]; ok {
				score = fmt.Sprintf("%g/%g", g.Score, q.TotalPoints)
			}
			rows = append(rows, fmt.Sprintf("Q%d  %s   ·   %s", i+1, q.Title, score))
		}
		if r := m.records[m.studentIndex]; r.Feedback != "" || r.MemberEvidence != "" {
			rows = append(rows, "Overall feedback")
		}
	case scope:
		graded := 0
		for _, r := range m.records {
			if r.Complete {
				graded++
			}
		}
		return []string{fmt.Sprintf("Graded students (%d)", graded), fmt.Sprintf("All students (%d)", len(m.class.ExportRows(m.records, false)))}
	case format:
		return []string{"CSV (.csv)", "Excel (.xlsx)"}
	case preview:
		if m.cohort.exporting {
			return reportRows(m.cohort.report)
		}
		for _, r := range m.exportRows() {
			rows = append(rows, m.studentRow(r))
		}
	case usage:
		for _, r := range m.records {
			if r.HasUsage {
				u := r.Usage
				rows = append(rows, fmt.Sprintf("%s  ·  %s    %d in / %d out", studentLabel(r.Student), u.Model, u.InputTokens, u.OutputTokens))
			}
		}
	case cohortYear, cohortTerm, cohortClass, cohortGrades, studentDirectory, studentHistory:
		return m.dataItems()
	case exportChatSaved:
		for _, saved := range m.chat.saved {
			rows = append(rows, saved.Name)
		}
	}
	return rows
}

func (m *model) list(empty string) string {
	rows := m.items()
	if len(rows) == 0 {
		return muted.Render(empty)
	}
	return listRows(rows, m.cursor, m.listHeight(), m.contentWidth())
}

func listRows(rows []string, cursor, h, width int) string {
	start := max(0, cursor-h+1)
	var lines []string
	for i := start; i < min(len(rows), start+h); i++ {
		item := strings.ReplaceAll(clean(rows[i]), "\n", " ")
		item = ansi.Truncate(item, max(4, width-4), "…")
		if i == cursor {
			pad := max(0, width-2-ansi.StringWidth(item)-2)
			lines = append(lines, heading.Render("▌")+rowCursor.Render(" "+item+strings.Repeat(" ", pad)+" "))
		} else {
			lines = append(lines, "  "+styleRow(item))
		}
	}
	if len(rows) > h {
		end := min(start+h, len(rows))
		lines = append(lines, "", "  "+scrollbar(start, end, len(rows), width)+muted.Render(fmt.Sprintf("%d–%d of %d", start+1, end, len(rows))))
	}
	return strings.Join(lines, "\n")
}

func (m *model) detailLines() []string {
	if m.page == review {
		return m.reviewLines()
	}
	var content strings.Builder
	switch m.page {
	case specView:
		fmt.Fprintf(&content, "Homework ID   %s\nTotal points  %g\n", m.hw.ID, m.hw.TotalPoints)
		if m.hw.CourseNumber != "" {
			fmt.Fprintf(&content, "Class   %s\n", homeworkOffering(m.hw))
		}
		if m.hw.GroupWork {
			content.WriteString("Group work    On\n")
		}
		fmt.Fprintf(&content, "\n%s\n", m.hw.Description)
		writeRubricQuestions(&content, m.hw.Questions, "Q")
	case usageDetail:
		r := m.records[m.studentIndex]
		u := r.Usage
		if r.GroupFile != "" {
			fmt.Fprintf(&content, "Shared submission   %s\n", r.GroupFile)
		}
		fmt.Fprintf(&content, "%s\n\nModel            %s\nInput tokens     %d\nOutput tokens    %d\nCache reads      %d\nCache writes     %d", r.Student.DisplayID(), u.Model, u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheCreationTokens)
		if u.TotalCostUSD > 0 {
			fmt.Fprintf(&content, "\nRecorded cost    $%.4f", u.TotalCostUSD)
		}
	case overallFeedback:
		r := m.records[m.studentIndex]
		if r.GroupFile != "" {
			fmt.Fprintf(&content, "Shared submission   %s\nMembership   %s\n\n", r.GroupFile, r.MemberEvidence)
		}
		content.WriteString(r.Feedback)
	case detail:
		q := m.hw.Questions[m.questionIndex]
		for _, g := range m.records[m.studentIndex].Grades {
			if g.Index == m.questionIndex {
				width := m.contentWidth()
				lines := []string{m.questionHeader(g, q, width)}
				if g.Score < q.TotalPoints {
					lines = append(lines, deductionLines(g, q.TotalPoints, width)...)
				} else if g.Feedback != "" {
					lines = append(lines, wrapLines(g.Feedback, width)...)
				}
				if q.Description != "" {
					lines = append(lines, "", section("Rubric", width))
					lines = append(lines, wrapLines(q.Description, width)...)
				}
				return lines
			}
		}
		fmt.Fprintf(&content, "Ungraded\n\n%s", q.Description)
	}
	return strings.Split(strings.TrimSpace(ansi.Hardwrap(clean(content.String()), m.contentWidth(), true)), "\n")
}

func writeRubricQuestions(out *strings.Builder, questions []grader.Question, prefix string) {
	for i, q := range questions {
		number := fmt.Sprintf("%s%d", prefix, i+1)
		fmt.Fprintf(out, "\n%s  %s   ·   %g points\n", number, q.Title, q.TotalPoints)
		if q.Description != "" {
			fmt.Fprintln(out, q.Description)
		}
		for j, option := range q.Options {
			fmt.Fprintf(out, "  %d. %s\n", j+1, option)
		}
		if q.Answer != "" {
			fmt.Fprintf(out, "Answer key   %s\n", q.Answer)
		}
		writeRubricQuestions(out, q.Questions, number+".")
	}
}

func (m *model) details() string {
	lines := m.detailLines()
	start := min(m.scroll, max(0, len(lines)-m.detailHeight()))
	end := min(len(lines), start+m.detailHeight())
	body := strings.Join(lines[start:end], "\n")
	if len(lines) > m.detailHeight() {
		body += "\n\n" + scrollbar(start, end, len(lines), m.contentWidth()) + muted.Render(fmt.Sprintf("%d–%d of %d lines", start+1, end, len(lines)))
	}
	return body
}

// detailHeight leaves room for the browser-review note on the review screen.
func (m *model) detailHeight() int {
	if m.page == review && m.viewer.note != "" {
		return max(1, m.listHeight()-2)
	}
	return m.listHeight()
}

func (m *model) dialogWidth() int { return max(8, min(74, m.width-8)) }

func (m *model) dialog(title, body, help string) string {
	return m.dialogStyled(title, clean(body), help, accentColor)
}

func (m *model) dialogStyled(title, body, help string, border lipgloss.TerminalColor) string {
	inner := m.dialogWidth() - 2
	style := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).Padding(0, 1).Width(m.dialogWidth())
	titleStyle := heading
	if border == dangerColor {
		titleStyle = danger
	}
	content := titleStyle.Render(ansi.Truncate(clean(title), inner, "…")) + "\n" + rule(inner)
	if strings.TrimSpace(body) != "" {
		content += "\n\n" + body
	}
	if help != "" {
		content += "\n\n" + styleHelp(help, inner)
	}
	return lipgloss.Place(max(10, m.width-2), max(5, m.height-2), lipgloss.Center, lipgloss.Center, style.Render(content))
}

// confirm renders a destructive confirmation dialog with a red accent.
func (m *model) confirm(title, body, help string) string {
	return m.dialogStyled(title, clean(body), help, dangerColor)
}

// frame lays out a full screen: header bar, body, and a footer pinned to the bottom.
func (m *model) frame(title, body, help string) string {
	width := m.contentWidth()
	brand := badge.Render("✎ Grader")
	crumb := ansi.Truncate(styleTitle(clean(title)), max(4, width-lipgloss.Width(brand)-2), "…")
	header := "  " + brand + "  " + crumb + "\n  " + rule(width)
	content := lipgloss.NewStyle().PaddingLeft(2).Render(body)
	footer := "  " + rule(width) + "\n" + lipgloss.NewStyle().PaddingLeft(2).Render(styleHelp(help, width))
	view := "\n" + header + "\n\n" + content + "\n"
	if gap := m.height - lipgloss.Height(view) - lipgloss.Height(footer) - 1; m.height > 0 && gap > 0 {
		view += strings.Repeat("\n", gap)
	}
	return view + "\n" + footer
}

func (m *model) View() string {
	if m.busy != "" {
		switch m.busy {
		case gradingLabel, cancelGradingLabel:
			return m.gradingView()
		case namingLabel:
			return m.loadingView(m.busy, "Esc enter a name manually")
		case exportPlanningLabel:
			return m.loadingView(m.busy, "Esc cancel")
		default:
			return m.loadingView(m.busy, "")
		}
	}
	if m.message != "" {
		return m.messageView()
	}
	title, body, help := "", "", "↑/↓ select   Enter open   Esc back"
	switch m.page {
	case home:
		title = "Simple Grader"
		if m.course.enabled {
			title = "Legacy workspace"
		}
		body = m.list("")
		help = "↑/↓ select   Enter open   Q quit"
	case classHome, classHomework, classHomeworkActions, classHomeworkImport:
		title, body, help = m.courseView()
	case mcpSettings:
		title, body, help = m.mcpView()
	case mcpPort:
		return m.dialog("MCP port", m.field.View(), "Enter save port   Esc cancel")
	case models:
		title = "Grade · Choose model"
		body = m.list("")
	case specPicker:
		title = m.mode + " · Choose homework spec"
		body = muted.Render(m.wrap(m.catalog.workspace)) + "\n\n"
		if len(m.catalog.specs) == 0 {
			body += "No homework specs in this folder.\n\n"
		}
		body += m.list("")
		if m.mode == "Homework specs" {
			help += "   O open a file"
		}
	case specPath:
		title = m.mode + " · Homework file"
		body = m.pathView()
		help = "Enter load   " + pathHelp + "   Ctrl+N create"
	case specView:
		title = "Homework spec · " + m.hw.Title
		body = muted.Render(m.wrap(m.specLocation())) + "\n\n" + m.details()
		help = "E edit   ↑/↓ scroll   Esc back"
		if m.mode == "Grade" {
			help = "Enter continue   " + help
		}
	case specEdit:
		title = "Edit homework spec"
		if m.rubric.creating {
			title = "New homework spec"
		}
		body = muted.Render(m.wrap(m.specLocation())) + "\n\n" + m.list("")
		help = "↑/↓ select   Enter edit   Ctrl+S save spec   Esc close"
	case specQuestions:
		title = "Questions · " + m.rubric.hw.Title
		if len(m.rubric.path) > 0 {
			title = "Subquestions · " + m.rubric.number()
		}
		body = m.list("")
		help = "Enter edit   [/] move question   Ctrl+S save spec   Esc back"
	case specQuestion:
		title = "Edit " + m.rubric.number()
		body = m.list("")
		help = "↑/↓ select   Enter edit   Ctrl+S save spec   Esc questions"
	case specOptions:
		title = "Options · " + m.rubric.number()
		body = m.list("")
		help = "Enter edit   D delete option   Ctrl+S save spec   Esc back"
	case specValue, specParagraph:
		title = m.rubric.field
		if len(m.rubric.path) > 0 {
			title += " · " + m.rubric.number()
		}
		if m.page == specParagraph {
			body, help = m.editor.View(), "Ctrl+S apply   Enter new line   Esc cancel"
		} else {
			body, help = m.field.View(), "Enter apply   Esc cancel"
		}
	case specDelete:
		item := m.rubric.question().Title
		if m.rubric.from == specOptions {
			item = m.rubric.question().Options[m.rubric.option]
		}
		return m.confirm("Remove from rubric?", item, "Y remove   N keep")
	case specDiscard:
		return m.confirm("Discard rubric edits?", m.rubric.hw.Title, "Y discard   N keep editing")
	case specConflict:
		width := m.dialogWidth() - 2
		message := fmt.Sprintf("Q%d has saved grading data. Choose where to save the revised rubric.", m.rubric.conflictQuestion)
		body := strings.Join(wrapLines(message, width), "\n") + "\n\n" + listRows(m.items(), m.cursor, 2, width)
		return m.dialogStyled("Save revised homework", body, "↑/↓ select   Enter continue   Esc keep editing", accentColor)
	case specCopy:
		message := "Enter a new homework ID. The original homework keeps its grades."
		body := strings.Join(wrapLines(message, m.dialogWidth()-2), "\n") + "\n\n" + m.field.View()
		return m.dialogStyled("Save revised homework as new", body, "Enter save   Esc back", accentColor)
	case specReplace:
		message := fmt.Sprintf("Replace %s and keep its homework ID? Grades and feedback for changed, moved, or removed questions will be cleared, along with affected students' overall feedback. Unchanged questions keep their grades. Editing only a question's answer key also keeps its grades.", m.spec.Homework.ID)
		if m.spec.Homework.GroupWork != m.rubric.hw.GroupWork {
			message = fmt.Sprintf("Replace %s and keep its homework ID? Changing the grading mode clears all grades, feedback, usage, and saved group memberships for this homework.", m.spec.Homework.ID)
		}
		return m.confirm("Replace existing homework?", strings.Join(wrapLines(message, m.dialogWidth()-2), "\n"), "Y replace   N or Esc back")
	case groupReferencePath:
		title = "Grade · Group membership reference"
		body = m.wrap("Leave blank to use the hand-in, or supply a team list or contribution log.") + "\n\n" + m.pathView()
		help = "Enter continue   " + pathHelp
	case folderPath:
		title = "Grade · Submissions"
		body = clean(m.hw.Title)
		if m.chosenClass.ID != 0 {
			body += "   ·   " + clean(m.chosenClass.Name)
		}
		body += "\n\n" + m.pathView()
		help = "Folder, file, or glob   Enter load   " + pathHelp
	case ready:
		title = "Grade · " + m.studentHeading()
		body = "Ready to grade."
		if m.alreadyGraded() {
			body = "This submission already has grades. Grade it again?"
		}
		if files := m.queue[m.current].Files(); len(files) > 1 {
			body += fmt.Sprintf("\n\n%d uploads will be graded together\n", len(files)) + m.list("")
		}
		help = "←/→ prev/next   Y grade   N skip   O open in browser   " + m.autoHelp() + "   Esc back"
		if m.viewer.note != "" {
			body += "\n\n" + muted.Render(m.viewer.note)
		}
		if m.hw.GroupWork {
			help += "   G group reference"
		}
	case review:
		title = "Saved · " + m.studentHeading()
		body = m.details()
		help = "←/→ prev/next   Enter next   ↑/↓ scroll   O open in browser   " + m.autoHelp() + "   Esc back"
		if m.viewer.note != "" {
			body = success.Render("● ") + muted.Render(m.viewer.note) + "\n\n" + body
		}
	case finished:
		title = "Grading complete"
		if m.hw.GroupWork {
			body = fmt.Sprintf("%d shared submissions graded   ·   %d skipped", m.saved, m.skipped)
		} else {
			unit := "students"
			if len(m.queue) == 1 {
				unit = "student"
			}
			body = fmt.Sprintf("%d %s   ·   %d graded   ·   %d skipped", len(m.queue), unit, m.saved, m.skipped)
		}
		help = "Enter return to menu"
		if m.course.grading {
			help = "Enter return to homework"
		}
		help += "   O open in browser"
		if m.viewer.note != "" {
			body += "\n\n" + muted.Render(m.viewer.note)
		}
	case homeworks:
		title = m.mode + " · Choose homework"
		body = m.list("No homework records.")
		if m.canManageHomework() {
			help += "   R rename   D delete"
		}
		switch m.mode {
		case "View":
			help += "   C class grades   S student history"
		case "Export":
			help += "   C class export   A export chat"
		}
	case renameHomework:
		title = "Rename homework"
		body = m.wrap("Homework ID   "+m.hw.ID) + "\n\n" + m.field.View()
		help = "Enter save name   Esc cancel"
	case confirmHomeworkDelete:
		body = fmt.Sprintf("%s\nHomework ID   %s\n\nHide this homework from the gradebook? Its grades will be kept in the database.", m.hw.GradebookTitle(), m.hw.ID)
		return m.confirm("Delete homework record?", body, "Y delete   Enter/N/Esc cancel")
	case students:
		title = "Grades · " + m.hw.GradebookTitle()
		body = m.list("No matching students.")
		if m.editingSearch {
			body += "\n\nSearch " + m.field.View()
			help = "Type to filter   Enter finish   Esc close search"
		} else {
			help += "   / search   S homework spec"
			if !m.hw.GroupWork && len(m.records) > 0 {
				help += "   F files"
			}
			if m.hw.CourseNumber == "" {
				help += "   C class roster"
			}
			if m.search != "" {
				body += "\n\nSearch  " + clean(m.search)
			}
		}
	case savedSubmissionPath:
		title = "Choose submission files · " + m.hw.GradebookTitle()
		body = m.wrap("Enter a directory, file, or glob for this homework.") + "\n\n" + m.pathView()
		help = "Enter open WebUI   " + pathHelp
	case questions:
		r := m.records[m.studentIndex]
		title = studentLabel(r.Student)
		raw, possible, final := totals(m.hw, r.Grades)
		body = fmt.Sprintf("Score %g/%g   ·   Final %.1f/%g\n\n", raw, possible, final, m.hw.TotalPoints) + m.list("No questions.")
		if r.GroupFile != "" {
			body = m.wrap("Shared submission   "+r.GroupFile) + "\n" + body
		}
	case overallFeedback:
		title = "Overall feedback · " + m.records[m.studentIndex].Student.Name
		body = m.details()
		help = "↑/↓ scroll   Esc back"
	case detail:
		title = fmt.Sprintf("Q%d · %s", m.questionIndex+1, m.hw.Questions[m.questionIndex].Title)
		body = m.details()
		help = "↑/↓ scroll   Esc back"
		if !m.history.openedGrade {
			help = "E edit score   " + help
		}
	case editScore:
		title = fmt.Sprintf("Edit Q%d score", m.questionIndex+1)
		body = fmt.Sprintf("Current %g/%g\n\n%s", m.grade().Score, m.hw.Questions[m.questionIndex].TotalPoints, m.field.View())
		help = "Enter review change   Esc back"
	case confirmScore:
		return m.dialog("Confirm score change", fmt.Sprintf("%s · Q%d\nChange %g to %g?", m.records[m.studentIndex].Student.Name, m.questionIndex+1, m.grade().Score, m.draft.Score), "Y save   N edit   Esc back")
	case scope:
		title = "Export · Choose students"
		body = clean(m.hw.GradebookTitle())
		if m.class.ID != 0 {
			body += "   ·   " + clean(m.class.Name)
		}
		body += "\n\n" + m.list("")
		if m.hw.CourseNumber == "" {
			help += "   C class roster"
		}
	case classes:
		title = "Classes"
		if m.classBack == specEdit {
			title = "Choose class · " + m.rubric.hw.GradebookTitle()
		} else if m.classBack != home {
			title = "Choose class · " + m.hw.GradebookTitle()
		}
		body = m.list("")
	case rosterPath:
		title = "Import class · CSV file"
		body = m.wrap("Use Student ID, First Name, Last Name, and Email columns.") + "\n\n" + m.pathView()
		help = "Enter import   " + pathHelp
	case className:
		title = "Name the class"
		body = m.field.View()
		switch m.classManagement.action {
		case classManagementCreate:
			title = "New class · Name"
		case classManagementEdit:
			title = "Edit class · Name"
		default:
			body = fmt.Sprintf("%s   ·   %d students\n\n%s", clean(m.rosterFile), len(m.imported.Members), m.field.View())
		}
		help = "Enter continue   Esc back"
	case classNumber:
		title, body, help = "Class · Course number", m.field.View(), "Enter choose term   Esc back"
	case classTerm:
		title, body = "Class · Academic term", m.list("")
	case classYear:
		title = "Class · Academic year"
		body = m.wrap(string(m.classDraft.Term)+" · "+m.classDraft.CourseNumber) + "\n\n" + m.field.View()
		help = "Enter save roster   Esc back"
		switch m.classManagement.action {
		case classManagementCreate:
			help = "Enter choose roster   Esc back"
		case classManagementEdit:
			help = "Enter save class   Esc back"
		}
	case classCreateRoster:
		title, body = "New class · Roster", m.list("")
	case manageStudent:
		title, body = "Edit student", m.list("")
	case studentFirstName, studentLastName, studentEmail, studentID:
		labels := map[screen]string{studentFirstName: "First name", studentLastName: "Last name", studentEmail: "Email", studentID: "Student ID"}
		title, body, help = "Edit student · "+labels[m.page], m.field.View(), "Enter apply   Esc back"
	case confirmStudentDelete:
		return m.confirm("Delete student?", m.studentDeletionBody(), "Enter/N/Esc cancel   Y delete student")
	case classMembers:
		title = fmt.Sprintf("%s · %d students", m.chosenClass.Label(), m.chosenClass.Size)
		body = m.list("No students.")
		help = "↑/↓ scroll   Esc classes"
	case matchStudent:
		s := m.batch.unresolved[m.batch.step]
		title = fmt.Sprintf("Match student · %d of %d", m.batch.step+1, len(m.batch.unresolved))
		body = m.wrap(studentLabel(s)+"\nChoose the official name in "+m.chosenClass.Name+".") + "\n\n" + m.list("")
		help = "↑/↓ select   Enter use this name   Esc back"
	case format:
		title = "Export · Choose format"
		body = m.list("")
	case preview:
		title = "Export preview · " + m.exportTitle()
		body = m.list("No students in this scope.")
		help = "↑/↓ scroll   Enter choose location   Esc back"
	case destination:
		title = "Export · File path"
		body = m.pathView()
		help = "Enter export   " + pathHelp
	case confirmReplace:
		return m.confirm("Replace existing file?", m.field.Value(), "Y replace   N edit path   Esc back")
	case usage:
		title = "Usage · " + m.hw.GradebookTitle()
		var total grader.Usage
		for _, r := range m.records {
			u := r.Usage
			total.InputTokens += u.InputTokens
			total.OutputTokens += u.OutputTokens
			total.CacheReadTokens += u.CacheReadTokens
			total.CacheCreationTokens += u.CacheCreationTokens
			total.TotalCostUSD += u.TotalCostUSD
		}
		body = m.wrap("Total  "+usageSummary(total)) + "\n\n" + m.list("No usage has been recorded.")
		help = "↑/↓ select student   Enter usage details   Esc back"
	case usageDetail:
		title = "Usage · " + m.records[m.studentIndex].Student.Name
		body = m.details()
		help = "↑/↓ scroll   Esc back"
	case cohortYear, cohortTerm, cohortClass, cohortGrades, studentDirectory, studentHistory:
		title, body, help = m.dataView(help)
	case exportChat:
		title, body, help = m.exportChatView()
	case exportChatSave:
		title, body, help = "Save virtual export", m.field.View(), "Enter save   Esc back"
	case exportChatSaved:
		title, body = "Saved virtual exports", m.list("No saved exports.")
	}
	if m.canOpenSavedGradesViewer() {
		help = "O WebUI   " + help
		if m.viewer.note != "" {
			body = muted.Render(m.wrap(m.viewer.note)) + "\n\n" + body
		}
	}
	return m.frame(title, body, help)
}

func (m *model) studentHeading() string {
	sub := m.queue[m.current]
	if m.hw.GroupWork {
		return fmt.Sprintf("%s   %d/%d", filepath.Base(sub.Path), m.current+1, len(m.queue))
	}
	return fmt.Sprintf("%s (%s)   %d/%d", sub.Student.Name, sub.Student.ID, m.current+1, len(m.queue))
}

func (m *model) autoHelp() string {
	if m.auto {
		return "Shift+Tab pause auto"
	}
	return "Shift+Tab auto"
}
