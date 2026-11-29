package storage

import (
	"context"
	"database/sql"
	"errors"
)

type RecycledItem struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Parent    string `json:"parent,omitempty"`
	DeletedAt int64  `json:"deletedAt,omitempty"`
}

func migrateRecycleBin(ctx context.Context, tx *sql.Tx) error {
	if err := migrateHomeworkRecords(ctx, tx); err != nil {
		return err
	}
	for _, table := range []string{"classes", "homeworks"} {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name='deleted_at')", table).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err := tx.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN deleted_at INTEGER"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) RecycleBin(ctx context.Context) (items []RecycledItem, err error) {
	defer s.redact(&err)
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM (
		SELECT 'class' AS kind,cast(c.id AS text) AS id,coalesce(o.display_name,c.name) AS name,
			coalesce(o.course_number || ' · ' || o.term || ' ' || o.year,'') AS parent,c.deleted_at AS deleted_at
		FROM classes c LEFT JOIN class_offerings o ON o.class_id=c.id WHERE c.deleted_at IS NOT NULL
		UNION ALL
		SELECT 'homework',h.id,coalesce(h.display_title,h.title),coalesce(o.display_name,owner.name,'Legacy homework'),coalesce(h.deleted_at,0)
		FROM homeworks h `+homeworkClassJoins+` WHERE h.is_deleted=1 AND substr(h.id,1,length(?))<>?
		UNION ALL
		SELECT 'student',student_id,name,student_id,deleted_at FROM deleted_students
		UNION ALL
		SELECT 'annotation',a.id,coalesce(nullif(json_extract(a.annotation,'$.note'),''),'Mark'),
			coalesce(h.display_title,h.title,a.homework_id) || ' · ' || coalesce(s.name,a.student_id),a.deleted_at
		FROM deleted_annotations a LEFT JOIN homeworks h ON h.id=a.homework_id
		LEFT JOIN students s ON s.student_id=a.student_id
	) ORDER BY deleted_at DESC,kind,name COLLATE NOCASE,id`, canvasLateArchivePrefix, canvasLateArchivePrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items = []RecycledItem{}
	for rows.Next() {
		var item RecycledItem
		if err := rows.Scan(&item.Kind, &item.ID, &item.Name, &item.Parent, &item.DeletedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) Restore(ctx context.Context, kind, id string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var result sql.Result
		var err error
		switch kind {
		case "class":
			result, err = tx.ExecContext(ctx, "UPDATE classes SET deleted_at=NULL WHERE id=? AND deleted_at IS NOT NULL", id)
		case "homework":
			var hiddenClass bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM homework_classes h JOIN classes c ON c.id=h.class_id
				WHERE h.homework_id=? AND c.deleted_at IS NOT NULL)`, id).Scan(&hiddenClass); err != nil {
				return err
			}
			if hiddenClass {
				return errors.New("restore the class before restoring this homework")
			}
			result, err = tx.ExecContext(ctx, `UPDATE homeworks SET is_deleted=0,deleted_at=NULL
				WHERE id=? AND is_deleted=1 AND substr(id,1,length(?))<>?`, id, canvasLateArchivePrefix, canvasLateArchivePrefix)
		case "annotation":
			result, err = restoreAnnotation(ctx, tx, id)
		case "student":
			result, err = tx.ExecContext(ctx, "DELETE FROM deleted_students WHERE student_id=?", id)
		default:
			return errors.New("unknown recycle bin item type")
		}
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err == nil && n == 0 {
			return errors.New("this item is no longer in the recycle bin")
		}
		return err
	})
}

// Resolve the raw submission ID in its homework before checking the directory tombstone.
// An ID matched to another student in this homework belongs to that student.
func studentInBin(homework, student string) string {
	return `EXISTS (SELECT 1 FROM deleted_students d WHERE d.student_id=coalesce(
		(SELECT nullif(m.student_id,'') FROM homework_roster_matches r
		JOIN class_members m ON m.class_id=r.class_id AND m.position=r.position
		WHERE r.homework_id=` + homework + ` AND r.student_id=` + student + `),
		(SELECT r.student_id FROM student_id_redirects r WHERE r.previous_id=` + student + `),` + student + `))`
}

func checkStudentDeletion(ctx context.Context, db reader, homework, student string) error {
	var deleted bool
	if err := db.QueryRowContext(ctx, `SELECT `+studentInBin("?1", "?2"), homework, student).Scan(&deleted); err != nil {
		return err
	}
	if deleted {
		return errors.New("this student is in the recycle bin")
	}
	return nil
}

func hiddenGradebookStudents(ctx context.Context, db reader, homework string) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `WITH candidates AS (
		SELECT student_id FROM deleted_students
		UNION SELECT previous_id FROM student_id_redirects WHERE student_id IN (SELECT student_id FROM deleted_students)
		UNION SELECT student_id FROM homework_roster_matches WHERE homework_id=?1
	) SELECT student_id FROM candidates c WHERE `+studentInBin("?1", "c.student_id"), homework)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hidden := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		hidden[id] = true
	}
	return hidden, rows.Err()
}
