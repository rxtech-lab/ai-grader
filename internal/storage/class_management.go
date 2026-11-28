package storage

import (
	"context"
	"database/sql"
	"errors"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

var errDuplicateClassOffering = errors.New("a class with that course number, term, and year already exists")

// NewCourseClass creates a new offering, optionally along with its roster.
func (s *Store) NewCourseClass(ctx context.Context, offering roster.Summary, members ...grader.Student) (roster.Summary, error) {
	offering, err := normalizeClassOffering(offering)
	if err != nil {
		return roster.Summary{}, err
	}
	var data string
	if len(members) != 0 {
		data, err = classRosterData(members)
		if err != nil {
			return roster.Summary{}, err
		}
	}
	offering.Size = 0
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		offering.ID, err = insertClassOffering(ctx, tx, offering)
		if err != nil || data == "" {
			return err
		}
		return writeClassRoster(ctx, tx, &offering, data)
	})
	return offering, err
}

func insertClassOffering(ctx context.Context, tx *sql.Tx, offering roster.Summary) (int64, error) {
	// The legacy name column is globally unique. Keep the internal key
	// independent of metadata that can change after the class is created.
	var id int64
	if err := tx.QueryRowContext(ctx, "INSERT INTO classes(name) VALUES(? || lower(hex(randomblob(16)))) RETURNING id", "\x1fcourse/").Scan(&id); err != nil {
		return 0, err
	}
	err := tx.QueryRowContext(ctx, `INSERT INTO class_offerings(class_id,course_number,term,year,display_name)
		VALUES(?,?,?,?,?) ON CONFLICT(course_number,term,year) DO NOTHING RETURNING class_id`,
		id, offering.CourseNumber, offering.Term, offering.Year, offering.Name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errDuplicateClassOffering
	}
	return id, err
}

// UpdateCourseClass retains the class ID and its gradebook links. This also
// lets an instructor set offering metadata on an existing legacy class.
func (s *Store) UpdateCourseClass(ctx context.Context, offering roster.Summary) (roster.Summary, error) {
	offering, err := normalizeClassOffering(offering)
	if err != nil {
		return roster.Summary{}, err
	}
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		_, err := classSummary(ctx, tx, offering.ID)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO class_offerings(class_id,course_number,term,year,display_name)
			SELECT ?,?,?,?,? WHERE NOT EXISTS (SELECT 1 FROM class_offerings
				WHERE course_number=? AND term=? AND year=? AND class_id<>?)
			ON CONFLICT(class_id) DO UPDATE SET course_number=excluded.course_number,term=excluded.term,
				year=excluded.year,display_name=excluded.display_name RETURNING class_id`,
			offering.ID, offering.CourseNumber, offering.Term, offering.Year, offering.Name,
			offering.CourseNumber, offering.Term, offering.Year, offering.ID).Scan(&offering.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return errDuplicateClassOffering
		}
		if err != nil {
			return err
		}
		offering, err = classSummary(ctx, tx, offering.ID)
		return err
	})
	return offering, err
}

// DeleteCourseClass removes an offering and its memberships only if it has no
// homework history, including homework records that have been soft-deleted.
func (s *Store) DeleteCourseClass(ctx context.Context, id int64) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := classSummary(ctx, tx, id); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `DELETE FROM classes WHERE id=? AND NOT EXISTS
			(SELECT 1 FROM homework_classes WHERE class_id=?)`, id, id)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err == nil && count == 0 {
			return errors.New("a class with homework history cannot be deleted")
		}
		return err
	})
}

// ImportClassRoster adds or refreshes members in an explicitly chosen class.
func (s *Store) ImportClassRoster(ctx context.Context, classID int64, members []grader.Student) (roster.Summary, error) {
	data, err := classRosterData(members)
	if err != nil {
		return roster.Summary{}, err
	}
	var offering roster.Summary
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		var err error
		offering, err = classSummary(ctx, tx, classID)
		if err != nil {
			return err
		}
		return writeClassRoster(ctx, tx, &offering, data)
	})
	return offering, err
}

func classSummary(ctx context.Context, db reader, id int64) (roster.Summary, error) {
	summary := roster.Summary{ID: id}
	err := db.QueryRowContext(ctx, `SELECT coalesce(o.display_name,c.name),coalesce(o.course_number,''),coalesce(o.term,''),coalesce(o.year,0),
		(SELECT count(*) FROM class_members WHERE class_id=c.id)
		FROM classes c LEFT JOIN class_offerings o ON o.class_id=c.id WHERE c.id=?`, id).
		Scan(&summary.Name, &summary.CourseNumber, &summary.Term, &summary.Year, &summary.Size)
	if errors.Is(err, sql.ErrNoRows) {
		return roster.Summary{}, errors.New("class not found")
	}
	return summary, err
}
