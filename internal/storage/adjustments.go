package storage

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

// SetAdjustments replaces the signed homework points for every selected record
// in one transaction. Zero removes the adjustment, including its reason.
func (s *Store) SetAdjustments(ctx context.Context, hw grader.Homework, ids []string, points float64, reason string) error {
	if len(ids) == 0 || math.IsNaN(points) || math.IsInf(points, 0) || math.Abs(points) > 1e12 || math.Abs(points*100-math.Round(points*100)) > 1e-6 {
		return errors.New("select students and enter a point adjustment with at most two decimal places")
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 2000 || strings.ContainsRune(reason, 0) {
		return errors.New("enter a shorter adjustment reason without null characters")
	}
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" || selected[id] {
			return errors.New("each student ID must be present exactly once")
		}
		selected[id] = true
	}
	data, err := json.Marshal(selected)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *queries) error {
		if err := checkCurrentHomework(ctx, tx, hw); err != nil {
			return err
		}
		key := hw.GradebookID()
		// Bind the whole selection once per statement, including on remote gradebooks.
		targets := tx.objectRows("?", "target")
		var count int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM `+targets+`
			WHERE EXISTS (SELECT 1 FROM graded_questions g JOIN questions q ON q.id=g.question_id
				WHERE q.homework_id=? AND g.student_id=target.key
				AND NOT (`+studentInBin("q.homework_id", "g.student_id")+`))`, string(data), key).Scan(&count)
		if err != nil {
			return err
		}
		if count != len(ids) {
			return errors.New("one or more students have no active submission")
		}
		if points == 0 {
			_, err = tx.ExecContext(ctx, `DELETE FROM grade_adjustments WHERE homework_id=? AND student_id IN
				(SELECT target.key FROM `+targets+`)`, key, string(data))
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO grade_adjustments(homework_id,student_id,points,reason)
				SELECT ?,target.key,?,? FROM `+targets+` WHERE true
				ON CONFLICT(homework_id,student_id) DO UPDATE SET points=excluded.points,reason=excluded.reason`, key, points, reason, string(data))
		}
		return err
	})
}
