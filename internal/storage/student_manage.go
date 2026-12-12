package storage

import (
	"context"
	"database/sql"
	"errors"
	"net/mail"
	"strings"
	"unicode"

	"github.com/sirily11/ai-grader/internal/grader"
)

// StudentImpact summarizes the gradebook records linked to a student.
type StudentImpact struct {
	Classes int
	Grades  int // Homeworks with at least one recorded mark or assessment.
}

var errStudentChanged = errors.New("student changed or was removed; reopen the student directory")

func readStudent(ctx context.Context, db reader, id string) (student grader.Student, err error) {
	err = db.QueryRowContext(ctx, `WITH identities AS (
		SELECT student_id,name,first_name,last_name,email,0 AS priority,0 AS class_id FROM student_profiles WHERE student_id=?1
		UNION ALL SELECT student_id,name,'','','',1,class_id FROM class_members WHERE student_id=?1
		UNION ALL SELECT student_id,name,'','','',2,0 FROM students WHERE student_id=?1
	) SELECT student_id,name,first_name,last_name,email FROM identities
		WHERE student_id<>'' AND NOT EXISTS (SELECT 1 FROM deleted_students WHERE student_id=?1) AND NOT EXISTS (SELECT 1 FROM student_id_redirects WHERE previous_id=?1)
		ORDER BY priority,class_id DESC LIMIT 1`, id).Scan(&student.ID, &student.Name, &student.FirstName, &student.LastName, &student.Email)
	if errors.Is(err, sql.ErrNoRows) {
		err = errStudentChanged
	}
	return student, err
}

func normalizeStudentEdit(previous, revised grader.Student) (grader.Student, error) {
	revised.ID, revised.FirstName, revised.LastName, revised.Email = strings.TrimSpace(revised.ID), strings.TrimSpace(revised.FirstName), strings.TrimSpace(revised.LastName), strings.TrimSpace(revised.Email)
	if revised.DisplayID() == "" || strings.ContainsFunc(revised.ID, unicode.IsControl) {
		return grader.Student{}, errors.New("enter a valid student ID")
	}
	if strings.ContainsFunc(revised.FirstName+revised.LastName, unicode.IsControl) {
		return grader.Student{}, errors.New("enter a name without control characters")
	}
	if revised.Email != "" && revised.Email != previous.Email {
		address, err := mail.ParseAddress(revised.Email)
		if err != nil || address.Address != revised.Email {
			return grader.Student{}, errors.New("enter a valid email address or leave it blank")
		}
	}
	revised.Name = strings.TrimSpace(revised.Name)
	if revised.Name == "" || revised.Name == previous.Name {
		revised.Name = previous.Name
		if revised.FirstName != previous.FirstName || revised.LastName != previous.LastName {
			revised.Name = strings.TrimSpace(revised.FirstName + " " + revised.LastName)
		}
	}
	if strings.ContainsFunc(revised.Name, unicode.IsControl) {
		return grader.Student{}, errors.New("enter a name without control characters")
	}
	if revised.Name == "" {
		return grader.Student{}, errors.New("enter a first or last name")
	}
	return revised, nil
}

// UpdateStudent edits the directory profile and every enrollment. Previous
// official IDs remain usable as submission aliases, so grades keep their keys.
func (s *Store) UpdateStudent(ctx context.Context, previous, revised grader.Student) (grader.Student, error) {
	revised, err := normalizeStudentEdit(previous, revised)
	if err != nil {
		return grader.Student{}, err
	}
	err = s.transaction(ctx, func(tx *queries) error {
		current, err := readStudent(ctx, tx, previous.ID)
		if err != nil {
			return err
		}
		if current != previous {
			return errStudentChanged
		}
		if revised.ID == previous.ID {
			if _, err := tx.ExecContext(ctx, `INSERT INTO student_profiles(student_id,name,first_name,last_name,email) VALUES(?,?,?,?,?)
				ON CONFLICT(student_id) DO UPDATE SET name=excluded.name,first_name=excluded.first_name,last_name=excluded.last_name,email=excluded.email`,
				revised.ID, revised.Name, revised.FirstName, revised.LastName, revised.Email); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `UPDATE class_members SET name=? WHERE student_id=?`, revised.Name, revised.ID)
			return err
		}
		return changeStudentID(ctx, tx, previous.ID, revised)
	})
	return revised, err
}

func changeStudentID(ctx context.Context, tx *queries, previousID string, revised grader.Student) error {
	var inUse bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM student_profiles WHERE student_id=?1
		UNION ALL SELECT 1 FROM deleted_students WHERE student_id=?1
		UNION ALL SELECT 1 FROM class_members WHERE student_id=?1
		UNION ALL SELECT 1 FROM student_id_redirects WHERE previous_id=?1 AND student_id<>?2
		UNION ALL SELECT 1 FROM students WHERE student_id=?1 AND NOT EXISTS (
			SELECT 1 FROM student_id_redirects WHERE previous_id=?1 AND student_id=?2
		))`, revised.ID, previousID).Scan(&inUse); err != nil {
		return err
	}
	if inUse {
		return errors.New("this student ID is already in use")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO student_profiles(student_id,name,first_name,last_name,email) VALUES(?,?,?,?,?)`,
		revised.ID, revised.Name, revised.FirstName, revised.LastName, revised.Email); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM student_id_redirects WHERE previous_id=? AND student_id=?`, revised.ID, previousID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE student_id_redirects SET student_id=? WHERE student_id=?`, revised.ID, previousID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO student_id_redirects(previous_id,student_id) VALUES(?,?)`, previousID, revised.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE class_members SET student_id=?,name=? WHERE student_id=?`, revised.ID, revised.Name, previousID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM student_profiles WHERE student_id=?`, previousID)
	return err
}

func studentImpact(ctx context.Context, db reader, id string) (impact StudentImpact, err error) {
	err = db.QueryRowContext(ctx, `WITH assessed AS (
		SELECT q.homework_id,g.student_id FROM graded_questions g JOIN questions q ON q.id=g.question_id
		WHERE g.graded_at IS NOT NULL OR g.score<>0 OR coalesce(g.feedback,'')<>''
		UNION SELECT homework_id,student_id FROM homework_feedback
		UNION SELECT homework_id,student_id FROM usage
	) SELECT (SELECT count(*) FROM class_members WHERE student_id=?1),count(DISTINCT e.homework_id)
		FROM assessed e
		LEFT JOIN homework_roster_matches m ON m.homework_id=e.homework_id AND m.student_id=e.student_id
		LEFT JOIN class_members member ON member.class_id=m.class_id AND member.position=m.position
		LEFT JOIN student_id_redirects redirect ON redirect.previous_id=e.student_id
		WHERE coalesce(nullif(member.student_id,''),redirect.student_id,e.student_id)=?1`, id).Scan(&impact.Classes, &impact.Grades)
	return impact, err
}

// StudentImpact reports the records that a student operation would affect.
func (s *Store) StudentImpact(ctx context.Context, id string) (impact StudentImpact, err error) {
	err = s.transaction(ctx, func(tx *queries) error {
		if _, err := readStudent(ctx, tx, id); err != nil {
			return err
		}
		var err error
		impact, err = studentImpact(ctx, tx, id)
		return err
	})
	return impact, err
}

// DeleteStudent hides an identity without removing enrollments or marks.
func (s *Store) DeleteStudent(ctx context.Context, id string, expected StudentImpact) error {
	return s.transaction(ctx, func(tx *queries) error {
		student, err := readStudent(ctx, tx, id)
		if err != nil {
			return err
		}
		impact, err := studentImpact(ctx, tx, id)
		if err != nil {
			return err
		}
		if expected != impact {
			return errors.New("classes or grades changed; reopen the delete confirmation")
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO deleted_students(student_id,name,deleted_at) VALUES(?,?,unixepoch())", id, student.Name)
		return err
	})
}
