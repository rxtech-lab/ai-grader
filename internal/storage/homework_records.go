package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

var errHomeworkDeleted = errors.New("this homework record was deleted. Use a new homework ID to grade it again")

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
	if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM homeworks WHERE id=? AND is_deleted=1)", id).Scan(&deleted); err != nil {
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
	return s.changeHomeworkRecord(ctx, `UPDATE homeworks SET is_deleted=1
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
