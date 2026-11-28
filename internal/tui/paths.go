package tui

import (
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/input"
)

const pathHelp = "↑/↓ choose   Tab fill   Esc close/back"

type pathDropdown struct {
	directory string
	entries   []string // Directory names include a trailing separator.
	matches   []string
	selected  int
}

func (m *model) isPathForm() bool {
	return m.page == specPath || m.page == classHomeworkImport || m.page == folderPath || m.page == destination || m.page == rosterPath || m.page == groupReferencePath || m.page == savedSubmissionPath
}

func (m *model) updateField(msg tea.Msg) tea.Cmd {
	before := m.field.Value()
	var cmd tea.Cmd
	m.field, cmd = m.field.Update(msg)
	if m.isPathForm() && before != m.field.Value() {
		m.updatePaths()
	}
	return cmd
}

func (m *model) updatePaths() {
	p := &m.paths
	p.matches, p.selected = nil, -1
	value := m.field.Value()
	if value == "~" {
		p.matches = []string{"~" + string(filepath.Separator)}
		return
	}
	dir, prefix := filepath.Split(value)
	readDir, err := input.ExpandHome(dir)
	if err != nil {
		return
	}
	readDir = filepath.Clean(readDir)
	if readDir != p.directory {
		entries, err := os.ReadDir(readDir)
		if err != nil {
			p.directory, p.entries = "", nil
			return
		}
		p.directory, p.entries = readDir, nil
		var files []string
		for _, e := range entries {
			isDir := e.IsDir()
			if e.Type()&os.ModeSymlink != 0 {
				info, err := os.Stat(filepath.Join(readDir, e.Name()))
				isDir = err == nil && info.IsDir()
			}
			if isDir {
				p.entries = append(p.entries, e.Name()+string(filepath.Separator))
			} else if m.suggestFile(e.Name()) {
				files = append(files, e.Name())
			}
		}
		p.entries = append(p.entries, files...)
	}
	for _, name := range p.entries {
		if strings.HasPrefix(name, prefix) && (!strings.HasPrefix(name, ".") || strings.HasPrefix(prefix, ".")) {
			p.matches = append(p.matches, name)
		}
	}
}

func (m *model) suggestFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch m.page {
	case specPath, classHomeworkImport:
		return input.IsHomeworkFilename(name)
	case destination:
		return ext == "."+m.ext
	case rosterPath:
		return ext == ".csv"
	default:
		return true
	}
}

func (m *model) pathKey(key string) (bool, tea.Cmd) {
	p := &m.paths
	switch key {
	case "down", "up", "tab", "right":
		if key == "right" && m.field.Position() != len([]rune(m.field.Value())) {
			return false, nil
		}
		if len(p.matches) == 0 {
			m.updatePaths()
		}
		if len(p.matches) == 0 {
			return true, nil
		}
		if key == "down" {
			p.selected = (p.selected + 1) % len(p.matches)
			return true, nil
		}
		if key == "up" {
			if p.selected <= 0 {
				p.selected = len(p.matches)
			}
			p.selected--
			return true, nil
		}
	case "enter":
		if p.selected < 0 || len(p.matches) == 0 {
			return false, nil
		}
	default:
		return false, nil
	}
	name := p.matches[max(0, p.selected)]
	dir, _ := filepath.Split(m.field.Value())
	m.field.SetValue(dir + name)
	m.field.CursorEnd()
	m.updatePaths()
	if key == "enter" && !strings.HasSuffix(name, string(filepath.Separator)) {
		return true, m.submit()
	}
	return true, nil
}

func (m *model) pathView() string {
	body := m.field.View()
	if len(m.paths.matches) > 0 {
		body += "\n" + listRows(m.paths.matches, m.paths.selected, min(7, m.listHeight()), m.contentWidth())
	}
	return body
}
