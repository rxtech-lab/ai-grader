package tui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirily11/ai-grader/internal/grader"
)

var (
	heading  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("37"))
	selected = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("44"))
	muted    = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "240", Dark: "248"})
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

func (m *model) listHeight() int      { return max(1, m.height-10) }
func (m *model) contentWidth() int    { return max(8, m.width-4) }
func (m *model) wrap(s string) string { return ansi.Hardwrap(clean(s), m.contentWidth(), true) }

func (m *model) items() []string {
	var rows []string
	switch m.page {
	case home:
		return modes
	case models:
		rows = append(rows, "Use configured default")
		for _, model := range m.modelChoices {
			label := model.ID
			if model.Name != "" && model.Name != model.ID {
				label += "   ·   " + model.Name
			}
			rows = append(rows, label)
		}
	case homeworks:
		for _, h := range m.assignments {
			rows = append(rows, fmt.Sprintf("%s   ·   %s", h.Title, h.ID))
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
		if m.records[m.studentIndex].Feedback != "" {
			rows = append(rows, "Overall feedback")
		}
	case scope:
		graded := 0
		for _, r := range m.records {
			if r.Complete {
				graded++
			}
		}
		return []string{fmt.Sprintf("Graded students (%d)", graded), fmt.Sprintf("All students (%d)", len(m.records))}
	case format:
		return []string{"CSV (.csv)", "Excel (.xlsx)"}
	case preview:
		for _, r := range m.exportRows() {
			rows = append(rows, m.studentRow(r))
		}
	case usage:
		for _, r := range m.records {
			if r.HasUsage {
				u := r.Usage
				rows = append(rows, fmt.Sprintf("%s  ·  %s  ·  %s    %d in / %d out", r.Student.Name, r.Student.ID, u.Model, u.InputTokens, u.OutputTokens))
			}
		}
	}
	return rows
}

func (m *model) list(empty string) string {
	rows := m.items()
	if len(rows) == 0 {
		return muted.Render(empty)
	}
	h := m.listHeight()
	start := max(0, m.cursor-h+1)
	var lines []string
	for i := start; i < min(len(rows), start+h); i++ {
		item := strings.ReplaceAll(clean(rows[i]), "\n", " ")
		item = ansi.Truncate(item, max(4, m.contentWidth()-3), "…")
		if i == m.cursor {
			lines = append(lines, selected.Render("› "+item))
		} else {
			lines = append(lines, "  "+item)
		}
	}
	if len(rows) > h {
		lines = append(lines, muted.Render(fmt.Sprintf("%d–%d of %d", start+1, min(start+h, len(rows)), len(rows))))
	}
	return strings.Join(lines, "\n")
}

func (m *model) detailLines() []string {
	var content strings.Builder
	switch m.page {
	case usageDetail:
		r := m.records[m.studentIndex]
		u := r.Usage
		fmt.Fprintf(&content, "%s\n\nModel            %s\nInput tokens     %d\nOutput tokens    %d\nCache reads      %d\nCache writes     %d", r.Student.ID, u.Model, u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheCreationTokens)
		if u.TotalCostUSD > 0 {
			fmt.Fprintf(&content, "\nRecorded cost    $%.4f", u.TotalCostUSD)
		}
	case overallFeedback:
		content.WriteString(m.records[m.studentIndex].Feedback)
	case detail:
		q := m.hw.Questions[m.questionIndex]
		g := m.grade()
		fmt.Fprintf(&content, "%s\n\n", q.Description)
		status := "Ungraded"
		for _, grade := range m.records[m.studentIndex].Grades {
			if grade.Index == m.questionIndex {
				status = fmt.Sprintf("Score %g/%g", g.Score, q.TotalPoints)
				break
			}
		}
		fmt.Fprintln(&content, status)
		if g.Feedback != "" {
			fmt.Fprintf(&content, "\n%s\n", g.Feedback)
		}
	case review:
		result := m.result
		_, _, final := totals(m.hw, result.Grades)
		fmt.Fprintf(&content, "Final score %.1f/%g\n", final, m.hw.TotalPoints)
		if result.Usage.Model != "" {
			fmt.Fprintf(&content, "%s  ·  %s\n", result.Usage.Model, usageSummary(result.Usage))
		}
		if result.Feedback != "" {
			fmt.Fprintf(&content, "\n%s\n", result.Feedback)
		}
		for _, g := range result.Grades {
			q := m.hw.Questions[g.Index]
			fmt.Fprintf(&content, "\nQ%d  %s   %g/%g\n%s\n", g.Index+1, q.Title, g.Score, q.TotalPoints, g.Feedback)
		}
	}
	width := m.contentWidth()
	if m.page == review {
		width = m.dialogWidth() - 2
	}
	return strings.Split(strings.TrimSpace(ansi.Hardwrap(clean(content.String()), width, true)), "\n")
}

func (m *model) details() string {
	lines := m.detailLines()
	start := min(m.scroll, max(0, len(lines)-m.listHeight()))
	end := min(len(lines), start+m.listHeight())
	body := strings.Join(lines[start:end], "\n")
	if len(lines) > m.listHeight() {
		body += muted.Render(fmt.Sprintf("\n%d–%d of %d lines", start+1, end, len(lines)))
	}
	return body
}

func (m *model) dialogWidth() int { return max(8, min(74, m.width-8)) }

func (m *model) dialog(title, body, help string) string {
	style := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("37")).Padding(0, 1).Width(m.dialogWidth())
	content := heading.Render(ansi.Truncate(clean(title), m.dialogWidth()-2, "…")) + "\n\n" + clean(body)
	if help != "" {
		content += "\n\n" + muted.Render(help)
	}
	return lipgloss.Place(max(10, m.width-2), max(5, m.height-2), lipgloss.Center, lipgloss.Center, style.Render(content))
}

func (m *model) View() string {
	if m.busy != "" {
		body, help := "", ""
		if m.busy == gradingLabel {
			body = m.studentHeading()
			if m.progress != "" {
				body += "\n\n" + ansi.Truncate(strings.ReplaceAll(clean(m.progress), "\n", " "), min(68, m.contentWidth()), "…")
			}
			help = m.autoHelp() + "   Esc cancel"
		}
		return m.dialog(m.busy, body, help)
	}
	if m.message != "" {
		return m.dialog("Grader", m.message, "Press any key to continue")
	}
	title, body, help := "", "", "↑/↓ select   Enter open   Esc back"
	switch m.page {
	case home:
		title = "Simple Grader"
		body = m.list("")
		help = "↑/↓ select   Enter open   Q quit"
	case models:
		title = "Grade · Choose model"
		body = m.list("")
	case specPath:
		title = "Grade · Homework file"
		body = m.field.View()
		help = "Enter load   Tab complete path   Esc back"
	case folderPath:
		title = "Grade · Submissions"
		body = clean(m.hw.Title) + "\n\n" + m.field.View()
		help = "Folder, file, or glob   Enter load   Tab complete path   Esc back"
	case ready:
		title = "Grade · " + m.studentHeading()
		body = "Ready to grade."
		if m.alreadyGraded() {
			body = "This submission already has grades. Grade it again?"
		}
		help = "Y grade   N skip   " + m.autoHelp() + "   Esc back"
	case review:
		title = "Saved · " + m.studentHeading()
		return m.dialog(title, m.details(), "Enter next   ↑/↓ scroll   "+m.autoHelp()+"   Esc back")
	case finished:
		title = "Grading complete"
		body = fmt.Sprintf("%d graded   ·   %d skipped", m.saved, m.skipped)
		help = "Enter return to menu"
	case homeworks:
		title = m.mode + " · Choose homework"
		body = m.list("No homework has been saved yet.")
	case students:
		title = "Grades · " + m.hw.Title
		body = m.list("No matching students.")
		if m.editingSearch {
			body += "\n\nSearch " + m.field.View()
			help = "Type to filter   Enter finish   Esc close search"
		} else {
			help += "   / search"
			if m.search != "" {
				body += "\n\nSearch  " + clean(m.search)
			}
		}
	case questions:
		r := m.records[m.studentIndex]
		title = r.Student.Name + " · " + r.Student.ID
		raw, possible, final := totals(m.hw, r.Grades)
		body = fmt.Sprintf("Score %g/%g   ·   Final %.1f/%g\n\n", raw, possible, final, m.hw.TotalPoints) + m.list("No questions.")
	case overallFeedback:
		title = "Overall feedback · " + m.records[m.studentIndex].Student.Name
		body = m.details()
		help = "↑/↓ scroll   Esc back"
	case detail:
		title = fmt.Sprintf("Q%d · %s", m.questionIndex+1, m.hw.Questions[m.questionIndex].Title)
		body = m.details()
		help = "E edit score   ↑/↓ scroll   Esc back"
	case editScore:
		title = fmt.Sprintf("Edit Q%d score", m.questionIndex+1)
		body = fmt.Sprintf("Current %g/%g\n\n%s", m.grade().Score, m.hw.Questions[m.questionIndex].TotalPoints, m.field.View())
		help = "Enter review change   Esc back"
	case confirmScore:
		return m.dialog("Confirm score change", fmt.Sprintf("%s · Q%d\nChange %g to %g?", m.records[m.studentIndex].Student.Name, m.questionIndex+1, m.grade().Score, m.draft.Score), "Y save   N edit   Esc back")
	case scope:
		title = "Export · Choose students"
		body = clean(m.hw.Title) + "\n\n" + m.list("")
	case format:
		title = "Export · Choose format"
		body = m.list("")
	case preview:
		title = "Export preview · " + m.hw.Title
		body = m.list("No students in this scope.")
		help = "↑/↓ scroll   Enter choose location   Esc back"
	case destination:
		title = "Export · File path"
		body = m.field.View()
		help = "Enter export   Tab complete path   Esc back"
	case confirmReplace:
		return m.dialog("Replace existing file?", m.field.Value(), "Y replace   N edit path   Esc back")
	case usage:
		title = "Usage · " + m.hw.Title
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
	}
	return "\n  " + heading.Render(ansi.Truncate(clean(title), m.contentWidth(), "…")) + "\n\n" + lipgloss.NewStyle().PaddingLeft(2).Render(body) + "\n\n  " + muted.Render(m.wrap(help)) + "\n"
}

func (m *model) studentHeading() string {
	sub := m.queue[m.current]
	return fmt.Sprintf("%s (%s)   %d/%d", sub.Student.Name, sub.Student.ID, m.current+1, len(m.queue))
}

func (m *model) autoHelp() string {
	if m.auto {
		return "Shift+Tab pause auto"
	}
	return "Shift+Tab auto"
}
