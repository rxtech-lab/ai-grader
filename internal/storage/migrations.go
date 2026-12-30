package storage

import (
	"context"
	"crypto/rand"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/sirily11/ai-grader/internal/vault"
)

const currentVersion = 9
const probeTimeout = 8 * time.Second

// ProbeResult describes the database schema and any migrations needed for activation.
type ProbeResult struct {
	Kind      string `json:"kind"`
	Version   int    `json:"version"`
	Classes   int    `json:"classes"`
	Students  int    `json:"students"`
	Homeworks int    `json:"homeworks"`
	Grades    int    `json:"grades"`
	Missing   bool   `json:"missing,omitempty"`
}

type relation struct {
	table   bool
	columns map[string]bool
	primary map[string]bool
}
type catalog map[string]*relation

// The original Bun schema predates schema versioning. Check every legacy
// table and its columns before treating an unversioned database as a gradebook.
var legacyColumns = map[string]string{
	"homeworks":         "id title description total_points spec created_at",
	"students":          "student_id name",
	"questions":         "id homework_id index title possible_score",
	"graded_questions":  "id student_id question_id score feedback graded_at",
	"contracts":         "id graded_question_id address abi deployed_at",
	"homework_feedback": "id homework_id student_id feedback created_at",
	"usage":             "id homework_id student_id input_tokens output_tokens cache_read_tokens cache_creation_tokens total_cost_usd model created_at",
}
var managedColumns = map[string]string{
	"grade_adjustments":       "homework_id student_id points reason",
	"deleted_enrollments":     "id class_id position deleted_at",
	"group_display_names":     "homework_id submission_key name",
	"class_student_overrides": "class_id position name first_name last_name email",
	"deleted_submissions":     "id homework_id student_id name deleted_at",
	"submission_files":        "homework_id student_id paths",
	"gradebook_identity":      "singleton id", "annotation_receipts": "operation_id fingerprint result",
	"workspace_specs": "workspace homework_id", "classes": "id name",
	"class_offerings":  "class_id course_number term year display_name",
	"student_profiles": "student_id name first_name last_name email", "deleted_students": "student_id name deleted_at",
	"student_id_redirects": "previous_id student_id", "class_members": "class_id position student_id name",
	"homework_classes": "homework_id class_id", "homework_roster_matches": "homework_id class_id student_id position",
	"group_submission_members": "homework_id student_id submission_key filename evidence", "saved_exports": "id name plan",
	"deleted_annotations": "id grade_id annotation homework_id student_id deleted_at", "grader_migrations": "version applied_at",
}

func inspectCatalog(ctx context.Context, q *queries) (catalog, error) {
	query := `SELECT s.name,s.type='table',coalesce(c.name,''),coalesce(c.pk>0,false) FROM sqlite_schema s
		LEFT JOIN pragma_table_info(s.name) c ON true
		WHERE s.type IN ('table','view') AND substr(s.name,1,7)<>'sqlite_' AND s.name<>'libsql_wasm_func_table'`
	if q.postgres {
		query = `SELECT r.relname,r.relkind IN ('r','p'),coalesce(a.attname,''),EXISTS (
				SELECT 1 FROM pg_catalog.pg_index i WHERE i.indrelid=r.oid AND i.indisprimary AND a.attnum=ANY(i.indkey))
			FROM pg_catalog.pg_class r JOIN pg_catalog.pg_namespace n ON n.oid=r.relnamespace
			LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid=r.oid AND a.attnum>0 AND NOT a.attisdropped
			WHERE n.nspname=current_schema() AND r.relkind IN ('r','p','v','m','S','f')`
	}
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	c := catalog{}
	for rows.Next() {
		var name, col string
		var table, primary bool
		if err := rows.Scan(&name, &table, &col, &primary); err != nil {
			return nil, err
		}
		if c[name] == nil {
			c[name] = &relation{table: table, columns: map[string]bool{}, primary: map[string]bool{}}
		}
		c[name].columns[col] = true
		if primary {
			c[name].primary[col] = true
		}
	}
	return c, rows.Err()
}

func (c catalog) has(table, cols string) bool {
	r := c[table]
	if r == nil || !r.table {
		return false
	}
	for name := range strings.FieldsSeq(cols) {
		if !r.columns[name] {
			return false
		}
	}
	return true
}

func classify(ctx context.Context, q *queries, c catalog) (ProbeResult, error) {
	out := ProbeResult{Kind: "empty"}
	if len(c) == 0 {
		if q.postgres {
			// A namespace containing only routines, types or other catalog
			// objects is still in use and cannot be offered as empty.
			var occupied bool
			if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_depend
				WHERE refclassid='pg_catalog.pg_namespace'::regclass AND refobjid=to_regnamespace(current_schema()))`).Scan(&occupied); err != nil {
				return out, err
			}
			if occupied {
				out.Kind = "unrelated"
			}
		}
		return out, nil
	}
	out.Kind = "unrelated"
	for table, cols := range legacyColumns {
		id := "id"
		if table == "students" {
			id = "student_id"
		}
		if !c.has(table, cols) || len(c[table].primary) != 1 || !c[table].primary[id] {
			return out, nil
		}
	}
	for table, cols := range managedColumns {
		if c[table] != nil && !c.has(table, cols) {
			return out, nil
		}
	}
	if c["grader_migrations"] != nil {
		if !c["grader_migrations"].primary["version"] || len(c["grader_migrations"].primary) != 1 {
			return out, errors.New("gradebook migration history is inconsistent")
		}
		var count int
		var first int
		if err := q.QueryRowContext(ctx, `SELECT count(*),coalesce(min(version),0),coalesce(max(version),0) FROM grader_migrations`).Scan(&count, &first, &out.Version); err != nil {
			return out, err
		}
		if out.Version > currentVersion {
			return out, errors.New("this gradebook requires a newer Grader version")
		}
		if first != 1 || out.Version != count {
			return out, errors.New("gradebook migration history is inconsistent")
		}
		if out.Version == currentVersion {
			for table, cols := range managedColumns {
				if !c.has(table, cols) {
					return out, errors.New("gradebook schema is incomplete")
				}
			}
			if !c.has("homeworks", "display_title is_deleted deleted_at") || !c.has("classes", "deleted_at") || !c.has("graded_questions", "pdf_annotation") ||
				!c.has("group_submission_members", "group_name") {
				return out, errors.New("gradebook schema is incomplete")
			}
		}
	}
	out.Kind = "recognized"
	return out, nil
}

func pgPermissions(ctx context.Context, q *queries, result ProbeResult) (bool, error) {
	var allowed bool
	if result.Kind == "empty" {
		err := q.QueryRowContext(ctx, `SELECT current_setting('transaction_read_only')='off'
			AND coalesce(has_schema_privilege(current_schema(),'CREATE'),false)`).Scan(&allowed)
		return allowed, err
	}
	// Include only gradebook relations. An unrelated audit table can have its
	// own ACLs without restricting this gradebook.
	tables := []string{}
	for name := range legacyColumns {
		tables = append(tables, "'"+name+"'")
	}
	for name := range managedColumns {
		if name != "grader_migrations" {
			tables = append(tables, "'"+name+"'")
		}
	}
	query := `SELECT current_setting('transaction_read_only')='off' AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_class r JOIN pg_catalog.pg_namespace n ON n.oid=r.relnamespace
		WHERE n.nspname=current_schema() AND r.relkind IN ('r','p') AND r.relname IN (` + strings.Join(tables, ",") + `) AND NOT
		(has_table_privilege(r.oid, 'SELECT') AND has_table_privilege(r.oid,'INSERT') AND has_table_privilege(r.oid,'UPDATE') AND has_table_privilege(r.oid,'DELETE')))`
	if result.Version < currentVersion {
		// Creating indexes and adding columns to legacy tables requires
		// ownership or membership in their owning role.
		query += ` AND has_schema_privilege(current_schema(),'CREATE') AND NOT EXISTS (
			SELECT 1 FROM pg_catalog.pg_class r JOIN pg_catalog.pg_namespace n ON n.oid=r.relnamespace
			WHERE n.nspname=current_schema() AND r.relkind IN ('r','p') AND r.relname IN (` + strings.Join(tables, ",") + `)
			AND NOT pg_has_role(r.relowner,'USAGE'))`
	}
	err := q.QueryRowContext(ctx, query).Scan(&allowed)
	return allowed, err
}

// Probe performs catalog reads on a disposable connection. A missing SQLite
// destination is checked using directory metadata without opening the file.
func Probe(ctx context.Context, p vault.Profile) (ProbeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if p.Kind == "sqlite" {
		path, err := SQLitePath(p.Location)
		if err != nil {
			return ProbeResult{}, err
		}
		missing, writable, err := inspectPath(path)
		if err != nil {
			return ProbeResult{}, err
		}
		if !writable {
			return ProbeResult{Kind: "permissions", Missing: missing}, nil
		}
		if missing {
			return ProbeResult{Kind: "empty", Missing: true}, nil
		}
	}
	s, err := connect(ctx, p, true)
	if err != nil {
		if permissionError(err) {
			return ProbeResult{Kind: "permissions"}, nil
		}
		return ProbeResult{}, contextError(ctx, err)
	}
	defer s.Close()
	if s.readOnlyToken {
		return ProbeResult{Kind: "permissions"}, nil
	}
	q := s.queries()
	result, err := probeExisting(ctx, q)
	if err != nil {
		s.redact(&err)
		if permissionError(err) {
			return ProbeResult{Kind: "permissions"}, nil
		}
		return ProbeResult{}, contextError(ctx, err)
	}
	return result, nil
}

func probeExisting(ctx context.Context, q *queries) (ProbeResult, error) {
	c, err := inspectCatalog(ctx, q)
	if err != nil {
		return ProbeResult{}, err
	}
	r, err := classify(ctx, q, c)
	if err != nil || r.Kind == "unrelated" {
		return r, err
	}
	if q.postgres {
		allowed, err := pgPermissions(ctx, q, r)
		if err != nil {
			return r, err
		}
		if !allowed {
			r.Kind = "permissions"
			return r, nil
		}
	}
	if r.Kind == "recognized" {
		classes := "0"
		if c["classes"] != nil {
			classes = "(SELECT count(*) FROM classes)"
		}
		students := "SELECT student_id FROM students"
		if c["student_profiles"] != nil {
			students += " UNION SELECT student_id FROM student_profiles"
		}
		query := `SELECT ` + classes + `,(SELECT count(*) FROM (` + students + `) AS identities),(SELECT count(*) FROM homeworks),
			(SELECT count(*) FROM graded_questions WHERE graded_at IS NOT NULL OR score<>0 OR coalesce(feedback,'')<>'')`
		err = q.QueryRowContext(ctx, query).Scan(&r.Classes, &r.Students, &r.Homeworks, &r.Grades)
	}
	return r, err
}

// Activate opens the selected gradebook and applies pending migrations.
func Activate(ctx context.Context, p vault.Profile, create bool) (*Store, []int, error) {
	if p.Kind == "sqlite" {
		path, err := SQLitePath(p.Location)
		if err != nil {
			return nil, nil, err
		}
		missing, writable, err := inspectPath(path)
		if err != nil {
			return nil, nil, err
		}
		if !writable {
			return nil, nil, permissionMessage()
		}
		if missing {
			if !create {
				return nil, nil, errors.New("confirm creation of the new SQLite gradebook")
			}
			f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
			if err != nil && !errors.Is(err, os.ErrExist) {
				return nil, nil, err
			}
			if err == nil {
				if err = f.Close(); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	s, err := Connect(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	versions, err := s.Migrate(ctx, create)
	if err != nil {
		s.Close()
		return nil, versions, err
	}
	return s, versions, nil
}

// Migrate obtains the database's migration lock before checking identity and
// version. The version rows and all DDL commit atomically. An interrupted
// attempt can therefore be reopened without partially applied DDL.
func (s *Store) Migrate(ctx context.Context, create bool) (versions []int, err error) {
	defer s.redact(&err)
	if s.readOnlyToken {
		return nil, permissionMessage()
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	for attempt := 1; ; attempt++ {
		versions, err = s.migrateOnce(ctx, create)
		var commit errCommit
		if errors.As(err, &commit) {
			return versions, commit.error
		}
		if !s.turso || !transient(err) {
			return versions, err
		}
		if attempt == transactionAttempts {
			return nil, fmt.Errorf("opening the Turso gradebook: %w", errConnectionLost)
		}
		select {
		case <-time.After(retryDelay(attempt)):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

type migrationStatement struct {
	sql  string
	args []any
}

func (s *Store) applyMigration(ctx context.Context, q *queries, statements []migrationStatement) error {
	if !s.turso {
		for _, stmt := range statements {
			if _, err := q.ExecContext(ctx, stmt.sql, stmt.args...); err != nil {
				return err
			}
		}
		return nil
	}

	// Keep each version to one HTTP request. libSQL exposes batch errors
	// when advancing result sets, so reserve the first result for SELECT 1.
	sql := []string{"SELECT 1"}
	var args []any
	for _, stmt := range statements {
		sql = append(sql, stmt.sql)
		args = append(args, stmt.args...)
	}
	rows, err := q.QueryContext(ctx, strings.Join(sql, ";\n"), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for range statements {
		if !rows.NextResultSet() {
			if err := rows.Err(); err != nil {
				return err
			}
			return errors.New("the Turso migration batch returned incomplete results")
		}
	}
	return rows.Close()
}

func (s *Store) migrateOnce(ctx context.Context, create bool) (versions []int, err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	q := &queries{executor: conn, postgres: s.postgres}
	begin := "BEGIN IMMEDIATE"
	if s.postgres {
		begin = "BEGIN"
	}
	if _, err = q.ExecContext(ctx, begin); err != nil {
		if transient(err) || ctx.Err() != nil {
			conn.Raw(func(any) error { return driver.ErrBadConn })
		}
		return nil, err
	}
	finished := false
	defer func() {
		if !finished {
			cleanup, stop := context.WithTimeout(context.Background(), 3*time.Second)
			defer stop()
			if _, err := q.ExecContext(cleanup, "ROLLBACK"); err != nil {
				// A connection left in a transaction must never rejoin the pool.
				conn.Raw(func(any) error { return driver.ErrBadConn })
			}
		}
	}()
	if s.postgres {
		if _, err = q.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext(current_database()),hashtext('ai-grader/' || current_schema()))`); err != nil {
			return nil, err
		}
	}
	c, err := inspectCatalog(ctx, q)
	if err != nil {
		return nil, err
	}
	target, err := classify(ctx, q, c)
	if err != nil {
		return nil, err
	}
	switch target.Kind {
	case "unrelated":
		return nil, errors.New("this database has an unrelated schema; choose another database")
	case "empty":
		if !create {
			return nil, errors.New("confirm creation of a gradebook in this empty database")
		}
	}
	if s.postgres {
		allowed, err := pgPermissions(ctx, q, target)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, permissionMessage()
		}
	}
	for version := target.Version + 1; version <= currentVersion; version++ {
		var statements []migrationStatement
		switch version {
		case 1:
			ddl := schema
			if s.postgres {
				ddl = postgresSchema
			}
			for stmt := range strings.SplitSeq(ddl, ";") {
				if stmt = strings.TrimSpace(stmt); stmt != "" {
					statements = append(statements, migrationStatement{sql: stmt})
				}
			}
			statements = append(statements, migrationStatement{sql: "CREATE TABLE grader_migrations(version INTEGER PRIMARY KEY CHECK(version>0), applied_at BIGINT NOT NULL)"})
		case 2:
			current, err := inspectCatalog(ctx, q)
			if err != nil {
				return nil, err
			}
			for _, add := range []struct{ table, col, definition string }{
				{"homeworks", "display_title", "TEXT"}, {"homeworks", "is_deleted", "INTEGER NOT NULL DEFAULT 0"},
				{"homeworks", "deleted_at", "BIGINT"}, {"classes", "deleted_at", "BIGINT"}, {"graded_questions", "pdf_annotation", "TEXT"},
			} {
				if !current.has(add.table, add.col) {
					statements = append(statements, migrationStatement{sql: "ALTER TABLE " + add.table + " ADD COLUMN " + add.col + " " + add.definition})
				}
			}
		case 3:
			statements = []migrationStatement{
				{sql: "CREATE TABLE gradebook_identity(singleton INTEGER PRIMARY KEY CHECK(singleton=1), id TEXT NOT NULL)"},
				{sql: "CREATE TABLE annotation_receipts(operation_id TEXT PRIMARY KEY, fingerprint TEXT NOT NULL, result TEXT NOT NULL)"},
				{sql: "INSERT INTO gradebook_identity(singleton,id) VALUES(1,?)", args: []any{rand.Text()}},
			}
		case 4:
			statements = []migrationStatement{{sql: `CREATE TABLE submission_files (
				homework_id TEXT NOT NULL REFERENCES homeworks(id) ON DELETE CASCADE,
				student_id TEXT NOT NULL REFERENCES students(student_id) ON DELETE CASCADE,
				paths TEXT NOT NULL, PRIMARY KEY (homework_id,student_id))`}}
		case 5:
			statements = []migrationStatement{{sql: `CREATE TABLE deleted_submissions (
				id TEXT PRIMARY KEY, homework_id TEXT NOT NULL REFERENCES homeworks(id) ON DELETE CASCADE,
				student_id TEXT NOT NULL, name TEXT NOT NULL, deleted_at BIGINT NOT NULL,
				UNIQUE(homework_id,student_id))`}}
		case 6:
			statements = []migrationStatement{{sql: `ALTER TABLE group_submission_members ADD COLUMN group_name TEXT NOT NULL DEFAULT ''`}}
		case 7:
			statements = []migrationStatement{{sql: `CREATE TABLE class_student_overrides (
				class_id BIGINT NOT NULL, position BIGINT NOT NULL,
				name TEXT, first_name TEXT, last_name TEXT, email TEXT,
				PRIMARY KEY (class_id,position),
				FOREIGN KEY (class_id,position) REFERENCES class_members(class_id,position) ON DELETE CASCADE)`}}
		case 8:
			statements = []migrationStatement{
				{sql: `CREATE TABLE deleted_enrollments (
					id TEXT PRIMARY KEY, class_id BIGINT NOT NULL, position BIGINT NOT NULL, deleted_at BIGINT NOT NULL,
					UNIQUE(class_id,position),
					FOREIGN KEY (class_id,position) REFERENCES class_members(class_id,position) ON DELETE CASCADE)`},
				{sql: `CREATE TABLE group_display_names (
					homework_id TEXT NOT NULL REFERENCES homeworks(id) ON DELETE CASCADE,
					submission_key TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY(homework_id,submission_key))`},
			}
		case 9:
			statements = []migrationStatement{{sql: `CREATE TABLE grade_adjustments (
				homework_id TEXT NOT NULL REFERENCES homeworks(id) ON DELETE CASCADE,
				student_id TEXT NOT NULL REFERENCES students(student_id) ON DELETE CASCADE,
				points DOUBLE PRECISION NOT NULL, reason TEXT NOT NULL,
				PRIMARY KEY(homework_id,student_id))`}}
		}
		statements = append(statements, migrationStatement{
			sql:  "INSERT INTO grader_migrations(version,applied_at) VALUES(?,?)",
			args: []any{version, time.Now().Unix()},
		})
		if err := s.applyMigration(ctx, q, statements); err != nil {
			return nil, fmt.Errorf("migration %d: %w", version, err)
		}
		versions = append(versions, version)
	}
	if _, err = q.ExecContext(ctx, "COMMIT"); err != nil {
		// The server may have committed before the connection was lost.
		// Discard that session and look for the receipts on a fresh one.
		conn.Raw(func(any) error { return driver.ErrBadConn })
		conn.Close()
		finished = true
		if transient(err) {
			err = errConnectionLost
		}
		if len(versions) > 0 {
			check, done := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer done()
			var visible int
			errRead := s.queries().QueryRowContext(check, "SELECT count(*) FROM grader_migrations WHERE version BETWEEN ? AND ?",
				versions[0], versions[len(versions)-1]).Scan(&visible)
			if errRead == nil && visible == len(versions) {
				return versions, errCommit{fmt.Errorf("connection lost during activation; migrations confirmed on the candidate: %w", err)}
			}
		}
		return nil, errCommit{fmt.Errorf("could not confirm migration commit; probe the candidate again: %w", err)}
	}
	finished = true
	return versions, nil
}
