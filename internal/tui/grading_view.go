package tui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/grader"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const boardWidth = 42 // Question scoreboard column in the side-by-side layout.

var (
	reasoningStyle = lipgloss.NewStyle().Italic(true).Foreground(subtleColor)
	sectionStyle   = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
)

func (m *model) spinner() string {
	return heading.Render(spinnerFrames[m.spinFrame%len(spinnerFrames)])
}

// bodyHeight is the number of rows frame leaves for content above the footer.
func (m *model) bodyHeight(help string) int {
	return max(4, m.height-6-lipgloss.Height(styleHelp(help, m.contentWidth())))
}

// section renders an uppercase label followed by a rule across the width.
func section(label string, width int) string {
	title := sectionStyle.Render(strings.ToUpper(label))
	return title + " " + rule(max(1, width-lipgloss.Width(title)-1))
}

// scoreStyle colors a score by the share of points earned.
func scoreStyle(score, total float64) lipgloss.Style {
	if total <= 0 || score/total >= 0.85 {
		return success
	}
	if score/total >= 0.6 {
		return warning
	}
	return lipgloss.NewStyle().Foreground(dangerColor)
}

// meter draws a filled bar for score/total.
func meter(score, total float64, width int) string {
	if width <= 0 {
		return ""
	}
	filled := width
	if total > 0 {
		filled = int(score/total*float64(width) + 0.5)
	}
	filled = max(0, min(width, filled))
	return scoreStyle(score, total).Render(strings.Repeat("█", filled)) + faint.Render(strings.Repeat("░", width-filled))
}

// progressBar shows how far through the queue grading has reached.
func progressBar(done, total, width int) string {
	filled := max(0, min(width, done*width/max(1, total)))
	return heading.Render(strings.Repeat("━", filled)) + faint.Render(strings.Repeat("━", width-filled))
}

// gradingLayout sizes the live log for the current terminal. Wide terminals
// place the question scoreboard beside the log; narrow ones stack it above.
func (m *model) gradingLayout(help string) (logWidth, logHeight int, side bool) {
	width, body := m.contentWidth(), m.bodyHeight(help)
	status := 2 // Status bar and a blank line.
	if m.viewer.note != "" {
		status += lipgloss.Height(m.wrap(m.viewer.note))
	}
	if width >= 100 {
		return width - boardWidth - 3, max(1, body-status-1), true
	}
	board := m.boardRows(body) + 2 // Heading, rows, blank line.
	return width, max(1, body-status-board-1), false
}

// boardRows limits the stacked scoreboard so the live log keeps most of the screen.
func (m *model) boardRows(body int) int {
	return min(len(m.hw.Questions), max(2, body/3))
}

func (m *model) gradingView() string {
	help := m.gradingHelp()
	logWidth, logHeight, side := m.gradingLayout(help)
	lines, height, top := m.gradingWindow(help)
	visible := lines[top:min(top+height, len(lines))]
	visible = append(visible, make([]string, max(0, logHeight-len(visible)))...)

	live := m.spinner() + " " + heading.Render("Live output")
	if m.busy == cancelGradingLabel {
		live = m.spinner() + " " + warning.Render("Canceling…")
	}
	if !m.followGrading {
		live += muted.Render("   paused · End to follow")
	}
	logPanel := append([]string{live}, visible...)

	body := m.gradingStatus() + "\n"
	if m.viewer.note != "" {
		body += muted.Render(m.wrap(m.viewer.note)) + "\n"
	}
	body += "\n"
	switch {
	case side:
		left := lipgloss.NewStyle().Width(logWidth).Render(strings.Join(logPanel, "\n"))
		board := m.scoreboard(boardWidth, logHeight+1)
		divider := strings.TrimSuffix(strings.Repeat(faint.Render("│")+"\n", logHeight+1), "\n")
		body += lipgloss.JoinHorizontal(lipgloss.Top, left, " ", divider, " ", board)
	default:
		body += m.scoreboard(m.contentWidth(), m.boardRows(m.bodyHeight(help))+1) + "\n\n" + strings.Join(logPanel, "\n")
	}
	title := "Grading · " + m.queueStudent()
	return m.frame(title, body, help)
}

// queueStudent names the current hand-in without the queue counter.
func (m *model) queueStudent() string {
	sub := m.queue[m.current]
	if m.hw.GroupWork {
		return filepath.Base(sub.Path)
	}
	if sub.Student.ID == "" {
		return sub.Student.Name
	}
	return fmt.Sprintf("%s (%s)", sub.Student.Name, sub.Student.ID)
}

// gradingStatus summarizes queue position, elapsed time, and mode.
func (m *model) gradingStatus() string {
	n := len(m.queue)
	parts := []string{
		muted.Render("Submission ") + heading.Render(fmt.Sprintf("%d", m.current+1)) + muted.Render(fmt.Sprintf(" of %d", n)),
		progressBar(m.current, max(1, n), 16),
	}
	if !m.gradingStarted.IsZero() {
		elapsed := time.Since(m.gradingStarted).Round(time.Second)
		parts = append(parts, muted.Render(fmt.Sprintf("%d:%02d elapsed", int(elapsed.Minutes()), int(elapsed.Seconds())%60)))
	}
	if m.modelID != "" {
		parts = append(parts, muted.Render(clean(m.modelID)))
	}
	if m.auto {
		parts = append(parts, badge.Render("AUTO"))
	}
	return ansi.Truncate(strings.Join(parts, "   "), m.contentWidth(), "…")
}

// scoreboard lists each rubric question with the grade the agent recorded so far.
func (m *model) scoreboard(width, rows int) string {
	var earned, possible float64
	done := 0
	for i, q := range m.hw.Questions {
		possible += q.TotalPoints
		if g, ok := m.liveGrades[i]; ok {
			earned += g.Score
			done++
		}
	}
	head := sectionStyle.Render("QUESTIONS") + muted.Render(fmt.Sprintf("  %d/%d graded · %g/%g pts", done, len(m.hw.Questions), earned, possible))
	lines := []string{ansi.Truncate(head, width, "…")}
	total := len(m.hw.Questions)
	first, count := 0, total
	if rows-1 < total {
		count = max(0, rows-2)
		if count > 0 && m.liveQuestion != nil {
			first = max(0, min(*m.liveQuestion-count+1, total-count))
		}
	}
	for i := first; i < first+count; i++ {
		lines = append(lines, m.boardRow(i, m.hw.Questions[i], width))
	}
	if first > 0 {
		lines = append(lines, muted.Render(fmt.Sprintf("  Q%d–Q%d of %d", first+1, first+count, total)))
	} else if hidden := total - count; hidden > 0 && rows > 1 {
		lines = append(lines, muted.Render(fmt.Sprintf("  … %d more", hidden)))
	}
	return strings.Join(lines, "\n")
}

func (m *model) boardRow(i int, q grader.Question, width int) string {
	icon, score := faint.Render("○"), faint.Render(fmt.Sprintf("—/%g", q.TotalPoints))
	if g, ok := m.liveGrades[i]; ok {
		style := scoreStyle(g.Score, q.TotalPoints)
		icon, score = style.Render("●"), style.Bold(true).Render(fmt.Sprintf("%g/%g", g.Score, q.TotalPoints))
	} else if m.liveQuestion != nil && i == *m.liveQuestion {
		icon, score = heading.Render("◉"), heading.Render("Grading")
	}
	label := fmt.Sprintf("Q%d", i+1)
	room := max(1, width-4-len(label)-lipgloss.Width(score)-1)
	title := ansi.Truncate(strings.ReplaceAll(clean(q.Title), "\n", " "), room, "…")
	pad := max(1, room-ansi.StringWidth(title)+1)
	return icon + " " + rowText.Bold(true).Render(label) + " " + rowText.Render(title) + strings.Repeat(" ", pad) + score
}

// gradingLines renders the live log: status steps, streamed reasoning and
// commentary, and grades as the agent records them.
func (m *model) gradingLines(width int) []string {
	lastStatus := -1
	for i, e := range m.gradingLog {
		if e.kind == 0 {
			lastStatus = i
		}
	}
	var lines []string
	for i, e := range m.gradingLog {
		if i > 0 {
			prev := m.gradingLog[i-1]
			if prev.kind != e.kind || (e.kind != 0 && e.kind != agent.EventGrade && prev.itemID != e.itemID) {
				lines = append(lines, "")
			}
		}
		switch e.kind {
		case 0:
			icon := success.Render("✓")
			if i == lastStatus && m.busy == gradingLabel && i == len(m.gradingLog)-1 {
				icon = m.spinner()
			}
			lines = append(lines, indent(icon+" ", "  ", wrapLines(e.text, width-2), rowText)...)
		case agent.EventReasoning:
			for _, line := range indent(faint.Render("│ "), faint.Render("│ "), wrapLines(e.text, width-2), reasoningStyle) {
				lines = append(lines, emphasize(line))
			}
		case agent.EventQuestion:
			lines = append(lines, indent("› ", "  ", wrapLines(e.text, width-2), heading)...)
		case agent.EventMessage:
			lines = append(lines, indent("  ", "  ", wrapLines(e.text, width-2), rowText)...)
		case agent.EventAnnotation:
			lines = append(lines, indent("✎ ", "  ", wrapLines(e.text, width-2), rowText)...)
		case agent.EventGrade:
			index, _ := strconv.Atoi(e.text)
			if index < 0 || index >= len(m.hw.Questions) {
				continue
			}
			q, g := m.hw.Questions[index], m.liveGrades[index]
			style := scoreStyle(g.Score, q.TotalPoints)
			text := fmt.Sprintf("Recorded Q%d %s · %g/%g", index+1, strings.ReplaceAll(clean(q.Title), "\n", " "), g.Score, q.TotalPoints)
			lines = append(lines, indent(style.Render("◆ "), "  ", wrapLines(text, width-2), style)...)
			if g.Score < q.TotalPoints {
				lines = append(lines, deductionLines(g, q.TotalPoints, width)...)
			}
		}
	}
	if n := len(m.gradingLog); n > 0 && m.busy == gradingLabel && len(lines) > 0 {
		if k := m.gradingLog[n-1].kind; k == agent.EventMessage || k == agent.EventReasoning {
			lines[len(lines)-1] += heading.Render("▍")
		}
	}
	return lines
}

// emphasize renders markdown **bold** spans from reasoning summaries.
func emphasize(line string) string {
	parts := strings.Split(line, "**")
	if len(parts) < 3 {
		return line
	}
	for i := 1; i < len(parts); i += 2 {
		if i < len(parts)-1 {
			parts[i] = rowText.Bold(true).Render(ansi.Strip(parts[i])) + reasoningStyle.Render("")
		}
	}
	return strings.Join(parts, "")
}

func wrapLines(text string, width int) []string {
	return strings.Split(ansi.Wrap(strings.TrimRight(clean(text), "\n "), max(4, width), ""), "\n")
}

func indent(first, rest string, lines []string, style lipgloss.Style) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		prefix := rest
		if i == 0 {
			prefix = first
		}
		out[i] = prefix + style.Render(line)
	}
	return out
}

// loadingView is the full-screen state for any background operation.
func (m *model) loadingView(label, help string) string {
	body := m.spinner() + " " + heading.Render(clean(label))
	if help == "" {
		help = "Please wait"
	}
	height := m.bodyHeight(help)
	content := lipgloss.Place(m.contentWidth(), height, lipgloss.Center, lipgloss.Center, body)
	return m.frame(strings.TrimSuffix(label, "…"), content, help)
}

// reviewLines renders the saved result with a score summary, overall feedback,
// and per-question cards. Lines are already styled and wrapped.
func (m *model) reviewLines() []string {
	width := m.contentWidth()
	var lines []string
	add := func(s ...string) { lines = append(lines, s...) }
	result := m.result
	if m.hw.GroupWork {
		key := m.queue[m.current].GroupKey()
		add(muted.Render(fmt.Sprintf("Saved grades for %d group members", len(result.Members))), "")
		var members []grader.Record
		for _, r := range m.records {
			if r.GroupKey == key {
				members = append(members, r)
			}
		}
		for _, r := range members {
			_, _, final := totals(m.hw, r.Grades)
			add(m.scoreLine(studentLabel(r.Student), final, m.hw.TotalPoints, width))
		}
		for _, r := range members {
			add("", section(studentLabel(r.Student), width))
			add(indent(muted.Render("Membership  "), strings.Repeat(" ", 12), wrapLines(r.MemberEvidence, width-12), rowText)...)
			add(m.assessmentLines(r.Grades, r.Feedback, width)...)
		}
		return lines
	}
	_, _, final := totals(m.hw, result.Grades)
	add(m.scoreHero(final, m.hw.TotalPoints, width))
	if result.Usage.Model != "" {
		add(muted.Render(ansi.Truncate(clean(result.Usage.Model)+"  ·  "+usageSummary(result.Usage), width, "…")))
	}
	add(m.assessmentLines(result.Grades, result.Feedback, width)...)
	return lines
}

// scoreHero is the headline score with a wide meter.
func (m *model) scoreHero(score, total float64, width int) string {
	style := scoreStyle(score, total).Bold(true)
	text := style.Render(fmt.Sprintf("%.1f", score)) + muted.Render(fmt.Sprintf(" / %g", total))
	if total > 0 {
		text += "  " + style.Render(fmt.Sprintf("%.0f%%", score/total*100))
	}
	bar := max(0, min(40, width-lipgloss.Width(text)-4))
	return muted.Render("Final score  ") + text + "  " + meter(score, total, bar)
}

func (m *model) scoreLine(label string, score, total float64, width int) string {
	value := scoreStyle(score, total).Bold(true).Render(fmt.Sprintf("%.1f/%g", score, total))
	bar := meter(score, total, 12)
	room := max(4, width-lipgloss.Width(value)-lipgloss.Width(bar)-4)
	name := ansi.Truncate(strings.ReplaceAll(clean(label), "\n", " "), room, "…")
	return rowText.Render(name) + strings.Repeat(" ", max(1, room-ansi.StringWidth(name)+1)) + bar + "  " + value
}

func (m *model) assessmentLines(grades []grader.Grade, feedback string, width int) []string {
	var lines []string
	if len(grades) > 0 {
		lines = append(lines, "", section("Questions", width))
	}
	for i, g := range grades {
		if g.Index < 0 || g.Index >= len(m.hw.Questions) {
			continue
		}
		q := m.hw.Questions[g.Index]
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, m.questionHeader(g, q, width))
		if g.Score < q.TotalPoints {
			lines = append(lines, deductionLines(g, q.TotalPoints, width)...)
		}
	}
	if strings.TrimSpace(feedback) != "" && !strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(feedback), "."), "Full credit") {
		lines = append(lines, "", section("Overall feedback", width))
		lines = append(lines, indent("", "", wrapLines(feedback, width), rowText)...)
	}
	return lines
}

func deductionLines(g grader.Grade, possible float64, width int) []string {
	lines := []string{"  " + warning.Bold(true).Render(g.LossLabel(possible))}
	if reason := g.LossComment(possible); reason != "" {
		lines = append(lines, indent("  ", "  ", wrapLines(reason, width-2), rowText)...)
	}
	return lines
}

func (m *model) questionHeader(g grader.Grade, q grader.Question, width int) string {
	style := scoreStyle(g.Score, q.TotalPoints)
	value := style.Bold(true).Render(fmt.Sprintf("%g/%g", g.Score, q.TotalPoints))
	bar := meter(g.Score, q.TotalPoints, 10)
	label := fmt.Sprintf("Q%d", g.Index+1)
	room := max(4, width-len(label)-lipgloss.Width(value)-lipgloss.Width(bar)-7)
	title := ansi.Truncate(strings.ReplaceAll(clean(q.Title), "\n", " "), room, "…")
	pad := strings.Repeat(" ", max(1, room-ansi.StringWidth(title)+1))
	return style.Render("●") + " " + heading.Render(label) + "  " + rowText.Bold(true).Render(title) + pad + bar + "  " + value
}

// messageView shows a notice or failure as a full-screen state.
func (m *model) messageView() string {
	if m.messageKind == gradingErrorMessage {
		skip := "N skip submission"
		if m.auto && m.current+1 < len(m.queue) {
			skip += " and resume auto grading"
		}
		return m.dialogStyled("Grading failed · "+m.studentHeading(), clean(m.message), skip+"   Enter return to submission", dangerColor)
	}
	const help = "Press any key to continue"
	width := m.contentWidth()
	icon, title, style := success.Render("✓"), "Done", heading
	crumb := "Notice"
	if m.messageKind == errorMessage {
		icon, title, style = danger.Render("✕"), "Something went wrong", danger
		crumb = "Error"
	}
	text := min(width, 72)
	lines := []string{icon + "  " + style.Render(title), rule(text), ""}
	lines = append(lines, wrapLines(m.message, text)...)
	block := lipgloss.NewStyle().Width(text).Render(strings.Join(lines, "\n"))
	content := lipgloss.Place(width, m.bodyHeight(help), lipgloss.Center, lipgloss.Center, block)
	return m.frame(crumb, content, help)
}
