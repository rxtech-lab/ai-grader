package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"unicode"

	"github.com/sirily11/ai-grader/internal/grader"
)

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
		WHERE student_id<>'' AND NOT EXISTS (SELECT 1 FROM student_id_redirects WHERE previous_id=?1)
		ORDER BY priority,class_id DESC LIMIT 1`, id).Scan(&student.ID, &student.Name, &student.FirstName, &student.LastName, &student.Email)
	if errors.Is(err, sql.ErrNoRows) {
		err = errStudentChanged
	}
	return student, err
}

// UpdateStudent edits the directory profile and every enrollment. Previous
// official IDs remain usable as submission aliases, so grades keep their keys.
func (s *Store) UpdateStudent(ctx context.Context, previous, revised grader.Student) (grader.Student, error) {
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
	if revised.FirstName != previous.FirstName || revised.LastName != previous.LastName {
		revised.Name = strings.TrimSpace(revised.FirstName + " " + revised.LastName)
	} else {
		revised.Name = previous.Name
	}
	if revised.Name == "" {
		return grader.Student{}, errors.New("enter a first or last name")
	}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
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

func changeStudentID(ctx context.Context, tx *sql.Tx, previousID string, revised grader.Student) error {
	var inUse bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM student_profiles WHERE student_id=?1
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

type studentGradeKey struct {
	HomeworkID string `json:"homework"`
	StudentID  string `json:"student"`
}

func studentGradeKeys(ctx context.Context, db reader, id string) ([]studentGradeKey, int, error) {
	rows, err := db.QueryContext(ctx, `WITH entries AS (
		SELECT q.homework_id,g.student_id,g.graded_at IS NOT NULL OR g.score<>0 OR coalesce(g.feedback,'')<>'' AS assessed
			FROM graded_questions g JOIN questions q ON q.id=g.question_id
		UNION ALL SELECT homework_id,student_id,1 FROM homework_feedback
		UNION ALL SELECT homework_id,student_id,1 FROM usage
		UNION ALL SELECT homework_id,student_id,0 FROM group_submission_members
		UNION ALL SELECT homework_id,student_id,0 FROM homework_roster_matches
	) SELECT e.homework_id,e.student_id,max(e.assessed) FROM entries e
		LEFT JOIN homework_roster_matches m ON m.homework_id=e.homework_id AND m.student_id=e.student_id
		LEFT JOIN class_members member ON member.class_id=m.class_id AND member.position=m.position
		LEFT JOIN student_id_redirects redirect ON redirect.previous_id=e.student_id
		WHERE coalesce(nullif(member.student_id,''),redirect.student_id,e.student_id)=?
		GROUP BY e.homework_id,e.student_id ORDER BY e.homework_id,e.student_id`, id)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var keys []studentGradeKey
	graded := make(map[string]bool)
	for rows.Next() {
		var key studentGradeKey
		var marked bool
		if err := rows.Scan(&key.HomeworkID, &key.StudentID, &marked); err != nil {
			return nil, 0, err
		}
		keys = append(keys, key)
		if marked {
			graded[key.HomeworkID] = true
		}
	}
	return keys, len(graded), rows.Err()
}

type studentEnrollment struct {
	ClassID  int64
	Position int
}

func studentEnrollments(ctx context.Context, db reader, id string) ([]studentEnrollment, error) {
	rows, err := db.QueryContext(ctx, `SELECT class_id,position FROM class_members WHERE student_id=? ORDER BY class_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var enrollments []studentEnrollment
	for rows.Next() {
		var entry studentEnrollment
		if err := rows.Scan(&entry.ClassID, &entry.Position); err != nil {
			return nil, err
		}
		enrollments = append(enrollments, entry)
	}
	return enrollments, rows.Err()
}

func (s *Store) StudentImpact(ctx context.Context, id string) (impact StudentImpact, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := readStudent(ctx, tx, id); err != nil {
			return err
		}
		enrollments, err := studentEnrollments(ctx, tx, id)
		if err != nil {
			return err
		}
		impact.Classes = len(enrollments)
		_, impact.Grades, err = studentGradeKeys(ctx, tx, id)
		return err
	})
	return impact, err
}

// DeleteStudent removes one profile, its enrollments, and its grade records
// within the homeworks where raw submissions resolve to this identity.
func (s *Store) DeleteStudent(ctx context.Context, id string, expected StudentImpact) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := readStudent(ctx, tx, id); err != nil {
			return err
		}
		enrollments, err := studentEnrollments(ctx, tx, id)
		if err != nil {
			return err
		}
		keys, graded, err := studentGradeKeys(ctx, tx, id)
		if err != nil {
			return err
		}
		if expected != (StudentImpact{Classes: len(enrollments), Grades: graded}) {
			return errors.New("classes or grades changed; reopen the delete confirmation")
		}
		data, err := json.Marshal(keys)
		if err != nil {
			return err
		}
		if err := deleteStudentGrades(ctx, tx, string(data)); err != nil {
			return err
		}
		for _, entry := range enrollments {
			if err := removeEnrollment(ctx, tx, entry); err != nil {
				return err
			}
		}
		return deleteStudentProfile(ctx, tx, id, string(data))
	})
}

const deletionTargets = `WITH target AS (
	SELECT json_extract(value,'$.homework') AS homework_id,json_extract(value,'$.student') AS student_id FROM json_each(?1)
) `

func deleteStudentGrades(ctx context.Context, tx *sql.Tx, data string) error {
	// If the deleted member carried a shared turn's usage, retain that usage
	// on a surviving member of the same hand-in, when one exists.
	if _, err := tx.ExecContext(ctx, deletionTargets+`, recipients AS (
		SELECT donor.id AS usage_id,donor.homework_id,(
			SELECT member.student_id FROM group_submission_members member
			WHERE member.homework_id=shared.homework_id AND member.submission_key=shared.submission_key
			AND NOT EXISTS (SELECT 1 FROM target t WHERE t.homework_id=member.homework_id AND t.student_id=member.student_id)
			AND NOT EXISTS (SELECT 1 FROM usage u WHERE u.homework_id=member.homework_id AND u.student_id=member.student_id)
			ORDER BY member.student_id LIMIT 1
		) AS student_id FROM usage donor
		JOIN target t ON t.homework_id=donor.homework_id AND t.student_id=donor.student_id
		JOIN group_submission_members shared ON shared.homework_id=t.homework_id AND shared.student_id=t.student_id
	) UPDATE usage SET student_id=(SELECT student_id FROM recipients r WHERE r.usage_id=usage.id)
		WHERE id IN (SELECT min(usage_id) FROM recipients WHERE student_id IS NOT NULL GROUP BY homework_id,student_id)`, data); err != nil {
		return err
	}
	for _, statement := range []string{
		`DELETE FROM contracts WHERE graded_question_id IN (
			SELECT g.id FROM graded_questions g JOIN questions q ON q.id=g.question_id
			JOIN target t ON t.homework_id=q.homework_id AND t.student_id=g.student_id)`,
		`DELETE FROM graded_questions WHERE id IN (
			SELECT g.id FROM graded_questions g JOIN questions q ON q.id=g.question_id
			JOIN target t ON t.homework_id=q.homework_id AND t.student_id=g.student_id)`,
		`DELETE FROM homework_feedback WHERE (homework_id,student_id) IN (SELECT homework_id,student_id FROM target)`,
		`DELETE FROM usage WHERE (homework_id,student_id) IN (SELECT homework_id,student_id FROM target)`,
		`DELETE FROM group_submission_members WHERE (homework_id,student_id) IN (SELECT homework_id,student_id FROM target)`,
		`DELETE FROM homework_roster_matches WHERE (homework_id,student_id) IN (SELECT homework_id,student_id FROM target)`,
	} {
		if _, err := tx.ExecContext(ctx, deletionTargets+statement, data); err != nil {
			return err
		}
	}
	return nil
}

// Roster positions also index the member slice in grading and export. Keep
// them contiguous after deletion without leaving surviving matches misaligned.
func removeEnrollment(ctx context.Context, tx *sql.Tx, entry studentEnrollment) error {
	var bindings string
	if err := tx.QueryRowContext(ctx, `SELECT json_group_array(json_object('homework',homework_id,'student',student_id,'position',position-1))
		FROM homework_roster_matches WHERE class_id=? AND position>?`, entry.ClassID, entry.Position).Scan(&bindings); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM homework_roster_matches WHERE class_id=? AND position>=?`, entry.ClassID, entry.Position); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM class_members WHERE class_id=? AND position=?`, entry.ClassID, entry.Position); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE class_members SET position=-position-1 WHERE class_id=? AND position>?`, entry.ClassID, entry.Position); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE class_members SET position=-position-2 WHERE class_id=? AND position<0`, entry.ClassID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO homework_roster_matches(homework_id,class_id,student_id,position)
		SELECT json_extract(value,'$.homework'),?,json_extract(value,'$.student'),json_extract(value,'$.position') FROM json_each(?)`, entry.ClassID, bindings)
	return err
}

func deleteStudentProfile(ctx context.Context, tx *sql.Tx, id, data string) error {
	if _, err := tx.ExecContext(ctx, deletionTargets+`DELETE FROM students WHERE (
		student_id=?2 OR student_id IN (SELECT student_id FROM target) OR student_id IN (SELECT previous_id FROM student_id_redirects WHERE student_id=?2)
	)
	AND NOT EXISTS (SELECT 1 FROM student_profiles p WHERE p.student_id=students.student_id AND p.student_id<>?2)
	AND NOT EXISTS (SELECT 1 FROM student_id_redirects r WHERE r.previous_id=students.student_id AND r.student_id<>?2)
	AND NOT EXISTS (SELECT 1 FROM class_members m WHERE m.student_id=students.student_id)
	AND NOT EXISTS (SELECT 1 FROM graded_questions g WHERE g.student_id=students.student_id)
	AND NOT EXISTS (SELECT 1 FROM usage u WHERE u.student_id=students.student_id)
	AND NOT EXISTS (SELECT 1 FROM homework_feedback f WHERE f.student_id=students.student_id)
	AND NOT EXISTS (SELECT 1 FROM homework_roster_matches m WHERE m.student_id=students.student_id)
	AND NOT EXISTS (SELECT 1 FROM group_submission_members m WHERE m.student_id=students.student_id)`, data, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM student_id_redirects WHERE student_id=?`, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM student_profiles WHERE student_id=?`, id)
	return err
}
