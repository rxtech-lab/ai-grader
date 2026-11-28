package tui

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
)

func (m *model) canManageHomework() bool {
	return m.page == homeworks && m.mode == "Export" && len(m.assignments) > 0
}

func (m *model) changeHomeworkRecord() tea.Cmd {
	db, hw := m.db, m.hw
	deleting := m.page == confirmHomeworkDelete
	name := strings.TrimSpace(m.field.Value())
	label := "Renaming homework…"
	if deleting {
		label = "Deleting homework…"
	} else if name == "" {
		m.message = "Enter a homework name."
		return nil
	} else if name == hw.GradebookTitle() {
		return m.listHomework()
	}
	return perform(m, label, func(ctx context.Context) (string, error) {
		if deleting {
			return "Homework deleted.", db.SoftDeleteHomework(ctx, hw)
		}
		return "Homework renamed.", db.RenameHomework(ctx, hw, name)
	}, func(m *model, notice string) tea.Cmd {
		m.show(homeworks)
		m.assignments = nil
		m.message = notice
		return m.listHomework()
	})
}

func (m *model) filteredStudents() []int {
	var rows []int
	q := strings.ToLower(strings.TrimSpace(m.search))
	for i, r := range m.records {
		if strings.Contains(strings.ToLower(r.Student.Name+" "+r.Student.DisplayID()+" "+r.Student.Email), q) {
			rows = append(rows, i)
		}
	}
	return rows
}

func (m *model) exportRows() []grader.Record {
	return m.class.ExportRows(m.records, m.gradedOnly)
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
			m.publishSavedGradeSelection()
		}
	case questions:
		if m.cursor == len(m.hw.Questions) {
			m.show(overallFeedback)
		} else if len(m.hw.Questions) > 0 {
			m.questionIndex = m.cursor
			m.show(detail)
		}
	case confirmScore:
		db, hw, stuID, g := m.db, m.hw, m.records[m.studentIndex].Student.ID, m.draft
		server := m.viewer.server
		save := func(ctx context.Context, id string, index int, score float64) error {
			return db.UpdateScoreForHomework(ctx, hw, id, index, score)
		}
		if server != nil {
			save = server.SaveRecordScore
		}
		return perform(m, "Saving score…", func(ctx context.Context) ([]grader.Record, error) {
			if err := save(ctx, stuID, g.Index, g.Score); err != nil {
				return nil, err
			}
			return db.Records(ctx, hw.GradebookID())
		}, func(m *model, records []grader.Record) tea.Cmd {
			i := slices.IndexFunc(records, func(record grader.Record) bool { return record.Student.ID == stuID })
			if i >= 0 {
				if server == nil {
					m.records = records
					m.studentIndex = i
				} else {
					// The open viewer can accept another edit while the database is read.
					r := &m.records[m.studentIndex]
					r.Complete = records[i].Complete
					if latest, ok := server.SavedGrade(stuID, g.Index); ok {
						pos, found := slices.BinarySearchFunc(r.Grades, g.Index, func(g grader.Grade, index int) int { return g.Index - index })
						if found {
							r.Grades[pos] = latest
						} else {
							r.Grades = slices.Insert(r.Grades, pos, latest)
						}
					}
				}
				m.show(detail)
				m.message = "Score saved."
				return nil
			}
			m.closeViewer()
			m.records = records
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
		if m.cohort.exporting || len(m.exportRows()) > 0 {
			name := strings.Map(func(r rune) rune {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					return unicode.ToLower(r)
				}
				return '_'
			}, m.exportTitle())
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
	path, err := input.ExpandHome(path)
	if err != nil {
		m.message = err.Error()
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
	if m.cohort.exporting {
		report := m.cohort.report
		return perform(m, "Writing export…", func(context.Context) (string, error) {
			return path, export.WriteReport(path, report)
		}, func(m *model, path string) tea.Cmd {
			m.message = fmt.Sprintf("Exported to %s", path)
			return m.returnToReport()
		})
	}
	hw, records, gradedOnly := m.hw, m.exportRows(), m.gradedOnly
	return perform(m, "Exporting grades…", func(context.Context) (string, error) { return path, export.Write(path, hw, records, gradedOnly) }, func(m *model, path string) tea.Cmd {
		notice := fmt.Sprintf("Exported grades to %s", path)
		if m.homeworkRecordBack() == classHomeworkActions {
			m.showCourseHomeworkActions()
		} else if m.course.enabled {
			m.message = notice
			return m.openClassHome()
		} else {
			m.reset()
		}
		m.message = notice
		return nil
	})
}

func (m *model) exportTitle() string {
	if m.cohort.exporting {
		return m.cohort.reportTitle
	}
	return m.hw.GradebookTitle()
}

func (m *model) beginReportExport(report export.Report, title string, back screen) {
	m.cohort.exporting, m.cohort.report = true, report
	m.cohort.reportTitle, m.cohort.reportReturn = title, back
	m.show(format)
}

func (m *model) returnToReport() tea.Cmd {
	m.cohort.exporting = false
	switch m.cohort.reportReturn {
	case exportChat:
		return m.focusExportChat()
	case classHomework:
		m.show(classHomework)
	default:
		m.showCohortClasses()
	}
	return nil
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
	return fmt.Sprintf("%s   %g/%g   Final %.1f/%g", studentLabel(r.Student), raw, maxScore, final, m.hw.TotalPoints)
}

func usageSummary(u grader.Usage) string {
	text := fmt.Sprintf("%d in   %d out   %d cached   %d cache writes", u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheCreationTokens)
	if u.TotalCostUSD > 0 {
		text += fmt.Sprintf("   $%.4f recorded", u.TotalCostUSD)
	}
	return text
}
