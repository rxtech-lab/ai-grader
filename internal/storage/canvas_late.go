package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"

	"github.com/sirily11/ai-grader/internal/grader"
)

// BatchSubmissionStudents releases a superseded marker's roster position for
// matching. The assessment itself is moved only when preparation commits.
func (s *Store) BatchSubmissionStudents(ctx context.Context, batch Batch) (students []grader.Student, err error) {
	defer s.redact(&err)
	students, err = s.SubmissionStudents(ctx, batch.Homework.GradebookID())
	if err != nil {
		return nil, err
	}
	marker := slices.IndexFunc(students, func(student grader.Student) bool { return student.ID == grader.CanvasLateMarker })
	if marker < 0 {
		return students, nil
	}
	archive, err := hasLegacyCanvasLate(ctx, s.queries(), batch.Homework, batch.ClassID, batch.Submissions)
	if archive {
		students = slices.Delete(students, marker, marker+1)
	}
	return students, err
}

// Older versions used the Canvas LATE marker as the student ID and could save
// one assessment for several uploaders. Require a corrected upload and a match
// to the old identity before taking that assessment out of the active homework.
func hasLegacyCanvasLate(ctx context.Context, db reader, hw grader.Homework, classID int64, submissions []grader.Submission) (bool, error) {
	if hw.GroupWork {
		return false, nil
	}
	var late []grader.Student
	for _, sub := range submissions {
		if sub.Student.ID == grader.CanvasLateMarker {
			return false, nil // This batch actually includes a student with ID LATE.
		}
		if sub.CanvasLate || slices.ContainsFunc(sub.EarlierAttempts, func(a grader.SubmissionAttempt) bool { return a.CanvasLate }) {
			late = append(late, sub.Student)
		}
	}
	if len(late) == 0 {
		return false, nil
	}

	id := hw.GradebookID()
	var recordedName, rosterID string
	err := db.QueryRowContext(ctx, `WITH enrolled AS (`+homeworkStudents+`)
		SELECT s.name,coalesce(member.student_id,'') FROM enrolled JOIN students s USING(student_id)
		LEFT JOIN homework_roster_matches m ON m.homework_id=? AND m.student_id=s.student_id
		LEFT JOIN class_members member ON member.class_id=m.class_id AND member.position=m.position
		WHERE s.student_id='LATE'
		AND NOT EXISTS (SELECT 1 FROM class_members WHERE student_id='LATE'
			AND (class_id=? OR class_id IN (SELECT class_id FROM homework_classes WHERE homework_id=?)))
		AND NOT EXISTS (SELECT 1 FROM student_id_redirects WHERE previous_id='LATE')
		AND NOT EXISTS (SELECT 1 FROM group_submission_members WHERE homework_id=? AND student_id='LATE')`,
		id, id, id, id, classID, id, id).Scan(&recordedName, &rosterID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, student := range late {
		if student.ID == rosterID || (rosterID == "" && student.Name == recordedName) {
			return true, nil
		}
	}
	return false, nil
}

// Store the old assessment under a hidden copy of its original rubric. Moving
// the question grades keeps their row IDs, timestamps, annotations and linked
// contracts. The caller prepares fresh rows for the actual uploaders in the
// same transaction, without assigning any of them the shared score.
const canvasLateArchivePrefix = "\x1fcanvas-late/"

func archiveCanvasLate(ctx context.Context, tx *queries, hwID string) error {
	var archiveID string
	err := tx.QueryRowContext(ctx, `INSERT INTO homeworks(id,title,description,total_points,spec,display_title,is_deleted,created_at)
		SELECT ? || id || '/' || ?,title,description,total_points,spec,
		coalesce(display_title,title) || ' (archived Canvas LATE record)',1,created_at
		FROM homeworks WHERE id=? AND is_deleted=0 RETURNING id`, canvasLateArchivePrefix, rand.Text(), hwID).Scan(&archiveID)
	if err != nil {
		return err
	}
	for _, query := range []string{
		`INSERT INTO questions(homework_id,"index",title,possible_score)
			SELECT ?,"index",title,possible_score FROM questions WHERE homework_id=?`,
		`INSERT INTO homework_classes(homework_id,class_id)
			SELECT ?,class_id FROM homework_classes WHERE homework_id=?`,
		`UPDATE graded_questions AS g SET question_id=archived.id FROM questions original
			JOIN questions archived ON archived.homework_id=? AND archived."index"=original."index"
			WHERE original.homework_id=? AND g.question_id=original.id AND g.student_id='LATE'`,
		`UPDATE grade_adjustments SET homework_id=? WHERE homework_id=? AND student_id='LATE'`,
		`UPDATE homework_feedback SET homework_id=? WHERE homework_id=? AND student_id='LATE'`,
		`UPDATE usage SET homework_id=? WHERE homework_id=? AND student_id='LATE'`,
		`UPDATE homework_roster_matches SET homework_id=? WHERE homework_id=? AND student_id='LATE'`,
	} {
		if _, err := tx.ExecContext(ctx, query, archiveID, hwID); err != nil {
			return err
		}
	}
	return nil
}
