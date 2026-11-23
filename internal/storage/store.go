// Package storage persists grades using the original SQLite schema, locally or on Turso.
package storage

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"strings"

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
		db = sql.OpenDB(connector)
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
	if *err != nil && s.authToken != "" && strings.Contains((*err).Error(), s.authToken) {
		*err = errors.New(strings.ReplaceAll((*err).Error(), s.authToken, "[redacted]"))
	}
}

func (s *Store) Close() (err error) {
	defer s.redact(&err)
	return s.db.Close()
}

func (s *Store) transaction(ctx context.Context, run func(*sql.Tx) error) (err error) {
	defer s.redact(&err)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := run(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Prepare reconciles the rubric by question index and registers new submissions.
// Reopening a batch retains existing scores and feedback, including zero scores.
func (s *Store) Prepare(ctx context.Context, hw grader.Homework, submissions []grader.Submission) error {
	if err := hw.Validate(); err != nil {
		return err
	}
	spec, err := json.Marshal(hw)
	if err != nil {
		return err
	}
	roster := make([]grader.Student, len(submissions))
	for i, sub := range submissions {
		roster[i] = sub.Student
	}
	students, err := json.Marshal(roster)
	if err != nil {
		return err
	}

	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := protectGradedQuestions(ctx, tx, hw); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO homeworks(id,title,description,total_points,spec) VALUES(?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET title=excluded.title,description=excluded.description,total_points=excluded.total_points,spec=excluded.spec`,
			hw.ID, hw.Title, hw.Description, hw.TotalPoints, string(spec)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO questions(homework_id,"index",title,possible_score)
			SELECT ?,key,json_extract(value,'$.title'),json_extract(value,'$.totalPoints') FROM json_each(?, '$.questions') WHERE true
			ON CONFLICT(homework_id,"index") DO UPDATE SET title=excluded.title, possible_score=excluded.possible_score`,
			hw.ID, string(spec)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM questions WHERE homework_id=? AND "index">=?`, hw.ID, len(hw.Questions)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO students(student_id,name)
			SELECT json_extract(value,'$.studentId'),json_extract(value,'$.name') FROM json_each(?) WHERE true
			ON CONFLICT(student_id) DO UPDATE SET name=excluded.name`, string(students)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO graded_questions(student_id,question_id)
			SELECT json_extract(entry.value,'$.studentId'),q.id FROM json_each(?) entry CROSS JOIN questions q WHERE q.homework_id=?
			ON CONFLICT(student_id,question_id) DO NOTHING`, string(students), hw.ID)
		return err
	})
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
		)`, hw.ID)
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

func (s *Store) Save(ctx context.Context, hw grader.Homework, student grader.Student, result grader.Result) error {
	if err := result.Validate(hw); err != nil {
		return err
	}
	grades, err := json.Marshal(result.Grades)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		// A batch can be reopened with a revised rubric during an agent turn.
		var raw string
		if err := tx.QueryRowContext(ctx, "SELECT spec FROM homeworks WHERE id=?", hw.ID).Scan(&raw); err != nil {
			return err
		}
		var saved grader.Homework
		if err := json.Unmarshal([]byte(raw), &saved); err != nil {
			return err
		}
		if !equalJSON(saved, hw) {
			return errors.New("rubric changed during grading, reload the homework")
		}
		rows, err := tx.ExecContext(ctx, `UPDATE graded_questions AS g SET score=json_extract(entry.value,'$.score'),
			feedback=json_extract(entry.value,'$.feedback'),graded_at=unixepoch()
			FROM questions q, json_each(?) entry
			WHERE g.student_id=? AND g.question_id=q.id AND q.homework_id=? AND q."index"=json_extract(entry.value,'$.index')`,
			string(grades), student.ID, hw.ID)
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO homework_feedback(student_id,homework_id,feedback) VALUES(?,?,?)
			ON CONFLICT(student_id,homework_id) DO UPDATE SET feedback=excluded.feedback,created_at=unixepoch()`, student.ID, hw.ID, result.Feedback); err != nil {
			return err
		}
		u := result.Usage
		_, err = tx.ExecContext(ctx, `INSERT INTO usage(student_id,homework_id,model,input_tokens,output_tokens,cache_read_tokens,cache_creation_tokens,total_cost_usd)
			VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(student_id,homework_id) DO UPDATE SET model=excluded.model,input_tokens=excluded.input_tokens,
			output_tokens=excluded.output_tokens,cache_read_tokens=excluded.cache_read_tokens,cache_creation_tokens=excluded.cache_creation_tokens,
			total_cost_usd=excluded.total_cost_usd,created_at=unixepoch()`, student.ID, hw.ID, u.Model, u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheCreationTokens, u.TotalCostUSD)
		return err
	})
}

func (s *Store) Homeworks(ctx context.Context) (result []grader.Homework, err error) {
	defer s.redact(&err)
	rows, err := s.db.QueryContext(ctx, "SELECT spec FROM homeworks ORDER BY title COLLATE NOCASE,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var hw grader.Homework
		if err := json.Unmarshal([]byte(raw), &hw); err != nil {
			return nil, fmt.Errorf("read stored homework: %w", err)
		}
		result = append(result, hw)
	}
	return result, rows.Err()
}

func (s *Store) Records(ctx context.Context, hwID string) (result []grader.Record, err error) {
	defer s.redact(&err)
	rows, err := s.db.QueryContext(ctx, `WITH q AS (SELECT * FROM questions WHERE homework_id=?),
		roster AS (SELECT student_id FROM graded_questions JOIN q ON q.id=question_id
			UNION SELECT student_id FROM usage WHERE homework_id=?
			UNION SELECT student_id FROM homework_feedback WHERE homework_id=?),
		marked AS (SELECT g.student_id,q."index" AS idx,g.score,g.feedback,
			count(g.graded_at) OVER (PARTITION BY g.student_id) AS completed
			FROM graded_questions g JOIN q ON g.question_id=q.id
			WHERE g.graded_at IS NOT NULL OR g.score<>0 OR coalesce(g.feedback,'')<>'')
		SELECT s.student_id,s.name,marked.idx,marked.score,coalesce(marked.feedback,''),
			coalesce(f.feedback,''), coalesce(u.model,''),coalesce(u.input_tokens,0),coalesce(u.output_tokens,0),
			coalesce(u.cache_read_tokens,0),coalesce(u.cache_creation_tokens,0),coalesce(u.total_cost_usd,0), coalesce(marked.completed,0)>0 AND marked.completed=(SELECT count(*) FROM q),u.id IS NOT NULL
		FROM roster JOIN students s USING(student_id)
			LEFT JOIN marked ON marked.student_id=s.student_id
			LEFT JOIN homework_feedback f ON f.student_id=s.student_id AND f.homework_id=?
			LEFT JOIN usage u ON u.student_id=s.student_id AND u.homework_id=?
		ORDER BY s.name COLLATE NOCASE,s.student_id,marked.idx`, hwID, hwID, hwID, hwID, hwID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var r grader.Record
		var index sql.NullInt64
		var score sql.NullFloat64
		var feedback string
		if err := rows.Scan(&r.Student.ID, &r.Student.Name, &index, &score, &feedback, &r.Feedback, &r.Usage.Model, &r.Usage.InputTokens, &r.Usage.OutputTokens,
			&r.Usage.CacheReadTokens, &r.Usage.CacheCreationTokens, &r.Usage.TotalCostUSD, &r.Complete, &r.HasUsage); err != nil {
			return nil, err
		}
		if len(result) == 0 || result[len(result)-1].Student.ID != r.Student.ID {
			result = append(result, r)
		}
		rec := &result[len(result)-1]
		if index.Valid {
			rec.Grades = append(rec.Grades, grader.Grade{Index: int(index.Int64), Score: score.Float64, Feedback: feedback})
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
		WHERE student_id=? AND question_id IN (SELECT id FROM questions WHERE homework_id=? AND "index"=? AND possible_score>=?)`,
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
