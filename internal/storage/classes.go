package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

// CreateClass creates a class and its initial roster.
func (s *Store) CreateClass(ctx context.Context, name string, members []grader.Student) (roster.Summary, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(members) == 0 {
		return roster.Summary{}, errors.New("a class needs a name and at least one student")
	}
	data, err := json.Marshal(members)
	if err != nil {
		return roster.Summary{}, err
	}
	result := roster.Summary{Name: name, Size: len(members)}
	err = s.transaction(ctx, func(tx *queries) error {
		err := tx.QueryRowContext(ctx, "INSERT INTO classes(name) VALUES(?) ON CONFLICT DO NOTHING RETURNING id", name).Scan(&result.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("a class with that name already exists; choose another name")
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO class_members(class_id,position,student_id,name)
			SELECT ?,key,value->>'studentId',value->>'name' FROM `+tx.arrayRows("?", "entry"), result.ID, string(data))
		if err != nil {
			return err
		}
		return upsertStudentProfiles(ctx, tx, string(data))
	})
	return result, err
}

// CreateCourseClass imports or refreshes one offering. Existing enrollment
// positions remain stable because gradebooks reference them.
func (s *Store) CreateCourseClass(ctx context.Context, offering roster.Summary, members []grader.Student) (roster.Summary, error) {
	offering, err := normalizeClassOffering(offering)
	if err != nil {
		return roster.Summary{}, err
	}
	data, err := classRosterData(members)
	if err != nil {
		return roster.Summary{}, err
	}
	err = s.transaction(ctx, func(tx *queries) error {
		err := tx.QueryRowContext(ctx, `SELECT class_id FROM class_offerings WHERE course_number=? AND term=? AND year=?`,
			offering.CourseNumber, offering.Term, offering.Year).Scan(&offering.ID)
		if errors.Is(err, sql.ErrNoRows) {
			offering.ID, err = insertClassOffering(ctx, tx, offering)
		} else if err == nil {
			if _, err := classSummary(ctx, tx, offering.ID); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, "UPDATE class_offerings SET display_name=? WHERE class_id=?", offering.Name, offering.ID)
		}
		if err != nil {
			return err
		}
		return writeClassRoster(ctx, tx, &offering, data)
	})
	return offering, err
}

func normalizeClassOffering(offering roster.Summary) (roster.Summary, error) {
	offering.CourseNumber = strings.ToUpper(strings.Join(strings.Fields(offering.CourseNumber), ""))
	if offering.CourseNumber == "" || strings.ContainsFunc(offering.CourseNumber, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-_.", r)
	}) {
		return roster.Summary{}, errors.New("enter a class number such as MSBD5017")
	}
	term, err := roster.ParseTerm(string(offering.Term))
	if err != nil {
		return roster.Summary{}, err
	}
	offering.Term = term
	if offering.Year < 1000 || offering.Year > 9999 {
		return roster.Summary{}, errors.New("enter a four-digit year")
	}
	offering.Name = strings.TrimSpace(offering.Name)
	if offering.Name == "" {
		offering.Name = offering.CourseNumber
	}
	return offering, nil
}

func classRosterData(members []grader.Student) (string, error) {
	if len(members) == 0 {
		return "", errors.New("the roster needs at least one student")
	}
	rosterMembers := make([]grader.Student, len(members))
	seen := make(map[string]bool, len(members))
	for i, member := range members {
		member.ID = strings.TrimSpace(member.ID)
		member.FirstName = strings.TrimSpace(member.FirstName)
		member.LastName = strings.TrimSpace(member.LastName)
		member.Email = strings.TrimSpace(member.Email)
		member.Name = strings.TrimSpace(member.Name)
		if member.Name == "" {
			member.Name = strings.TrimSpace(member.FirstName + " " + member.LastName)
		}
		if member.DisplayID() == "" || member.Name == "" {
			return "", fmt.Errorf("roster member %d needs a name and official student ID", i+1)
		}
		if seen[member.ID] {
			return "", fmt.Errorf("student ID %q is repeated in this roster", member.ID)
		}
		seen[member.ID] = true
		rosterMembers[i] = member
	}
	data, err := json.Marshal(rosterMembers)
	return string(data), err
}

func writeClassRoster(ctx context.Context, tx *queries, offering *roster.Summary, data string) error {
	if err := upsertStudentProfiles(ctx, tx, data); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `WITH incoming AS (
			SELECT key,value->>'studentId' AS student_id,value->>'name' AS name FROM `+tx.arrayRows("?", "entry")+`
		), current AS (
			SELECT coalesce(max(position),-1) AS last_position FROM class_members WHERE class_id=?
		)
		INSERT INTO class_members(class_id,position,student_id,name)
		SELECT ?,current.last_position + row_number() OVER (ORDER BY incoming.key),incoming.student_id,incoming.name
		FROM incoming CROSS JOIN current
		WHERE NOT EXISTS (SELECT 1 FROM class_members m WHERE m.class_id=? AND m.student_id=incoming.student_id)`,
		data, offering.ID, offering.ID, offering.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE class_members
		SET name=(SELECT p.name FROM student_profiles p WHERE p.student_id=class_members.student_id)
		WHERE class_id=? AND student_id IN (SELECT value->>'studentId' FROM `+tx.arrayRows("?", "entry")+`)`,
		offering.ID, data); err != nil {
		return err
	}
	return tx.QueryRowContext(ctx, "SELECT count(*) FROM class_members m WHERE class_id=? AND NOT EXISTS (SELECT 1 FROM deleted_students WHERE student_id=m.student_id)", offering.ID).Scan(&offering.Size)
}

func upsertStudentProfiles(ctx context.Context, tx *queries, members string) error {
	var previous, current string
	err := tx.QueryRowContext(ctx, `SELECT r.previous_id,r.student_id FROM student_id_redirects r
		JOIN `+tx.arrayRows("?", "member")+` ON member.value->>'studentId'=r.previous_id
		ORDER BY member.key LIMIT 1`, members).Scan(&previous, &current)
	if err == nil {
		return fmt.Errorf("student ID %q was changed to %q; update the roster CSV before importing", previous, current)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO student_profiles(student_id,name,first_name,last_name,email)
		SELECT value->>'studentId',value->>'name',
			coalesce(value->>'firstName',''),coalesce(value->>'lastName',''),coalesce(value->>'email','')
		FROM `+tx.arrayRows("?", "entry")+` WHERE value->>'studentId' <> ''
		ON CONFLICT(student_id) DO UPDATE SET name=excluded.name,
			first_name=coalesce(nullif(excluded.first_name,''),student_profiles.first_name),
			last_name=coalesce(nullif(excluded.last_name,''),student_profiles.last_name),
			email=coalesce(nullif(excluded.email,''),student_profiles.email)`, members)
	return err
}

// Classes lists the available classes.
func (s *Store) Classes(ctx context.Context) (result []roster.Summary, err error) {
	defer s.redact(&err)
	return classes(ctx, s.queries())
}

func classes(ctx context.Context, db reader) (result []roster.Summary, err error) {
	rows, err := db.QueryContext(ctx, `SELECT c.id,coalesce(o.display_name,c.name),count(m.position),
		coalesce(o.course_number,''),coalesce(o.term,''),coalesce(o.year,0)
		FROM classes c LEFT JOIN class_offerings o ON o.class_id=c.id
		LEFT JOIN class_members m ON m.class_id=c.id AND NOT EXISTS (SELECT 1 FROM deleted_students WHERE student_id=m.student_id)
		WHERE c.deleted_at IS NULL GROUP BY c.id,c.name,o.year,o.term,o.course_number,o.display_name ORDER BY o.year DESC NULLS LAST,lower(coalesce(o.course_number,c.name)),o.term,c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c roster.Summary
		if err := rows.Scan(&c.ID, &c.Name, &c.Size, &c.CourseNumber, &c.Term, &c.Year); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

// StudentProfiles lists student identities stored in the gradebook.
func (s *Store) StudentProfiles(ctx context.Context) (result []grader.Student, err error) {
	defer s.redact(&err)
	return studentProfiles(ctx, s.queries())
}

func studentProfiles(ctx context.Context, db reader) (result []grader.Student, err error) {
	rows, err := db.QueryContext(ctx, `WITH alias_matches AS (
		SELECT m.homework_id,m.student_id FROM homework_roster_matches m
		JOIN class_members member ON member.class_id=m.class_id AND member.position=m.position
		WHERE member.student_id<>'' AND member.student_id<>m.student_id
	), recorded AS (
		SELECT q.homework_id,g.student_id FROM graded_questions g JOIN questions q ON q.id=g.question_id
		UNION SELECT homework_id,student_id FROM homework_feedback
		UNION SELECT homework_id,student_id FROM usage
	), candidates AS (
		SELECT student_id,name,first_name,last_name,email,0 AS priority,0 AS class_id FROM student_profiles
		UNION ALL
		SELECT m.student_id,m.name,'','','',1,m.class_id FROM class_members m JOIN classes c ON c.id=m.class_id AND c.deleted_at IS NULL WHERE m.student_id<>''
		UNION ALL
		SELECT s.student_id,s.name,'','','',2,0 FROM students s WHERE s.student_id<>''
			AND NOT EXISTS (SELECT 1 FROM student_id_redirects r WHERE r.previous_id=s.student_id)
			AND (
				NOT EXISTS (SELECT 1 FROM alias_matches a WHERE a.student_id=s.student_id)
				OR EXISTS (
					SELECT 1 FROM recorded r JOIN homeworks h ON h.id=r.homework_id AND h.is_deleted=0
					WHERE r.student_id=s.student_id AND NOT EXISTS (
						SELECT 1 FROM alias_matches a WHERE a.student_id=r.student_id AND a.homework_id=r.homework_id
					)
				)
			)
	), ranked AS (
		SELECT *, row_number() OVER (PARTITION BY student_id ORDER BY priority,class_id DESC) AS rank FROM candidates
	)
	SELECT student_id,name,first_name,last_name,email FROM ranked WHERE rank=1 AND NOT EXISTS (SELECT 1 FROM deleted_students d WHERE d.student_id=ranked.student_id) ORDER BY lower(name),student_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var student grader.Student
		if err := rows.Scan(&student.ID, &student.Name, &student.FirstName, &student.LastName, &student.Email); err != nil {
			return nil, err
		}
		if student.DisplayID() != "" {
			result = append(result, student)
		}
	}
	return result, rows.Err()
}

// HomeworkClassID resolves the class associated with a homework ID.
func (s *Store) HomeworkClassID(ctx context.Context, hwID string) (id int64, err error) {
	defer s.redact(&err)
	return homeworkClassID(ctx, s.queries(), hwID)
}

func homeworkClassID(ctx context.Context, db reader, hwID string) (id int64, err error) {
	var deleted bool
	err = db.QueryRowContext(ctx, `SELECT coalesce(c.class_id,0),NOT (`+activeHomework+`) FROM homeworks h `+homeworkClassJoins+` WHERE h.id=?`, hwID).Scan(&id, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err == nil && deleted {
		return 0, errHomeworkDeleted
	}
	return id, err
}

// Class loads a class and its roster in the context of a homework.
func (s *Store) Class(ctx context.Context, id int64, hwID string) (roster.Class, error) {
	var c roster.Class
	err := s.transaction(ctx, func(tx *queries) error {
		var err error
		c, err = readClass(ctx, tx, id, hwID)
		return err
	})
	return c, err
}

func readClass(ctx context.Context, tx *queries, id int64, hwID string) (roster.Class, error) {
	if id == 0 {
		return roster.Class{}, nil
	}
	c := roster.Class{Summary: roster.Summary{ID: id}, Matches: map[string]int{}, Aliases: map[string]int{}}
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(o.display_name,c.name),coalesce(o.course_number,''),coalesce(o.term,''),coalesce(o.year,0)
		FROM classes c LEFT JOIN class_offerings o ON o.class_id=c.id WHERE c.id=? AND c.deleted_at IS NULL`, id).
		Scan(&c.Name, &c.CourseNumber, &c.Term, &c.Year); err != nil {
		return c, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.position,m.student_id,coalesce(p.name,m.name),coalesce(p.first_name,''),coalesce(p.last_name,''),coalesce(p.email,'')
		FROM class_members m LEFT JOIN student_profiles p ON p.student_id=m.student_id WHERE m.class_id=? AND NOT EXISTS (SELECT 1 FROM deleted_students WHERE student_id=m.student_id) ORDER BY m.position`, id)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	positions := map[int]int{}
	for rows.Next() {
		var student grader.Student
		var position int
		if err := rows.Scan(&position, &student.ID, &student.Name, &student.FirstName, &student.LastName, &student.Email); err != nil {
			return c, err
		}
		positions[position] = len(c.Members)
		c.Members = append(c.Members, student)
	}
	if err := rows.Err(); err != nil {
		return c, err
	}
	c.Size = len(c.Members)
	bindings, err := tx.QueryContext(ctx, `WITH aliases AS (
			SELECT m.student_id,m.position,m.homework_id FROM homework_roster_matches m
			JOIN homeworks h ON h.id=m.homework_id AND h.is_deleted=0
			JOIN class_members member ON member.class_id=m.class_id AND member.position=m.position
			WHERE m.class_id=? AND NOT EXISTS (SELECT 1 FROM deleted_students WHERE student_id=member.student_id)
			UNION ALL SELECT r.previous_id,member.position,NULL FROM class_members member
			JOIN student_id_redirects r ON r.student_id=member.student_id WHERE member.class_id=?
			AND NOT EXISTS (SELECT 1 FROM deleted_students WHERE student_id=member.student_id)
		) SELECT student_id,min(position),max(position),max(CASE WHEN homework_id=? THEN position END)
		FROM aliases GROUP BY student_id`, id, id, hwID)
	if err != nil {
		return c, err
	}
	defer bindings.Close()
	for bindings.Next() {
		var student string
		var first, last int
		var current sql.NullInt64
		if err := bindings.Scan(&student, &first, &last, &current); err != nil {
			return c, err
		}
		if current.Valid {
			c.Matches[student] = positions[int(current.Int64)]
		}
		if first == last {
			c.Aliases[student] = positions[first]
		}
	}
	return c, bindings.Err()
}

// Gradebook combines a homework, its class, and the saved results.
type Gradebook struct {
	Class          roster.Class
	Records        []grader.Record
	HiddenStudents map[string]bool
}

// Gradebook reads the roster and grades from the same snapshot, so the preview
// cannot combine two different assignments of students to roster positions.
func (s *Store) Gradebook(ctx context.Context, hwID string) (Gradebook, error) {
	var book Gradebook
	err := s.transaction(ctx, func(tx *queries) error {
		var err error
		book, err = readGradebook(ctx, tx, hwID)
		return err
	})
	return book, err
}

func readGradebook(ctx context.Context, tx *queries, hwID string) (Gradebook, error) {
	var book Gradebook
	id, err := homeworkClassID(ctx, tx, hwID)
	if err != nil {
		return book, err
	}
	book.Class, err = readClass(ctx, tx, id, hwID)
	if err != nil {
		return book, err
	}
	book.Records, err = records(ctx, tx, hwID)
	if err == nil {
		book.HiddenStudents, err = hiddenGradebookStudents(ctx, tx, hwID)
	}
	return book, err
}

// SubmissionStudents uses the original IDs and names when attaching a roster,
// including for homework recorded before classes were introduced.
func (s *Store) SubmissionStudents(ctx context.Context, hwID string) (result []grader.Student, err error) {
	defer s.redact(&err)
	rows, err := s.queries().QueryContext(ctx, `SELECT student_id,name FROM students WHERE student_id IN (`+homeworkStudents+`)
		AND EXISTS (SELECT 1 FROM homeworks h `+homeworkClassJoins+` WHERE h.id=? AND `+activeHomework+`)
		AND NOT (`+studentInBin("?", "students.student_id")+`) ORDER BY student_id`, hwID, hwID, hwID, hwID, hwID, hwID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var student grader.Student
		if err := rows.Scan(&student.ID, &student.Name); err != nil {
			return nil, err
		}
		result = append(result, student)
	}
	return result, rows.Err()
}

// Batch describes the roster and submission matches for a grading run.
type Batch struct {
	Homework       grader.Homework
	UseSavedSpec   bool
	ExpectedRoster []grader.Student // If supplied, matches refer to this roster snapshot.
	Submissions    []grader.Submission
	ClassID        int64
	Matches        map[string]int
}

// PrepareBatch persists the roster and submission matches before grading.
func (s *Store) PrepareBatch(ctx context.Context, batch Batch) error {
	return s.transaction(ctx, func(tx *queries) error {
		hw := batch.Homework
		var err error
		if batch.ClassID != 0 {
			hw, err = homeworkForClass(ctx, tx, hw, batch.ClassID)
		} else {
			hw, err = resolveHomeworkClass(ctx, tx, hw)
		}
		if err != nil {
			return err
		}
		if batch.ExpectedRoster != nil {
			class, err := readClass(ctx, tx, hw.ClassID, hw.GradebookID())
			if err != nil {
				return err
			}
			if !slices.Equal(batch.ExpectedRoster, class.Members) {
				return errors.New("the roster changed; choose the submissions again")
			}
		}
		if batch.UseSavedSpec {
			if err := checkCurrentHomework(ctx, tx, hw); err != nil {
				return err
			}
		}
		if err := prepare(ctx, tx, hw, batch.Submissions); err != nil {
			return err
		}
		return linkClass(ctx, tx, hw.GradebookID(), hw.ClassID, batch.Matches)
	})
}

// LinkClass associates a homework with a class and records the roster matches.
func (s *Store) LinkClass(ctx context.Context, hwID string, classID int64, matches map[string]int) error {
	return s.transaction(ctx, func(tx *queries) error {
		if err := checkHomeworkDeletion(ctx, tx, hwID); err != nil {
			return err
		}
		return linkClass(ctx, tx, hwID, classID, matches)
	})
}

func linkClass(ctx context.Context, tx *queries, hwID string, classID int64, matches map[string]int) error {
	var differentOffering bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM homework_classes c
		JOIN class_offerings o ON o.class_id=c.class_id WHERE c.homework_id=? AND c.class_id<>?)`, hwID, classID).Scan(&differentOffering); err != nil {
		return err
	}
	if differentOffering {
		return errors.New("this homework already belongs to another class offering")
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM homework_classes WHERE homework_id=? AND class_id<>?", hwID, classID); err != nil {
		return err
	}
	if classID == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO homework_classes(homework_id,class_id) VALUES(?,?) ON CONFLICT(homework_id) DO NOTHING", hwID, classID); err != nil {
		return err
	}
	data, err := json.Marshal(matches)
	if err != nil || len(matches) == 0 {
		return err
	}
	rosterMatches := `WITH visible AS (
		SELECT position,row_number() OVER (ORDER BY position)-1 AS idx FROM class_members m WHERE class_id=?1
		AND NOT EXISTS (SELECT 1 FROM deleted_students WHERE student_id=m.student_id)
	), requested AS (
		SELECT e.key AS student_id,v.position FROM ` + tx.objectRows("?2", "e") + ` LEFT JOIN visible v ON v.idx=CAST(e.value AS bigint)
	) `
	var conflict bool
	if err := tx.QueryRowContext(ctx, rosterMatches+`SELECT EXISTS (SELECT 1 FROM requested r
		LEFT JOIN homework_roster_matches m ON m.homework_id=?3 AND m.student_id=r.student_id
		WHERE r.position IS NULL OR m.position<>r.position)`, classID, string(data), hwID).Scan(&conflict); err != nil {
		return err
	}
	if conflict {
		return errors.New("a roster match changed; reopen the homework to review it")
	}
	_, err = tx.ExecContext(ctx, rosterMatches+`INSERT INTO homework_roster_matches(homework_id,class_id,student_id,position)
		SELECT ?3,?1,student_id,position FROM requested WHERE true ON CONFLICT(homework_id,student_id) DO NOTHING`, classID, string(data), hwID)
	return err
}
