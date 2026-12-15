package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/grader"
)

// ExportCatalog lists the gradebook data available to export plans.
func (s *Store) ExportCatalog(ctx context.Context) (catalog export.Catalog, err error) {
	err = s.transaction(ctx, func(tx *queries) error {
		catalog, _, err = readExportCatalog(ctx, tx, nil)
		return err
	})
	return catalog, err
}

func readExportCatalog(ctx context.Context, db reader, classIDs []int64) (export.Catalog, map[string]grader.Homework, error) {
	classes, err := classes(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	selected := make(map[int64]bool, len(classIDs))
	for _, id := range classIDs {
		selected[id] = true
	}
	catalog := make(export.Catalog, 0, len(classes))
	homeworks := make(map[string]grader.Homework)
	for _, class := range classes {
		if len(selected) > 0 && !selected[class.ID] {
			continue
		}
		hw, err := classHomeworks(ctx, db, class.ID)
		if err != nil {
			return nil, nil, err
		}
		offering := export.Offering{Class: class, Homeworks: make([]export.Assignment, 0, len(hw))}
		for _, assignment := range hw {
			id := assignment.GradebookID()
			homeworks[id] = assignment
			offering.Homeworks = append(offering.Homeworks, export.Assignment{
				ID: id, RubricID: assignment.ID, Title: assignment.GradebookTitle(), Max: assignment.TotalPoints,
			})
		}
		catalog = append(catalog, offering)
	}
	return catalog, homeworks, nil
}

// BuildExport derives a workbook from one database snapshot. Normalizations are
// applied only to the resulting rows, leaving each homework and record intact.
func (s *Store) BuildExport(ctx context.Context, plan export.Plan) (book export.Workbook, err error) {
	err = s.transaction(ctx, func(tx *queries) error {
		catalog, homeworks, err := readExportCatalog(ctx, tx, plan.ClassScope())
		if err != nil {
			return err
		}
		if err := plan.Validate(catalog); err != nil {
			return err
		}
		sheets := plan.All()
		names := export.SheetNames(sheets)
		book = make(export.Workbook, len(sheets))
		for i, sheet := range sheets {
			report := export.Report{Name: names[i], Layout: sheet.Layout}
			if err := buildExport(ctx, tx, catalog, homeworks, sheet, &report); err != nil {
				return err
			}
			report.Rows = sheet.FilterRows(report.Rows)
			report.Arrange()
			book[i] = report
		}
		return nil
	})
	return book, err
}

func buildExport(ctx context.Context, tx *queries, catalog export.Catalog, homeworks map[string]grader.Homework, plan export.Sheet, report *export.Report) error {
	offerings := make(map[int64]export.Offering, len(catalog))
	for _, offering := range catalog {
		offerings[offering.Class.ID] = offering
	}
	selected := make(map[string]bool, len(plan.HomeworkIDs))
	for _, id := range plan.HomeworkIDs {
		selected[id] = true
	}
	changes := make(map[string]float64, len(plan.Normalize))
	for _, change := range plan.Normalize {
		changes[change.HomeworkID] = change.Max
	}
	report.RosterOnly = plan.RosterOnly
	for _, id := range plan.ClassIDs {
		offering := offerings[id]
		if plan.RosterOnly {
			class, err := readClass(ctx, tx, id, "")
			if err != nil {
				return err
			}
			for _, student := range class.Members {
				report.Rows = append(report.Rows, export.Row{Class: offering.Class, Student: student})
			}
			continue
		}
		for _, assignment := range offering.Homeworks {
			if len(selected) > 0 && !selected[assignment.ID] {
				continue
			}
			book, err := readGradebook(ctx, tx, assignment.ID)
			if err != nil {
				return err
			}
			maxScore, normalized := changes[assignment.ID]
			if !normalized {
				maxScore = assignment.Max
			}
			hw := homeworks[assignment.ID]
			var possible float64
			for _, question := range hw.Questions {
				possible += question.TotalPoints
			}
			for _, rec := range courseExportRows(book) {
				report.Rows = append(report.Rows, export.Row{
					Class: offering.Class, Student: rec.Student, Homework: &assignment,
					Max: maxScore, Score: reportScore(rec, possible, hw.TotalPoints, maxScore), Complete: rec.Complete, Virtual: normalized,
				})
			}
		}
	}
	return nil
}

// Imported rosters can contain the original student ID even if the homework
// predates persisted matching. Respect explicit matches before filling gaps.
func courseExportRows(book Gradebook) []grader.Record {
	byID := make(map[string]int, len(book.Class.Members))
	for position, member := range book.Class.Members {
		if member.ID != "" {
			byID[member.ID] = position
		}
	}
	taken := make(map[int]bool, len(book.Class.Matches))
	for _, position := range book.Class.Matches {
		taken[position] = true
	}
	for _, record := range book.Records {
		position, enrolled := byID[record.Student.ID]
		_, matched := book.Class.Matches[record.Student.ID]
		if enrolled && !matched && !taken[position] {
			book.Class.Matches[record.Student.ID] = position
			taken[position] = true
		}
	}
	return book.Class.ExportRows(book.Records, false)
}

func reportScore(rec grader.Record, possible, homeworkMax, maxScore float64) *float64 {
	if len(rec.Grades) == 0 {
		return nil
	}
	var total float64
	for _, grade := range rec.Grades {
		total += grade.Score
	}
	score := grader.ScaleScore(total, possible, maxScore)
	if rec.Adjustment != 0 {
		score = grader.AdjustedScore(total, possible, homeworkMax, rec.Adjustment)
		if homeworkMax != maxScore {
			score = grader.ScaleScore(score, homeworkMax, maxScore)
		}
	}
	return &score
}

// SaveExport persists a named export plan.
func (s *Store) SaveExport(ctx context.Context, name string, plan export.Plan) (saved export.Saved, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return saved, errors.New("enter a name for the saved export")
	}
	data, err := json.Marshal(plan)
	if err != nil {
		return saved, err
	}
	err = s.transaction(ctx, func(tx *queries) error {
		catalog, _, err := readExportCatalog(ctx, tx, plan.ClassScope())
		if err != nil {
			return err
		}
		if err := plan.Validate(catalog); err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO saved_exports(name,plan) VALUES(?,?)
			ON CONFLICT DO NOTHING RETURNING id`, name, string(data)).Scan(&saved.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("an export with that name already exists; choose another name")
		}
		return err
	})
	if err != nil {
		return export.Saved{}, err
	}
	saved.Name, saved.Plan = name, plan
	return saved, nil
}

// SavedExports lists previously saved export plans.
func (s *Store) SavedExports(ctx context.Context) (saved []export.Saved, err error) {
	defer s.redact(&err)
	rows, err := s.queries().QueryContext(ctx, "SELECT id,name,plan FROM saved_exports ORDER BY lower(name),id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var entry export.Saved
		var data string
		if err := rows.Scan(&entry.ID, &entry.Name, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &entry.Plan); err != nil {
			return nil, err
		}
		saved = append(saved, entry)
	}
	return saved, rows.Err()
}
