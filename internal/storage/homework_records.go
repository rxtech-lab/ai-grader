package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

var errHomeworkDeleted = errors.New("this homework or its class is in the recycle bin")

// Homework finds an active rubric by its portable ID within a class. Use zero
// for records in the legacy workspace.
func (s *Store) Homework(ctx context.Context, classID int64, id string) (hw grader.Homework, err error) {
	defer s.redact(&err)
	return findHomework(ctx, s.db, classID, id)
}

func findHomework(ctx context.Context, db reader, classID int64, id string) (grader.Homework, error) {
	rows, err := readHomeworks(ctx, db, `SELECT `+homeworkColumns+` FROM homeworks h `+homeworkClassJoins+`
		WHERE `+activeHomework+` AND coalesce(c.class_id,0)=? AND json_extract(h.spec,'$.id')=?`, classID, id)
	if err != nil {
		return grader.Homework{}, err
	}
	switch len(rows) {
	case 0:
		return grader.Homework{}, fmt.Errorf("homework %q was not found in class %d", id, classID)
	case 1:
		return rows[0], nil
	default:
		return grader.Homework{}, fmt.Errorf("multiple records have homework ID %q in class %d", id, classID)
	}
}

// HomeworkGradebook reads the rubric and its gradebook from one snapshot.
func (s *Store) HomeworkGradebook(ctx context.Context, classID int64, id string) (hw grader.Homework, book Gradebook, err error) {
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		hw, err = findHomework(ctx, tx, classID, id)
		if err != nil {
			return err
		}
		book, err = readGradebook(ctx, tx, hw.GradebookID())
		return err
	})
	return hw, book, err
}

// CREATE TABLE IF NOT EXISTS also opens gradebooks from before these columns existed.
func migrateHomeworkRecords(ctx context.Context, tx *sql.Tx) error {
	var hasTitle, hasDeleted bool
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE name='display_title'),
		count(*) FILTER (WHERE name='is_deleted') FROM pragma_table_info('homeworks')`).Scan(&hasTitle, &hasDeleted); err != nil {
		return err
	}
	if !hasTitle {
		if _, err := tx.ExecContext(ctx, "ALTER TABLE homeworks ADD COLUMN display_title TEXT"); err != nil {
			return err
		}
	}
	if !hasDeleted {
		_, err := tx.ExecContext(ctx, "ALTER TABLE homeworks ADD COLUMN is_deleted INTEGER NOT NULL DEFAULT 0")
		return err
	}
	return nil
}

// A file-backed rubric can be opened before it has a gradebook record.
func checkHomeworkDeletion(ctx context.Context, db reader, id string) error {
	var deleted bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM homeworks h `+homeworkClassJoins+` WHERE h.id=? AND NOT (`+activeHomework+`))`, id).Scan(&deleted); err != nil {
		return err
	}
	if deleted {
		return errHomeworkDeleted
	}
	return nil
}

func (s *Store) RenameHomework(ctx context.Context, hw grader.Homework, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("enter a homework name")
	}
	// Matching the displayed title prevents an older dialog from overwriting another rename.
	return s.changeHomeworkRecord(ctx, `UPDATE homeworks SET display_title=nullif(?,title)
		WHERE id=? AND is_deleted=0 AND coalesce(display_title,title)=?`, name, hw.GradebookID(), hw.GradebookTitle())
}

func (s *Store) SoftDeleteHomework(ctx context.Context, hw grader.Homework) error {
	return s.changeHomeworkRecord(ctx, `UPDATE homeworks SET is_deleted=1,deleted_at=unixepoch()
		WHERE id=? AND is_deleted=0 AND coalesce(display_title,title)=?`, hw.GradebookID(), hw.GradebookTitle())
}

func (s *Store) changeHomeworkRecord(ctx context.Context, query string, args ...any) (err error) {
	defer s.redact(&err)
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return errors.New("the homework record changed or was deleted. Reopen the list")
	}
	return err
}
