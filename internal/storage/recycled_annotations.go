package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"

	"github.com/sirily11/ai-grader/internal/grader"
)

func (s *Store) DeleteAnnotation(ctx context.Context, hw grader.Homework, student string, index, position int, expected grader.PDFAnnotation, adjustScore bool) error {
	return s.transaction(ctx, func(tx *queries) error {
		if err := checkCurrentHomework(ctx, tx, hw); err != nil {
			return err
		}
		if err := checkStudentDeletion(ctx, tx, hw.GradebookID(), student); err != nil {
			return err
		}
		var gradeID int64
		var gradeScore, possible float64
		var raw string
		err := tx.QueryRowContext(ctx, `SELECT g.id,g.score,q.possible_score,coalesce(g.pdf_annotation,'null')
			FROM graded_questions g JOIN questions q ON q.id=g.question_id
			WHERE q.homework_id=? AND q."index"=? AND g.student_id=?`, hw.GradebookID(), index, student).
			Scan(&gradeID, &gradeScore, &possible, &raw)
		if err != nil {
			return err
		}
		var marks grader.PDFAnnotations
		if err := json.Unmarshal([]byte(raw), &marks); err != nil {
			return err
		}
		if position < 0 || position >= len(marks) || !reflect.DeepEqual(expected, marks[position]) {
			return errors.New("this annotation changed; reopen it to edit")
		}
		mark := marks[position]
		payload, err := json.Marshal(mark)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO deleted_annotations(id,grade_id,annotation,homework_id,student_id,deleted_at)
			VALUES(?,?,?,?,?,unixepoch())`, rand.Text(), gradeID, string(payload), hw.GradebookID(), student); err != nil {
			return err
		}
		if err := updateAnnotations(ctx, tx.ExecContext, hw.GradebookID(), student, index, slices.Delete(marks, position, position+1)); err != nil {
			return err
		}
		if adjustScore && mark.Deducted != nil {
			next := math.Round(min(possible, gradeScore+*mark.Deducted)*1e6) / 1e6
			return updateScore(ctx, tx.ExecContext, hw.GradebookID(), student, index, next)
		}
		return nil
	})
}

func restoreAnnotation(ctx context.Context, tx *queries, id string) (sql.Result, error) {
	var raw, archivedMark, homework, student string
	var index int
	err := tx.QueryRowContext(ctx, `SELECT coalesce(g.pdf_annotation,'null'),a.annotation,a.homework_id,a.student_id,q."index"
		FROM deleted_annotations a
		JOIN graded_questions g ON g.id=a.grade_id AND g.student_id=a.student_id
		JOIN questions q ON q.id=g.question_id AND q.homework_id=a.homework_id
		WHERE a.id=?`, id).Scan(&raw, &archivedMark, &homework, &student, &index)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("the original grade is unavailable")
	}
	if err != nil {
		return nil, err
	}
	if err := checkHomeworkDeletion(ctx, tx, homework); err != nil {
		return nil, err
	}
	if err := checkStudentDeletion(ctx, tx, homework, student); err != nil {
		return nil, err
	}
	var marks grader.PDFAnnotations
	if err := json.Unmarshal([]byte(raw), &marks); err != nil {
		return nil, err
	}
	var mark grader.PDFAnnotation
	if err := json.Unmarshal([]byte(archivedMark), &mark); err != nil {
		return nil, err
	}
	// A restore adds the mark back without changing the current grade.
	if !slices.ContainsFunc(marks, func(current grader.PDFAnnotation) bool { return reflect.DeepEqual(current, mark) }) {
		if err := updateAnnotations(ctx, tx.ExecContext, homework, student, index, append(marks, mark)); err != nil {
			return nil, err
		}
	}
	return tx.ExecContext(ctx, "DELETE FROM deleted_annotations WHERE id=?", id)
}
