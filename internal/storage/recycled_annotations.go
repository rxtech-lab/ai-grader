package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"github.com/sirily11/ai-grader/internal/grader"
)

// DeleteAnnotation removes a mark and records it in the recycle bin.
func (s *Store) DeleteAnnotation(ctx context.Context, hw grader.Homework, student string, index, position int, expected grader.PDFAnnotation, adjustScore bool) error {
	edit := AnnotationEdit{StudentID: student, Index: index, Position: position, Expected: &expected, AdjustScore: adjustScore}
	_, err := s.ApplyAnnotation(ctx, hw, edit, "")
	return err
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
