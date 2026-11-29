package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

// ResolveHomeworkClass looks up the offering declared by a portable rubric.
// An older rubric without offering metadata can be assigned during grading.
func (s *Store) ResolveHomeworkClass(ctx context.Context, hw grader.Homework) (result grader.Homework, err error) {
	defer s.redact(&err)
	return resolveHomeworkClass(ctx, s.queries(), hw)
}

func resolveHomeworkClass(ctx context.Context, db reader, hw grader.Homework) (grader.Homework, error) {
	if hw.ClassID != 0 {
		return homeworkForClass(ctx, db, hw, hw.ClassID)
	}
	if hw.CourseNumber == "" && hw.Term == "" && hw.Year == 0 {
		return hw, nil
	}
	var id int64
	err := db.QueryRowContext(ctx, `SELECT class_id FROM class_offerings
		WHERE lower(course_number)=lower(?) AND lower(term)=lower(?) AND year=?`,
		strings.Join(strings.Fields(hw.CourseNumber), ""), strings.TrimSpace(hw.Term), hw.Year).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return hw, fmt.Errorf("import the roster for %s %s %d to use this homework", hw.CourseNumber, hw.Term, hw.Year)
	}
	if err != nil {
		return hw, err
	}
	return homeworkForClass(ctx, db, hw, id)
}

// HomeworkForClass assigns a chosen offering without opening or saving a grade.
// A legacy record already associated with this offering keeps its original key.
func (s *Store) HomeworkForClass(ctx context.Context, hw grader.Homework, classID int64) (result grader.Homework, err error) {
	defer s.redact(&err)
	return homeworkForClass(ctx, s.queries(), hw, classID)
}

func homeworkForClass(ctx context.Context, db reader, hw grader.Homework, classID int64) (grader.Homework, error) {
	if hw.ClassID != 0 && hw.ClassID != classID {
		return hw, errors.New("the saved homework belongs to a different class")
	}
	if classID == 0 {
		if hw.CourseNumber != "" || hw.Term != "" || hw.Year != 0 {
			return hw, errors.New("choose the class offering declared by this homework")
		}
		return hw, nil
	}
	var number, term string
	var year int
	if err := db.QueryRowContext(ctx, `SELECT coalesce(o.course_number,''),coalesce(o.term,''),coalesce(o.year,0)
		FROM classes c LEFT JOIN class_offerings o ON o.class_id=c.id WHERE c.id=? AND c.deleted_at IS NULL`, classID).Scan(&number, &term, &year); err != nil {
		return hw, err
	}
	if hw.CourseNumber != "" || hw.Term != "" || hw.Year != 0 {
		if !strings.EqualFold(strings.Join(strings.Fields(hw.CourseNumber), ""), number) || !strings.EqualFold(strings.TrimSpace(hw.Term), term) || hw.Year != year {
			return hw, fmt.Errorf("the homework is for %s %s %d", hw.CourseNumber, hw.Term, hw.Year)
		}
	}
	if hw.RecordID == "" {
		var legacyClassID int64
		err := db.QueryRowContext(ctx, "SELECT class_id FROM homework_classes WHERE homework_id=?", hw.ID).Scan(&legacyClassID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return hw, err
		}
		if year == 0 || legacyClassID == classID {
			hw.RecordID = hw.ID
		}
	}
	hw.ClassID, hw.CourseNumber, hw.Term, hw.Year = classID, number, term, year
	return hw, nil
}

// ClassHomeworks lists the assignments associated with a class.
func (s *Store) ClassHomeworks(ctx context.Context, classID int64) (result []grader.Homework, err error) {
	defer s.redact(&err)
	return classHomeworks(ctx, s.queries(), classID)
}

func classHomeworks(ctx context.Context, db reader, classID int64) ([]grader.Homework, error) {
	return readHomeworks(ctx, db, `SELECT `+homeworkColumns+` FROM homeworks h `+homeworkClassJoins+`
		WHERE `+activeHomework+` AND c.class_id=? ORDER BY lower(coalesce(h.display_title,h.title)),h.id`, classID)
}

// StudentHomeworks includes records saved under a submission ID matched to the
// student's official roster ID as well as marks saved directly under that ID.
func (s *Store) StudentHomeworks(ctx context.Context, studentID string) (result []grader.Homework, err error) {
	defer s.redact(&err)
	return readHomeworks(ctx, s.queries(), `WITH enrolled AS (
		SELECT q.homework_id,g.student_id FROM graded_questions g JOIN questions q ON q.id=g.question_id
		UNION SELECT homework_id,student_id FROM homework_feedback
		UNION SELECT homework_id,student_id FROM usage
	) SELECT `+homeworkColumns+` FROM homeworks h `+homeworkClassJoins+`
		WHERE `+activeHomework+` AND EXISTS (
			SELECT 1 FROM enrolled e
			LEFT JOIN homework_roster_matches m ON m.homework_id=e.homework_id AND m.student_id=e.student_id
			LEFT JOIN class_members member ON member.class_id=m.class_id AND member.position=m.position
			LEFT JOIN student_id_redirects redirect ON redirect.previous_id=e.student_id
			WHERE e.homework_id=h.id AND coalesce(nullif(member.student_id,''),redirect.student_id,e.student_id)=?
			AND NOT EXISTS (SELECT 1 FROM deleted_students WHERE student_id=?)
		) ORDER BY o.year DESC,o.term,lower(o.course_number),lower(coalesce(h.display_title,h.title)),h.id`, studentID, studentID)
}

const homeworkColumns = `h.id,h.spec,coalesce(h.display_title,h.title),coalesce(c.class_id,0),
	coalesce(o.course_number,''),coalesce(o.term,''),coalesce(o.year,0)`

const homeworkClassJoins = `LEFT JOIN homework_classes c ON c.homework_id=h.id
	LEFT JOIN class_offerings o ON o.class_id=c.class_id
	LEFT JOIN classes owner ON owner.id=c.class_id`

const activeHomework = `h.is_deleted=0 AND owner.deleted_at IS NULL`
