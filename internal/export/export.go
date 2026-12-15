// Package export writes gradebooks in the original CSV and Excel layouts.
package export

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/xuri/excelize/v2"
)

// Write uses the file extension to choose a format. Rename only after the full
// export has been written so a failed export cannot truncate a previous one.
func Write(path string, hw grader.Homework, records []grader.Record, gradedOnly bool) error {
	return writeTables(path, []namedTable{{"Grades", makeTable(hw, records, gradedOnly)}})
}

// namedTable is one worksheet: a header row followed by cells.
type namedTable struct {
	name  string
	cells [][]any
}

func writeTables(path string, sheets []namedTable) error {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".csv" && ext != ".xlsx" {
		return fmt.Errorf("choose a .csv or .xlsx filename")
	}
	if ext == ".csv" && len(sheets) != 1 {
		return fmt.Errorf("CSV holds one sheet; choose an .xlsx filename")
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".grades-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if ext == ".csv" {
		err = writeCSV(tmp, sheets[0].cells)
	} else {
		err = writeWorkbook(tmp, sheets)
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

// table cells retain numeric types for spreadsheet sorting and calculations.
// Student IDs remain text, including IDs with leading zeroes.
func makeTable(hw grader.Homework, records []grader.Record, gradedOnly bool) [][]any {
	header := []any{"Student ID", "Student Name"}
	var possible float64
	for i, q := range hw.Questions {
		header = append(header, fmt.Sprintf("Q%d Score", i+1), fmt.Sprintf("Q%d Max", i+1))
		possible += q.TotalPoints
	}
	adjusted := false
	for _, r := range records {
		if r.Adjustment != 0 && (!gradedOnly || r.Complete) {
			adjusted = true
			break
		}
	}
	if adjusted {
		header = append(header, "Adjustment", "Adjustment Reason")
	}
	table := [][]any{append(header, "Total Score", "Total Possible", "Final Score")}
	for _, record := range records {
		if gradedOnly && !record.Complete {
			continue
		}
		scores := make([]float64, len(hw.Questions))
		for _, g := range record.Grades {
			if g.Index >= 0 && g.Index < len(scores) {
				scores[g.Index] = g.Score
			}
		}
		row := []any{record.Student.DisplayID(), record.Student.Name}
		var total float64
		for i, q := range hw.Questions {
			row = append(row, scores[i], q.TotalPoints)
			total += scores[i]
		}
		if adjusted {
			row = append(row, record.Adjustment, record.AdjustmentReason)
		}
		final := grader.AdjustedScore(total, possible, hw.TotalPoints, record.Adjustment)
		table = append(table, append(row, total, possible, final))
	}
	return table
}

func writeCSV(out io.Writer, table [][]any) error {
	w := csv.NewWriter(out)
	for _, row := range table {
		fields := make([]string, len(row))
		for i, v := range row {
			fields[i] = fmt.Sprint(v)
			// CSV readers can evaluate a student-supplied name or ID as a formula.
			if s, ok := v.(string); ok {
				trimmed := strings.TrimSpace(s)
				if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
					fields[i] = "'" + s
				}
			}
		}
		if err := w.Write(fields); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

// writeWorkbook writes each table to its own worksheet with a bold, frozen header row.
func writeWorkbook(out io.Writer, sheets []namedTable) error {
	w := excelize.NewFile()
	defer w.Close()
	bold, err := w.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return err
	}
	names := make([]string, len(sheets))
	for i, sheet := range sheets {
		names[i] = sheet.name
	}
	names = uniqueSheetNames(names)
	for i, sheet := range sheets {
		name := names[i]
		if i == 0 {
			err = w.SetSheetName("Sheet1", name)
		} else {
			_, err = w.NewSheet(name)
		}
		if err != nil {
			return err
		}
		if err := writeSheet(w, name, sheet.cells, bold); err != nil {
			return err
		}
	}
	w.SetActiveSheet(0)
	return w.Write(out)
}

func writeSheet(w *excelize.File, sheet string, table [][]any, bold int) error {
	for i, row := range table {
		if err := w.SetSheetRow(sheet, fmt.Sprintf("A%d", i+1), &row); err != nil {
			return err
		}
	}
	if len(table) == 0 || len(table[0]) == 0 {
		return nil
	}
	last, err := excelize.ColumnNumberToName(len(table[0]))
	if err != nil {
		return err
	}
	if err := w.SetCellStyle(sheet, "A1", last+"1", bold); err != nil {
		return err
	}
	if err := w.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return err
	}
	for i, label := range table[0] {
		col, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			return err
		}
		width := math.Min(60, math.Max(12, float64(len([]rune(fmt.Sprint(label)))+2)))
		if err := w.SetColWidth(sheet, col, col, width); err != nil {
			return err
		}
	}
	return nil
}
