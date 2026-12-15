package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

type groupWrite int

const (
	replaceGroup groupWrite = iota
	identifyGroup
	editGroup
	fillPendingGroup
	attachGroupUpload
)

// SaveGroup replaces the results owned by one submission as a single unit.
// Ownership prevents overlapping teams from overwriting each other's grades.
func (s *Store) SaveGroup(ctx context.Context, hw grader.Homework, sub grader.Submission, classID int64, result grader.Result) (Gradebook, error) {
	return s.storeGroup(ctx, hw, sub, classID, result, replaceGroup)
}

// SaveGroupMembership registers the evidenced team without grading any questions.
// A second pass may correct an ungraded team, but never withdraw a saved mark.
func (s *Store) SaveGroupMembership(ctx context.Context, hw grader.Homework, sub grader.Submission, classID int64, result grader.Result) (Gradebook, error) {
	return s.storeGroup(ctx, hw, sub, classID, result, identifyGroup)
}

// EditGroupMembership lets instructors add teammates without regrading
// existing members. A marked member must remain in the group.
func (s *Store) EditGroupMembership(ctx context.Context, hw grader.Homework, sub grader.Submission, classID int64, result grader.Result) (Gradebook, error) {
	return s.storeGroup(ctx, hw, sub, classID, result, editGroup)
}

// SavePendingGroup scores unanswered criteria without replacing any instructor
// scores, feedback or annotations already stored for a teammate.
func (s *Store) SavePendingGroup(ctx context.Context, hw grader.Homework, sub grader.Submission, classID int64, result grader.Result) (Gradebook, error) {
	return s.storeGroup(ctx, hw, sub, classID, result, fillPendingGroup)
}

// AttachGroupUpload links more files to an existing, exactly matching team.
// Never replace scores, feedback, annotations or usage during discovery.
func (s *Store) AttachGroupUpload(ctx context.Context, hw grader.Homework, sub grader.Submission, classID int64, result grader.Result) (Gradebook, error) {
	return s.storeGroup(ctx, hw, sub, classID, result, attachGroupUpload)
}

func (s *Store) storeGroup(ctx context.Context, hw grader.Homework, sub grader.Submission, classID int64, result grader.Result, mode groupWrite) (Gradebook, error) {
	identifyOnly := mode == identifyGroup || mode == editGroup || mode == attachGroupUpload
	var saved Gradebook
	if !hw.GroupWork || sub.Path == "" {
		return saved, errors.New("group grading needs a group homework and a submission file")
	}
	if identifyOnly {
		if err := result.ValidateMembership(); err != nil {
			return saved, err
		}
	} else if err := result.Validate(hw); err != nil {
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
		groupName := strings.TrimSpace(result.GroupName)
		if mode == editGroup && groupName != "" {
			if err := setGroupName(ctx, tx, hwID, key, groupName); err != nil {
				return err
			}
		} else if name := book.GroupNames[key]; name != "" && mode != attachGroupUpload {
			groupName = name
		}
		members, matches, err := book.Class.ResolveGroup(hwID, key, result.Members, book.Records)
		if err != nil {
			return &grader.GroupQuestion{Reason: err.Error()}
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
		if mode == attachGroupUpload {
			count := 0
			files := sub.Files()
			for _, r := range book.Records {
				if r.GroupKey != key {
					// Another session may have assigned the upload since list_groups.
					if r.GroupKey != "" && (slices.Contains(files, r.GroupKey) || slices.ContainsFunc(r.SubmissionPaths, func(path string) bool {
						return slices.Contains(files, path)
					})) {
						return &grader.GroupQuestion{Reason: "An upload already belongs to another team. Check both reports before linking them."}
					}
					continue
				}
				if !credited[r.Student.ID] || (groupName != "" && r.GroupName != "" && !strings.EqualFold(groupName, r.GroupName)) {
					return &grader.GroupQuestion{Reason: "The uploads disagree on membership or the team name. Which students belong to this group?"}
				}
				for _, path := range r.SubmissionPaths {
					if !slices.Contains(files, path) {
						return errors.New("the saved upload list changed. Reopen all files for this team")
					}
				}
				count++
			}
			if count != len(members) {
				return &grader.GroupQuestion{Reason: "The uploads list different team members. Who should receive credit?"}
			}
			for _, m := range members {
				if err := saveSubmissionFiles(ctx, tx, hwID, m.ID, files); err != nil {
					return err
				}
			}
			saved, err = readGradebook(ctx, tx, hwID)
			return err
		}
		prior := map[string]grader.Record{}
		for _, record := range book.Records {
			id := record.Student.ID
			if mode == fillPendingGroup && (record.GroupKey == key || credited[id]) {
				if record.GroupKey == key && !credited[id] {
					return &grader.GroupQuestion{Reason: fmt.Sprintf("the agent omitted %s from the saved group; check membership before regrading", record.Student.Name)}
				}
				prior[id] = record
			}
			if mode != identifyGroup && groupName == "" && record.GroupKey == key {
				groupName = record.GroupName
			}
			if mode == editGroup && record.GroupKey == key && credited[id] {
				prior[id] = record
				continue
			}
			// Check again inside the transaction in case someone scored a
			// member while the agent was reading the files.
			if identifyOnly && (record.GroupKey == key || credited[id]) && (len(record.Grades) != 0 || record.Feedback != "") {
				return fmt.Errorf("%s already has marks for this homework; review them before changing group membership", record.Student.Name)
			}
			if credited[id] && record.GroupKey != key {
				if record.GroupKey != "" {
					return &grader.GroupQuestion{Reason: fmt.Sprintf("%s already belongs to the team for %q; check the membership of both hand-ins", record.Student.Name, record.GroupFile)}
				}
				if id != sub.Student.ID && (len(record.Grades) != 0 || record.HasUsage || record.Feedback != "") {
					return &grader.GroupQuestion{Reason: fmt.Sprintf("%s already has an individual grade for this homework; review the group reference", record.Student.Name)}
				}
			}
			if record.GroupKey == key && !credited[id] {
				if err := removeGroupMember(ctx, tx, hwID, id); err != nil {
					return err
				}
			}
		}
		if mode != editGroup {
			if _, err := tx.ExecContext(ctx, `DELETE FROM usage WHERE homework_id=? AND student_id IN
				(SELECT student_id FROM group_submission_members WHERE homework_id=? AND submission_key=?)`, hwID, hwID, key); err != nil {
				return err
			}
		}
		for i, member := range members {
			if _, retained := prior[member.ID]; mode == editGroup && retained {
				if _, err := tx.ExecContext(ctx, `UPDATE group_submission_members SET group_name=? WHERE homework_id=? AND student_id=?`, groupName, hwID, member.ID); err != nil {
					return err
				}
				continue
			}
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
			if saved, ok := prior[member.ID]; ok && len(saved.Grades) > 0 {
				// Scores arrive in arbitrary rubric order. Only write missing
				// indices, leaving even a saved zero and its timestamp intact.
				marked := make(map[int]bool, len(saved.Grades))
				for _, grade := range saved.Grades {
					marked[grade.Index] = true
				}
				r.Grades = slices.DeleteFunc(slices.Clone(r.Grades), func(g grader.Grade) bool { return marked[g.Index] })
				r.Feedback = saved.Feedback
			}
			if !identifyOnly && len(r.Grades) > 0 {
				if err := saveAssessment(ctx, tx, hw, member.ID, r.Grades, r.Feedback); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO group_submission_members(homework_id,student_id,submission_key,filename,evidence,group_name)
				VALUES(?,?,?,?,?,?) ON CONFLICT(homework_id,student_id) DO UPDATE SET filename=excluded.filename,evidence=excluded.evidence,group_name=excluded.group_name`,
				hwID, member.ID, key, filepath.Base(sub.Path), r.Evidence, groupName); err != nil {
				return err
			}
		}
		if err := linkClass(ctx, tx, hwID, classID, matches); err != nil {
			return err
		}
		if mode != editGroup {
			if err := saveUsage(ctx, tx, hwID, usageID, result.Usage); err != nil {
				return err
			}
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
		`DELETE FROM grade_adjustments WHERE homework_id=? AND student_id=?`,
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
