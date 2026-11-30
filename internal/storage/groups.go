package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/sirily11/ai-grader/internal/grader"
)

// SaveGroup replaces the results owned by one submission as a single unit.
// Ownership prevents overlapping teams from overwriting each other's grades.
func (s *Store) SaveGroup(ctx context.Context, hw grader.Homework, sub grader.Submission, classID int64, result grader.Result) (Gradebook, error) {
	var saved Gradebook
	if !hw.GroupWork || sub.Path == "" {
		return saved, errors.New("group grading needs a group homework and a submission file")
	}
	if err := result.Validate(hw); err != nil {
		return saved, err
	}
	err := s.transaction(ctx, func(tx *queries) error {
		hw, err := homeworkForClass(ctx, tx, hw, classID)
		if err != nil {
			return err
		}
		hwID := hw.GradebookID()
		if err := checkCurrentHomework(ctx, tx, hw); err != nil {
			return err
		}
		book, err := readGradebook(ctx, tx, hwID)
		if err != nil {
			return err
		}
		if book.Class.ID != classID {
			return errors.New("the class changed during grading; reopen the homework")
		}
		key := sub.GroupKey()
		members, matches, err := book.Class.ResolveGroup(hwID, key, result.Members, book.Records)
		if err != nil {
			return err
		}
		credited := map[string]bool{}
		usageID := members[0].ID
		for _, member := range members {
			if err := checkStudentDeletion(ctx, tx, hwID, member.ID); err != nil {
				return err
			}
			credited[member.ID] = true
			if member.ID == sub.Student.ID {
				usageID = member.ID
			}
		}
		for _, record := range book.Records {
			id := record.Student.ID
			if credited[id] && record.GroupKey != key {
				if record.GroupKey != "" {
					return fmt.Errorf("%s already has a group grade from %q; check the membership of both hand-ins", record.Student.Name, record.GroupFile)
				}
				if id != sub.Student.ID && (len(record.Grades) != 0 || record.HasUsage || record.Feedback != "") {
					return fmt.Errorf("%s already has an individual grade for this homework; review the group reference", record.Student.Name)
				}
			}
			if record.GroupKey == key && !credited[id] {
				if err := removeGroupMember(ctx, tx, hwID, id); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM usage WHERE homework_id=? AND student_id IN
			(SELECT student_id FROM group_submission_members WHERE homework_id=? AND submission_key=?)`, hwID, hwID, key); err != nil {
			return err
		}
		for i, member := range members {
			r := result.Members[i]
			if _, err := tx.ExecContext(ctx, `INSERT INTO students(student_id,name) VALUES(?,?)
				ON CONFLICT(student_id) DO UPDATE SET name=excluded.name WHERE students.name=students.student_id OR students.name=''`, member.ID, member.Name); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO graded_questions(student_id,question_id)
				SELECT ?,id FROM questions WHERE homework_id=? ON CONFLICT(student_id,question_id) DO NOTHING`, member.ID, hwID); err != nil {
				return err
			}
			if err := saveSubmissionFiles(ctx, tx, hwID, member.ID, sub.Files()); err != nil {
				return err
			}
			if err := saveAssessment(ctx, tx, hw, member.ID, r.Grades, r.Feedback); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO group_submission_members(homework_id,student_id,submission_key,filename,evidence)
				VALUES(?,?,?,?,?) ON CONFLICT(homework_id,student_id) DO UPDATE SET filename=excluded.filename,evidence=excluded.evidence`,
				hwID, member.ID, key, filepath.Base(sub.Path), r.Evidence); err != nil {
				return err
			}
		}
		if err := linkClass(ctx, tx, hwID, classID, matches); err != nil {
			return err
		}
		if err := saveUsage(ctx, tx, hwID, usageID, result.Usage); err != nil {
			return err
		}
		saved, err = readGradebook(ctx, tx, hwID)
		return err
	})
	return saved, err
}

func removeGroupMember(ctx context.Context, tx *queries, hwID, studentID string) error {
	for _, statement := range []string{
		`DELETE FROM usage WHERE homework_id=? AND student_id=?`,
		`DELETE FROM submission_files WHERE homework_id=? AND student_id=?`,
		`DELETE FROM homework_feedback WHERE homework_id=? AND student_id=?`,
		`DELETE FROM group_submission_members WHERE homework_id=? AND student_id=?`,
		// A group regrade may have adopted a legacy uploader's question rows.
		// Keep rows that own deployment records while withdrawing their marks.
		`DELETE FROM graded_questions WHERE question_id IN (SELECT id FROM questions WHERE homework_id=?) AND student_id=?
			AND NOT EXISTS (SELECT 1 FROM contracts WHERE graded_question_id=graded_questions.id)`,
		`UPDATE graded_questions SET score=0,feedback='',pdf_annotation=NULL,graded_at=NULL
			WHERE question_id IN (SELECT id FROM questions WHERE homework_id=?) AND student_id=?`,
		`DELETE FROM homework_roster_matches AS m WHERE homework_id=? AND student_id=? AND NOT EXISTS
			(SELECT 1 FROM graded_questions g JOIN questions q ON q.id=g.question_id
			 WHERE q.homework_id=m.homework_id AND g.student_id=m.student_id)`,
	} {
		if _, err := tx.ExecContext(ctx, statement, hwID, studentID); err != nil {
			return err
		}
	}
	return nil
}
