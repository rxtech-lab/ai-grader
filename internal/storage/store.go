// Package storage persists grades using the original SQLite schema, locally or on Turso.
package storage

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/tursodatabase/libsql-client-go/libsql"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

type Store struct {
	db        *sql.DB
	authToken string
}

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func Open(ctx context.Context, path, token string) (*Store, error) {
	var db *sql.DB
	var err error
	if strings.Contains(path, "://") && !strings.HasPrefix(path, "file:") {
		// Authentication is passed separately. Never forward a malformed URL,
		// its userinfo, or a query string to an error message from the driver.
		u, parseErr := url.Parse(path)
		if parseErr != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Host == "" {
			return nil, errors.New("invalid Turso database URL; pass credentials using TURSO_AUTH_TOKEN")
		}
		var opts []libsql.Option
		if token != "" {
			opts = append(opts, libsql.WithAuthToken(token))
		}
		connector, err := libsql.NewConnector(path, opts...)
		if err != nil {
			return nil, err
		}
		db = sql.OpenDB(resilientConnector{connector})
		db.SetConnMaxIdleTime(30 * time.Second)
	} else {
		if path == "" {
			path = "grader.db"
		}
		if path != ":memory:" && !strings.HasPrefix(path, "file:") {
			p, err := filepath.Abs(path)
			if err != nil {
				return nil, err
			}
			path = (&url.URL{Scheme: "file", Path: filepath.ToSlash(p)}).String()
		}
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		db, err = sql.Open("sqlite", path+sep+"_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
		if err != nil {
			return nil, err
		}
		// Keep one persistent connection, including for in-memory databases.
		db.SetMaxOpenConns(1)
	}
	store := &Store{db: db, authToken: token}
	if err := store.transaction(ctx, func(tx *sql.Tx) error {
		for statement := range strings.SplitSeq(schema, ";") {
			if strings.TrimSpace(statement) == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		if err := migrateHomeworkRecords(ctx, tx); err != nil {
			return err
		}
		var hasAnnotation bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_table_info('graded_questions') WHERE name='pdf_annotation')").Scan(&hasAnnotation); err != nil {
			return err
		}
		if !hasAnnotation {
			_, err := tx.ExecContext(ctx, "ALTER TABLE graded_questions ADD COLUMN pdf_annotation TEXT")
			return err
		}
		return nil
	}); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize grade database: %w", err)
	}
	return store, nil
}

// The HTTP driver includes server response bodies in its errors. Keep reflected
// credentials out of the terminal even when an endpoint echoes its request.
func (s *Store) redact(err *error) {
	if errors.Is(*err, driver.ErrBadConn) {
		*err = errConnectionLost
		return
	}
	if *err != nil && s.authToken != "" && strings.Contains((*err).Error(), s.authToken) {
		*err = errors.New(strings.ReplaceAll((*err).Error(), s.authToken, "[redacted]"))
	}
}

func (s *Store) Close() (err error) {
	defer s.redact(&err)
	return s.db.Close()
}

// transaction runs work in a database transaction. When the connection drops
// before COMMIT, nothing was applied, so the work is rerun on a fresh connection.
func (s *Store) transaction(ctx context.Context, run func(*sql.Tx) error) (err error) {
	defer s.redact(&err)
	for attempt := 1; ; attempt++ {
		err = s.transactionOnce(ctx, run)
		var commit errCommit
		if errors.As(err, &commit) {
			return commit.error
		}
		if !transient(err) || attempt == transactionAttempts || ctx.Err() != nil {
			return err
		}
		select {
		case <-time.After(retryDelay(attempt)):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *Store) transactionOnce(ctx context.Context, run func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := run(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return errCommit{err}
	}
	return nil
}

// Prepare reconciles the rubric by question index and registers new submissions.
// Reopening a batch retains existing scores and feedback, including zero scores.
func (s *Store) Prepare(ctx context.Context, hw grader.Homework, submissions []grader.Submission) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		hw, err := resolveHomeworkClass(ctx, tx, hw)
		if err != nil {
			return err
		}
		return prepare(ctx, tx, hw, submissions)
	})
}

func (s *Store) UpdateHomework(ctx context.Context, previous, revised grader.Homework) error {
	if previous.ID != revised.ID {
		return errors.New("keep the ID of a saved homework")
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := checkCurrentHomework(ctx, tx, previous); err != nil {
			return err
		}
		revised, err := resolveHomeworkClass(ctx, tx, revised)
		if err != nil {
			return err
		}
		if revised.GradebookID() != previous.GradebookID() || previous.ClassID != 0 && revised.ClassID != previous.ClassID {
			return errors.New("keep the class of a saved homework")
		}
		return prepare(ctx, tx, revised, nil)
	})
}

func (s *Store) CreateHomework(ctx context.Context, hw grader.Homework, workspace string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		hw, err := resolveHomeworkClass(ctx, tx, hw)
		if err != nil {
			return err
		}
		hwID := hw.GradebookID()
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM homeworks WHERE id=?)", hwID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return errors.New("this homework ID is already in use; choose another ID")
		}
		if err := prepare(ctx, tx, hw, nil); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO workspace_specs(workspace,homework_id) VALUES(?,?)", workspace, hwID)
		return err
	})
}

const homeworkStudents = `SELECT g.student_id FROM graded_questions g JOIN questions q ON q.id=g.question_id WHERE q.homework_id=?
	UNION SELECT student_id FROM usage WHERE homework_id=?
	UNION SELECT student_id FROM homework_feedback WHERE homework_id=?`

func prepare(ctx context.Context, tx *sql.Tx, hw grader.Homework, submissions []grader.Submission) error {
	if err := hw.Validate(); err != nil {
		return err
	}
	hwID := hw.GradebookID()
	if err := checkHomeworkDeletion(ctx, tx, hwID); err != nil {
		return err
	}
	spec, err := json.Marshal(hw)
	if err != nil {
		return err
	}
	roster := make([]grader.Student, 0, len(submissions))
	if !hw.GroupWork {
		for _, sub := range submissions {
			roster = append(roster, sub.Student)
		}
	}
	students, err := json.Marshal(roster)
	if err != nil {
		return err
	}

	if err := protectGradedQuestions(ctx, tx, hw); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO homeworks(id,title,description,total_points,spec) VALUES(?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET title=excluded.title,description=excluded.description,total_points=excluded.total_points,spec=excluded.spec`,
		hwID, hw.Title, hw.Description, hw.TotalPoints, string(spec)); err != nil {
		return err
	}
	if hw.ClassID != 0 {
		if err := linkClass(ctx, tx, hwID, hw.ClassID, nil); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO questions(homework_id,"index",title,possible_score)
			SELECT ?,key,json_extract(value,'$.title'),json_extract(value,'$.totalPoints') FROM json_each(?, '$.questions') WHERE true
			ON CONFLICT(homework_id,"index") DO UPDATE SET title=excluded.title, possible_score=excluded.possible_score`,
		hwID, string(spec)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO students(student_id,name)
			SELECT json_extract(value,'$.studentId'),json_extract(value,'$.name') FROM json_each(?) WHERE true
			ON CONFLICT(student_id) DO UPDATE SET name=excluded.name`, string(students)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `WITH enrolled AS (`+homeworkStudents+`
			UNION SELECT json_extract(value,'$.studentId') FROM json_each(?))
			INSERT INTO graded_questions(student_id,question_id)
			SELECT enrolled.student_id,q.id FROM enrolled CROSS JOIN questions q WHERE q.homework_id=? AND q."index"<?
			ON CONFLICT(student_id,question_id) DO NOTHING`, hwID, hwID, hwID, string(students), hwID, len(hw.Questions)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM questions WHERE homework_id=? AND "index">=?`, hwID, len(hw.Questions))
	return err
}

// The old schema identifies questions by position. Updating a graded position
// in place would silently move its score to another question, while deleting it
// would cascade into both grades and contract records. Check before changing it.
func protectGradedQuestions(ctx context.Context, tx *sql.Tx, hw grader.Homework) error {
	rows, err := tx.QueryContext(ctx, `SELECT q."index", q.title, q.possible_score,
		json_extract(h.spec, '$.questions[' || q."index" || ']')
		FROM questions q JOIN homeworks h ON h.id=q.homework_id
		WHERE q.homework_id=? AND EXISTS (
			SELECT 1 FROM graded_questions g WHERE g.question_id=q.id AND
			(g.graded_at IS NOT NULL OR g.score<>0 OR coalesce(g.feedback,'')<>'' OR
			 EXISTS (SELECT 1 FROM contracts c WHERE c.graded_question_id=g.id))
		)`, hw.GradebookID())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var index int
		var title string
		var points float64
		var raw sql.NullString
		if err := rows.Scan(&index, &title, &points, &raw); err != nil {
			return err
		}
		conflict := fmt.Errorf("Q%d has stored grading data; use a new homework ID for the revised rubric", index+1)
		if index < 0 || index >= len(hw.Questions) || !raw.Valid {
			return conflict
		}
		q := hw.Questions[index]
		if q.Title != title || q.TotalPoints != points {
			return conflict
		}
		var old grader.Question
		if err := json.Unmarshal([]byte(raw.String), &old); err != nil {
			return err
		}
		if !equalJSON(old, q) {
			return conflict
		}
	}
	return rows.Err()
}

// Canonical serialization treats optional empty slices the same as absent ones
// when comparing Go inputs with a homework saved by the TypeScript app.
func equalJSON(a, b any) bool {
	left, errLeft := json.Marshal(a)
	right, errRight := json.Marshal(b)
	return errLeft == nil && errRight == nil && bytes.Equal(left, right)
}

func checkCurrentHomework(ctx context.Context, tx *sql.Tx, hw grader.Homework) error {
	var raw string
	var deleted bool
	var classID int64
	if err := tx.QueryRowContext(ctx, `SELECT h.spec,h.is_deleted,coalesce(c.class_id,0) FROM homeworks h
		LEFT JOIN homework_classes c ON c.homework_id=h.id WHERE h.id=?`, hw.GradebookID()).Scan(&raw, &deleted, &classID); err != nil {
		return err
	}
	if deleted {
		return errHomeworkDeleted
	}
	if classID != 0 && hw.ClassID != 0 && hw.ClassID != classID {
		return errors.New("the class changed; reopen the homework")
	}
	var saved grader.Homework
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return err
	}
	// Class metadata is authoritative in the offering. Older records can gain
	// an ownership link without rewriting the originally stored rubric.
	saved.CourseNumber, saved.Term, saved.Year = "", "", 0
	hw.CourseNumber, hw.Term, hw.Year = "", "", 0
	if !equalJSON(saved, hw) {
		return errors.New("rubric changed, reload the homework")
	}
	return nil
}

func (s *Store) Save(ctx context.Context, hw grader.Homework, student grader.Student, result grader.Result) error {
	if hw.GroupWork {
		return errors.New("save the individual results from a group hand-in together")
	}
	if err := result.Validate(hw); err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		hw, err := resolveHomeworkClass(ctx, tx, hw)
		if err != nil {
			return err
		}
		// A batch can be reopened with a revised rubric during an agent turn.
		if err := checkCurrentHomework(ctx, tx, hw); err != nil {
			return err
		}
		var group string
		err = tx.QueryRowContext(ctx, "SELECT filename FROM group_submission_members WHERE homework_id=? AND student_id=?", hw.GradebookID(), student.ID).Scan(&group)
		if err == nil {
			return fmt.Errorf("this student was graded with %q; regrade the shared hand-in in group mode", group)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := saveAssessment(ctx, tx, hw, student.ID, result.Grades, result.Feedback); err != nil {
			return err
		}
		return saveUsage(ctx, tx, hw.GradebookID(), student.ID, result.Usage)
	})
}

// SaveQuestionGrade stores one question's score and feedback while an agent is
// still grading, so finished questions survive a canceled or failed turn.
func (s *Store) SaveQuestionGrade(ctx context.Context, hw grader.Homework, student grader.Student, g grader.Grade) (err error) {
	defer s.redact(&err)
	if hw.GroupWork {
		return errors.New("save the individual results from a group hand-in together")
	}
	if g.Index < 0 || g.Index >= len(hw.Questions) || math.IsNaN(g.Score) || math.IsInf(g.Score, 0) || g.Score < 0 || g.Score > hw.Questions[g.Index].TotalPoints {
		return errors.New("invalid question grade")
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		hw, err := resolveHomeworkClass(ctx, tx, hw)
		if err != nil {
			return err
		}
		if err := checkCurrentHomework(ctx, tx, hw); err != nil {
			return err
		}
		var group string
		err = tx.QueryRowContext(ctx, "SELECT filename FROM group_submission_members WHERE homework_id=? AND student_id=?", hw.GradebookID(), student.ID).Scan(&group)
		if err == nil {
			return fmt.Errorf("this student was graded with %q; regrade the shared hand-in in group mode", group)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		grade, err := json.Marshal(g)
		if err != nil {
			return err
		}
		rows, err := tx.ExecContext(ctx, `UPDATE graded_questions SET score=?,feedback=?,pdf_annotation=json_extract(?,'$.annotations'),graded_at=unixepoch()
			WHERE student_id=? AND question_id IN (SELECT id FROM questions WHERE homework_id=? AND "index"=?)`,
			g.Score, g.Feedback, string(grade), student.ID, hw.GradebookID(), g.Index)
		if err != nil {
			return err
		}
		if n, err := rows.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return errors.New("student has not been prepared for this rubric")
		}
		return nil
	})
}

func saveAssessment(ctx context.Context, tx *sql.Tx, hw grader.Homework, studentID string, scores []grader.Grade, feedback string) error {
	grades, err := json.Marshal(scores)
	if err != nil {
		return err
	}
	rows, err := tx.ExecContext(ctx, `UPDATE graded_questions AS g SET score=json_extract(entry.value,'$.score'),
			feedback=json_extract(entry.value,'$.feedback'),pdf_annotation=json_extract(entry.value,'$.annotations'),graded_at=unixepoch()
			FROM questions q, json_each(?) entry
			WHERE g.student_id=? AND g.question_id=q.id AND q.homework_id=? AND q."index"=json_extract(entry.value,'$.index')`,
		string(grades), studentID, hw.GradebookID())
	if err != nil {
		return err
	}
	n, err := rows.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(len(hw.Questions)) {
		return errors.New("student has not been prepared for this rubric")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO homework_feedback(student_id,homework_id,feedback) VALUES(?,?,?)
			ON CONFLICT(student_id,homework_id) DO UPDATE SET feedback=excluded.feedback,created_at=unixepoch()`, studentID, hw.GradebookID(), feedback)
	return err
}

func saveUsage(ctx context.Context, tx *sql.Tx, hwID, studentID string, u grader.Usage) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO usage(student_id,homework_id,model,input_tokens,output_tokens,cache_read_tokens,cache_creation_tokens,total_cost_usd)
			VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(student_id,homework_id) DO UPDATE SET model=excluded.model,input_tokens=excluded.input_tokens,
			output_tokens=excluded.output_tokens,cache_read_tokens=excluded.cache_read_tokens,cache_creation_tokens=excluded.cache_creation_tokens,
			total_cost_usd=excluded.total_cost_usd,created_at=unixepoch()`, studentID, hwID, u.Model, u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheCreationTokens, u.TotalCostUSD)
	return err
}

func (s *Store) Homeworks(ctx context.Context) (result []grader.Homework, err error) {
	defer s.redact(&err)
	return readHomeworks(ctx, s.db, `SELECT `+homeworkColumns+` FROM homeworks h `+homeworkClassJoins+`
		WHERE h.is_deleted=0 ORDER BY coalesce(h.display_title,h.title) COLLATE NOCASE,h.id`)
}

func (s *Store) WorkspaceSpecs(ctx context.Context, workspace string) (result []grader.Homework, err error) {
	defer s.redact(&err)
	return readHomeworks(ctx, s.db, `SELECT `+homeworkColumns+` FROM workspace_specs w
		JOIN homeworks h ON h.id=w.homework_id `+homeworkClassJoins+`
		WHERE w.workspace=? AND h.is_deleted=0 ORDER BY h.title COLLATE NOCASE,h.id`, workspace)
}

func readHomeworks(ctx context.Context, db reader, query string, args ...any) (result []grader.Homework, err error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var id, raw, title, number, term string
		var classID int64
		var year int
		if err := rows.Scan(&id, &raw, &title, &classID, &number, &term, &year); err != nil {
			return nil, err
		}
		var hw grader.Homework
		if err := json.Unmarshal([]byte(raw), &hw); err != nil {
			return nil, fmt.Errorf("read stored homework: %w", err)
		}
		if title != hw.Title {
			hw.DisplayTitle = title
		}
		hw.RecordID, hw.ClassID = id, classID
		if year != 0 {
			hw.CourseNumber, hw.Term, hw.Year = number, term, year
		}
		result = append(result, hw)
	}
	return result, rows.Err()
}

func (s *Store) Records(ctx context.Context, hwID string) (result []grader.Record, err error) {
	defer s.redact(&err)
	return records(ctx, s.db, hwID)
}

func (s *Store) StudentRecords(ctx context.Context, hwID, studentID string) (result []grader.Record, err error) {
	defer s.redact(&err)
	if studentID == "" {
		return nil, errors.New("choose a student ID")
	}
	return readRecords(ctx, s.db, hwID, studentID)
}

func records(ctx context.Context, db reader, hwID string) ([]grader.Record, error) {
	return readRecords(ctx, db, hwID, "")
}

func readRecords(ctx context.Context, db reader, hwID, studentID string) (result []grader.Record, err error) {
	rows, err := db.QueryContext(ctx, `WITH q AS (SELECT * FROM questions WHERE homework_id=?),
		roster AS (SELECT student_id FROM graded_questions JOIN q ON q.id=question_id
			UNION SELECT student_id FROM usage WHERE homework_id=?
			UNION SELECT student_id FROM homework_feedback WHERE homework_id=?),
		marked AS (SELECT g.student_id,q."index" AS idx,g.score,g.feedback,g.pdf_annotation,
			count(g.graded_at) OVER (PARTITION BY g.student_id) AS completed
			FROM graded_questions g JOIN q ON g.question_id=q.id
			WHERE g.graded_at IS NOT NULL OR g.score<>0 OR coalesce(g.feedback,'')<>'')
		SELECT s.student_id,coalesce(profile.name,member.name,s.name) AS display_name,
			coalesce(profile.first_name,''),coalesce(profile.last_name,''),coalesce(profile.email,''),
			marked.idx,marked.score,coalesce(marked.feedback,''),coalesce(marked.pdf_annotation,''),
			coalesce(f.feedback,''), coalesce(u.model,''),coalesce(u.input_tokens,0),coalesce(u.output_tokens,0),
			coalesce(u.cache_read_tokens,0),coalesce(u.cache_creation_tokens,0),coalesce(u.total_cost_usd,0), coalesce(marked.completed,0)>0 AND marked.completed=(SELECT count(*) FROM q),u.id IS NOT NULL,
			coalesce(gm.submission_key,''),coalesce(gm.filename,''),coalesce(gm.evidence,'')
		FROM roster JOIN students s USING(student_id)
			JOIN homeworks h ON h.id=? AND h.is_deleted=0
			LEFT JOIN homework_roster_matches match ON match.homework_id=? AND match.student_id=s.student_id
			LEFT JOIN class_members member ON member.class_id=match.class_id AND member.position=match.position
			LEFT JOIN student_id_redirects redirect ON redirect.previous_id=s.student_id
			LEFT JOIN student_profiles profile ON profile.student_id=coalesce(nullif(member.student_id,''),redirect.student_id,s.student_id)
			LEFT JOIN marked ON marked.student_id=s.student_id
			LEFT JOIN homework_feedback f ON f.student_id=s.student_id AND f.homework_id=?
			LEFT JOIN usage u ON u.student_id=s.student_id AND u.homework_id=?
			LEFT JOIN group_submission_members gm ON gm.student_id=s.student_id AND gm.homework_id=?
		WHERE (?='' OR coalesce(nullif(member.student_id,''),redirect.student_id,s.student_id)=?)
		ORDER BY display_name COLLATE NOCASE,s.student_id,marked.idx`, hwID, hwID, hwID, hwID, hwID, hwID, hwID, hwID, studentID, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var r grader.Record
		var index sql.NullInt64
		var score sql.NullFloat64
		var feedback, annotation string
		if err := rows.Scan(&r.Student.ID, &r.Student.Name, &r.Student.FirstName, &r.Student.LastName, &r.Student.Email, &index, &score, &feedback, &annotation, &r.Feedback, &r.Usage.Model, &r.Usage.InputTokens, &r.Usage.OutputTokens,
			&r.Usage.CacheReadTokens, &r.Usage.CacheCreationTokens, &r.Usage.TotalCostUSD, &r.Complete, &r.HasUsage,
			&r.GroupKey, &r.GroupFile, &r.MemberEvidence); err != nil {
			return nil, err
		}
		if len(result) == 0 || result[len(result)-1].Student.ID != r.Student.ID {
			result = append(result, r)
		}
		rec := &result[len(result)-1]
		if index.Valid {
			g := grader.Grade{Index: int(index.Int64), Score: score.Float64, Feedback: feedback}
			if annotation != "" {
				if err := json.Unmarshal([]byte(annotation), &g.Annotations); err != nil {
					return nil, err
				}
			}
			rec.Grades = append(rec.Grades, g)
		}
	}
	return result, rows.Err()
}

func (s *Store) UpdateScore(ctx context.Context, hwID, studentID string, index int, score float64) (err error) {
	defer s.redact(&err)
	if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 {
		return errors.New("invalid score")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE graded_questions SET score=?,graded_at=unixepoch()
		WHERE student_id=? AND question_id IN (SELECT q.id FROM questions q JOIN homeworks h ON h.id=q.homework_id
			WHERE h.id=? AND h.is_deleted=0 AND q."index"=? AND q.possible_score>=?)`,
		score, studentID, hwID, index, score)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("question unavailable or score exceeds its maximum")
	}
	return nil
}

func (s *Store) UpdateAnnotations(ctx context.Context, hwID, studentID string, index int, annotations grader.PDFAnnotations) (err error) {
	defer s.redact(&err)
	data, err := json.Marshal(annotations)
	if err != nil {
		return err
	}
	row, err := s.db.ExecContext(ctx, `UPDATE graded_questions AS g SET pdf_annotation=nullif(?,'null')
		WHERE g.student_id=? AND (g.graded_at IS NOT NULL OR g.score<>0 OR coalesce(g.feedback,'')<>'')
		AND g.question_id IN (SELECT q.id FROM questions q JOIN homeworks h ON h.id=q.homework_id
		WHERE h.id=? AND h.is_deleted=0 AND q."index"=?)`, string(data), studentID, hwID, index)
	if err != nil {
		return err
	}
	n, err := row.RowsAffected()
	if err == nil && n == 0 {
		return errors.New("this question has no saved grade")
	}
	return err
}
