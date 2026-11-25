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
	return writeTable(path, makeTable(hw, records, gradedOnly))
}

func writeTable(path string, table [][]any) error {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".csv" && ext != ".xlsx" {
		return fmt.Errorf("choose a .csv or .xlsx filename")
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".grades-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if ext == ".csv" {
		err = writeCSV(tmp, table)
	} else {
		err = writeWorkbook(tmp, table)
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
		var final float64
		if possible > 0 {
			final = math.Round(total/possible*hw.TotalPoints*100) / 100
		}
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

func writeWorkbook(out io.Writer, table [][]any) error {
	w := excelize.NewFile()
	defer w.Close()
	const sheet = "Grades"
	if err := w.SetSheetName("Sheet1", sheet); err != nil {
		return err
	}
	for i, row := range table {
		if err := w.SetSheetRow(sheet, fmt.Sprintf("A%d", i+1), &row); err != nil {
			return err
		}
	}
	for i, label := range table[0] {
		col, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			return err
		}
		if err := w.SetColWidth(sheet, col, col, math.Max(12, float64(len(label.(string))+2))); err != nil {
			return err
		}
	}
	return w.Write(out)
}
