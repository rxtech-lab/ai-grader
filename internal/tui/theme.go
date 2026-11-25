package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Palette. Adaptive colors keep the UI readable on light and dark terminals.
var (
	accentColor  = lipgloss.AdaptiveColor{Light: "#0E7490", Dark: "#5EEAD4"}
	accentStrong = lipgloss.AdaptiveColor{Light: "#155E75", Dark: "#2DD4BF"}
	onAccent     = lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#042F2E"}
	textColor    = lipgloss.AdaptiveColor{Light: "#1F2937", Dark: "#E5E7EB"}
	subtleColor  = lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#9CA3AF"}
	faintColor   = lipgloss.AdaptiveColor{Light: "#D1D5DB", Dark: "#374151"}
	selectBg     = lipgloss.AdaptiveColor{Light: "#E0F2FE", Dark: "#163238"}
	successColor = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#4ADE80"}
	warnColor    = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FBBF24"}
	dangerColor  = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F87171"}
)

var (
	heading   = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
	selected  = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
	muted     = lipgloss.NewStyle().Foreground(subtleColor)
	faint     = lipgloss.NewStyle().Foreground(faintColor)
	badge     = lipgloss.NewStyle().Bold(true).Foreground(onAccent).Background(accentStrong).Padding(0, 1)
	keyStyle  = lipgloss.NewStyle().Bold(true).Foreground(accentColor)
	rowCursor = lipgloss.NewStyle().Bold(true).Foreground(accentColor).Background(selectBg)
	rowText   = lipgloss.NewStyle().Foreground(textColor)
	success   = lipgloss.NewStyle().Foreground(successColor)
	warning   = lipgloss.NewStyle().Foreground(warnColor)
	danger    = lipgloss.NewStyle().Bold(true).Foreground(dangerColor)
)

const listSeparator = "   ·   "

// rule draws a thin horizontal divider.
func rule(width int) string { return faint.Render(strings.Repeat("─", max(1, width))) }

// styleTitle renders a breadcrumb title, dimming the separators between crumbs.
func styleTitle(title string) string {
	var parts []string
	for i, crumb := range splitAny(title, " · ", " › ") {
		if i%2 == 1 {
			parts = append(parts, muted.Render(crumb))
			continue
		}
		parts = append(parts, heading.Render(crumb))
	}
	return strings.Join(parts, "")
}

// splitAny splits s on any separator and keeps the separators at odd indexes.
func splitAny(s string, seps ...string) []string {
	var out []string
	for {
		at, sep := -1, ""
		for _, candidate := range seps {
			if i := strings.Index(s, candidate); i >= 0 && (at < 0 || i < at) {
				at, sep = i, candidate
			}
		}
		if at < 0 {
			return append(out, s)
		}
		out = append(out, s[:at], sep)
		s = s[at+len(sep):]
	}
}

// styleRow dims the column separators of an unselected list row and colors
// grading status words so they can be scanned at a glance.
func styleRow(row string) string {
	cols := strings.Split(row, listSeparator)
	for i, col := range cols {
		cols[i] = styleStatus(col)
	}
	return strings.Join(cols, faint.Render(listSeparator))
}

func styleStatus(col string) string {
	head, word, ok := cutLastWord(col)
	if !ok {
		return rowText.Render(col)
	}
	var style lipgloss.Style
	switch word {
	case "graded", "Graded":
		style = success
		if strings.HasSuffix(strings.TrimSpace(head), " 0") || strings.TrimSpace(head) == "0" {
			style = muted
		}
	case "partial", "Partial":
		style = warning
	case "ungraded", "Ungraded":
		style = muted
	default:
		return rowText.Render(col)
	}
	if strings.TrimSpace(head) == "" {
		return style.Render(col)
	}
	return rowText.Render(head) + style.Render(word)
}

func cutLastWord(s string) (head, word string, ok bool) {
	i := strings.LastIndexFunc(s, unicode.IsSpace)
	if i < 0 {
		return "", s, s != ""
	}
	_, size := utf8.DecodeRuneInString(s[i:])
	return s[:i+size], s[i+size:], s[i+size:] != ""
}

// styleHelp renders "Key action   Key action" hints with highlighted keys.
// The plain text is unchanged so hints remain greppable and stable.
func styleHelp(help string, width int) string {
	var lines []string
	for _, line := range strings.Split(ansi.Wrap(clean(help), width, ""), "\n") {
		chunks := strings.Split(line, "   ")
		for i, chunk := range chunks {
			key, rest, found := strings.Cut(chunk, " ")
			if found && isKeyName(key) {
				chunks[i] = keyStyle.Render(key) + muted.Render(" "+rest)
			} else {
				chunks[i] = muted.Render(chunk)
			}
		}
		lines = append(lines, strings.Join(chunks, "   "))
	}
	return strings.Join(lines, "\n")
}

func isKeyName(word string) bool {
	if word == "" {
		return false
	}
	for _, prefix := range []string{"Ctrl+", "Shift+", "Alt+", "Enter", "Esc", "Tab", "PgUp", "PgDn", "End", "Home", "Space", "↑", "↓", "←", "→", "["} {
		if strings.HasPrefix(word, prefix) {
			return true
		}
	}
	if strings.Contains(word, "/") {
		return true
	}
	r, size := utf8.DecodeRuneInString(word)
	return size == len(word) && (unicode.IsUpper(r) || unicode.IsDigit(r) || r == '/')
}

// scrollbar renders a compact position indicator for long lists and text.
func scrollbar(start, end, total, width int) string {
	const track = 12
	if total <= 0 || width < track+20 {
		return ""
	}
	from := start * track / total
	to := max(from+1, (end*track+total-1)/total)
	bar := faint.Render(strings.Repeat("━", from)) + heading.Render(strings.Repeat("━", to-from)) + faint.Render(strings.Repeat("━", track-to))
	return bar + "  "
}
