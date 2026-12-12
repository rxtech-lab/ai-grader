package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

const classStudentFields = `coalesce(cs.name,p.name,m.name),coalesce(cs.first_name,p.first_name,''),
	coalesce(cs.last_name,p.last_name,''),coalesce(cs.email,p.email,'')`

const classStudentFrom = ` FROM class_members m
	LEFT JOIN student_profiles p ON p.student_id=m.student_id
	LEFT JOIN class_student_overrides cs ON cs.class_id=m.class_id AND cs.position=m.position`

// UpdateClassStudent changes the selected enrollment without changing its official ID.
// Store only differences so unedited fields continue to follow the directory.
func (s *Store) UpdateClassStudent(ctx context.Context, classID int64, previous, revised grader.Student) (grader.Student, error) {
	if revised.ID != previous.ID || revised.ID != strings.TrimSpace(revised.ID) {
		return grader.Student{}, errors.New("change the student ID in the student directory")
	}
	revised, err := normalizeStudentEdit(previous, revised)
	if err != nil {
		return grader.Student{}, err
	}
	err = s.transaction(ctx, func(tx *queries) error {
		var position int
		current := grader.Student{ID: previous.ID}
		var profile grader.Student
		err := tx.QueryRowContext(ctx, `SELECT m.position,`+classStudentFields+`,
			coalesce(p.name,m.name),coalesce(p.first_name,''),coalesce(p.last_name,''),coalesce(p.email,'')`+classStudentFrom+`
			JOIN classes c ON c.id=m.class_id AND c.deleted_at IS NULL
			WHERE m.class_id=? AND m.student_id=? AND `+visibleEnrollment("m"),
			classID, previous.ID).Scan(&position, &current.Name, &current.FirstName, &current.LastName, &current.Email,
			&profile.Name, &profile.FirstName, &profile.LastName, &profile.Email)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && current != previous) {
			return errors.New("student changed or was removed; reopen the class roster")
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO class_student_overrides(class_id,position,name,first_name,last_name,email)
			VALUES(?,?,nullif(?,?),nullif(?,?),nullif(?,?),nullif(?,?))
			ON CONFLICT(class_id,position) DO UPDATE SET name=excluded.name,first_name=excluded.first_name,
			last_name=excluded.last_name,email=excluded.email`, classID, position, revised.Name, profile.Name,
			revised.FirstName, profile.FirstName, revised.LastName, profile.LastName, revised.Email, profile.Email)
		return err
	})
	return revised, err
}

// Keep physical positions stable for saved matches while hiding removed enrollments.
func visibleEnrollment(member string) string {
	return `NOT EXISTS (SELECT 1 FROM deleted_students WHERE student_id=` + member + `.student_id)
		AND NOT EXISTS (SELECT 1 FROM deleted_enrollments de WHERE de.class_id=` + member + `.class_id AND de.position=` + member + `.position)`
}

func removedEnrollmentIDs(homework string) string {
	return `SELECT cm.student_id FROM homework_classes hc JOIN deleted_enrollments de ON de.class_id=hc.class_id
		JOIN class_members cm ON cm.class_id=de.class_id AND cm.position=de.position WHERE hc.homework_id=` + homework
}

// RemoveClassStudent hides one enrollment and its work without deleting any marks.
func (s *Store) RemoveClassStudent(ctx context.Context, classID int64, studentID, name string) error {
	if studentID == "" {
		return errors.New("choose a student with an official ID")
	}
	return s.transaction(ctx, func(tx *queries) error {
		var id string
		err := tx.QueryRowContext(ctx, `INSERT INTO deleted_enrollments(id,class_id,position,deleted_at)
			SELECT ?,m.class_id,m.position,unixepoch() `+classStudentFrom+`
			JOIN classes c ON c.id=m.class_id AND c.deleted_at IS NULL
			WHERE m.class_id=? AND m.student_id=? AND coalesce(cs.name,p.name,m.name)=? AND `+visibleEnrollment("m")+`
			ON CONFLICT(class_id,position) DO NOTHING RETURNING id`, rand.Text(), classID, studentID, name).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("student changed or was removed; reopen the class roster")
		}
		return err
	})
}
