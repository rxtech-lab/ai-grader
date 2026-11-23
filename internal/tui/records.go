package tui

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/grader"
)

func (m *model) filteredStudents() []int {
	var rows []int
	q := strings.ToLower(strings.TrimSpace(m.search))
	for i, r := range m.records {
		if strings.Contains(strings.ToLower(r.Student.Name+" "+r.Student.ID), q) {
			rows = append(rows, i)
		}
	}
	return rows
}

func (m *model) exportRows() []grader.Record {
	if !m.gradedOnly {
		return m.records
	}
	var rows []grader.Record
	for _, r := range m.records {
		if r.Complete {
			rows = append(rows, r)
		}
	}
	return rows
}

func (m *model) grade() grader.Grade {
	for _, g := range m.records[m.studentIndex].Grades {
		if g.Index == m.questionIndex {
			return g
		}
	}
	return grader.Grade{Index: m.questionIndex}
}

func (m *model) selectRecord() tea.Cmd {
	switch m.page {
	case usage:
		row := 0
		for i, r := range m.records {
			if !r.HasUsage {
				continue
			}
			if row == m.cursor {
				m.studentCursor, m.studentIndex = m.cursor, i
				m.show(usageDetail)
				break
			}
			row++
		}
	case students:
		indices := m.filteredStudents()
		if len(indices) > 0 {
			m.studentCursor = m.cursor
			m.studentIndex = indices[m.cursor]
			m.show(questions)
		}
	case questions:
		if m.cursor == len(m.hw.Questions) && m.records[m.studentIndex].Feedback != "" {
			m.show(overallFeedback)
		} else if len(m.hw.Questions) > 0 {
			m.questionIndex = m.cursor
			m.show(detail)
		}
	case confirmScore:
		db, hwID, stuID, g := m.db, m.hw.ID, m.records[m.studentIndex].Student.ID, m.draft
		return perform(m, "Saving score…", func(ctx context.Context) ([]grader.Record, error) {
			if err := db.UpdateScore(ctx, hwID, stuID, g.Index, g.Score); err != nil {
				return nil, err
			}
			return db.Records(ctx, hwID)
		}, func(m *model, records []grader.Record) tea.Cmd {
			m.records = records
			for i, record := range records {
				if record.Student.ID == stuID {
					m.studentIndex = i
					m.show(detail)
					m.message = "Score saved."
					return nil
				}
			}
			m.show(students)
			m.message = "The student is no longer in this homework."
			return nil
		})
	case confirmReplace:
		return m.exportFile(m.field.Value())
	case scope:
		m.gradedOnly = m.cursor == 0
		m.show(format)
	case format:
		m.ext = []string{"csv", "xlsx"}[m.cursor]
		m.show(preview)
	case preview:
		if len(m.exportRows()) > 0 {
			name := strings.Map(func(r rune) rune {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					return unicode.ToLower(r)
				}
				return '_'
			}, m.hw.Title)
			name = fmt.Sprintf("%s_grades_%s.%s", name, time.Now().Format("2006-01-02"), m.ext)
			return m.form(destination, name, "Export path")
		}
	}
	return nil
}

func (m *model) prepareEdit(value string) tea.Cmd {
	score, err := strconv.ParseFloat(value, 64)
	maxScore := m.hw.Questions[m.questionIndex].TotalPoints
	if err != nil || math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > maxScore {
		m.message = fmt.Sprintf("Enter a score between 0 and %g.", maxScore)
		return nil
	}
	m.draft = m.grade()
	m.draft.Score = score
	m.show(confirmScore)
	return nil
}

func (m *model) writeExport(path string) tea.Cmd {
	if path == "" {
		m.message = "Enter a file path."
		return nil
	}
	if !strings.EqualFold(filepath.Ext(path), "."+m.ext) {
		m.message = "Choose a file ending in ." + m.ext
		return nil
	}
	if _, err := os.Lstat(path); err == nil {
		m.field.SetValue(path)
		m.show(confirmReplace)
		return nil
	} else if !os.IsNotExist(err) {
		m.message = err.Error()
		return nil
	}
	return m.exportFile(path)
}

func (m *model) exportFile(path string) tea.Cmd {
	hw, records, gradedOnly := m.hw, m.records, m.gradedOnly
	return perform(m, "Exporting grades…", func(context.Context) (string, error) { return path, export.Write(path, hw, records, gradedOnly) }, func(m *model, path string) tea.Cmd {
		m.reset()
		m.message = fmt.Sprintf("Exported grades to %s", path)
		return nil
	})
}

func totals(hw grader.Homework, grades []grader.Grade) (raw, possible, final float64) {
	for _, g := range grades {
		raw += g.Score
	}
	for _, q := range hw.Questions {
		possible += q.TotalPoints
	}
	if possible > 0 {
		final = raw / possible * hw.TotalPoints
	}
	return
}

func (m *model) studentRow(r grader.Record) string {
	raw, maxScore, final := totals(m.hw, r.Grades)
	return fmt.Sprintf("%s  ·  %s   %g/%g   Final %.1f/%g", r.Student.Name, r.Student.ID, raw, maxScore, final, m.hw.TotalPoints)
}

func usageSummary(u grader.Usage) string {
	text := fmt.Sprintf("%d in   %d out   %d cached   %d cache writes", u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheCreationTokens)
	if u.TotalCostUSD > 0 {
		text += fmt.Sprintf("   $%.4f recorded", u.TotalCostUSD)
	}
	return text
}
