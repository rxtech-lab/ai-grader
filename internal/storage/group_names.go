package storage

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sirily11/ai-grader/internal/grader"
)

// Instructor names belong to the hand-in even before any members are identified.
func readGroupNames(ctx context.Context, db reader, hwID string) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT submission_key,name FROM group_display_names WHERE homework_id=?", hwID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := make(map[string]string)
	for rows.Next() {
		var key, name string
		if err := rows.Scan(&key, &name); err != nil {
			return nil, err
		}
		names[key] = name
	}
	return names, rows.Err()
}

func setGroupName(ctx context.Context, tx *queries, hwID, key, name string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO group_display_names(homework_id,submission_key,name) VALUES(?,?,?)
		ON CONFLICT(homework_id,submission_key) DO UPDATE SET name=excluded.name`, hwID, key, name)
	return err
}

// RenameGroup changes only the display name, including for currently hidden members.
func (s *Store) RenameGroup(ctx context.Context, hw grader.Homework, key, previous, name string) error {
	name = strings.TrimSpace(name)
	if !hw.GroupWork || key == "" {
		return errors.New("choose a group submission")
	}
	if name == "" || utf8.RuneCountInString(name) > 120 || strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New("enter a single-line group name of 1 to 120 characters")
	}
	return s.transaction(ctx, func(tx *queries) error {
		if err := checkCurrentHomework(ctx, tx, hw); err != nil {
			return err
		}
		id := hw.GradebookID()
		var current string
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(
			(SELECT name FROM group_display_names WHERE homework_id=?1 AND submission_key=?2),
			(SELECT max(group_name) FROM group_submission_members WHERE homework_id=?1 AND submission_key=?2),'')`, id, key).Scan(&current); err != nil {
			return err
		}
		if current != "" && current != previous {
			return errors.New("the group name changed; reopen the group menu")
		}
		if err := setGroupName(ctx, tx, id, key, name); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE group_submission_members SET group_name=? WHERE homework_id=? AND submission_key=?`, name, id, key)
		return err
	})
}
