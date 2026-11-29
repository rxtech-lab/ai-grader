package storage

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
)

// Both database/sql connections and transactions use the same dialect helpers.
type executor interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type queries struct {
	executor executor
	postgres bool
}

type reader = *queries

func (s *Store) queries() *queries { return &queries{executor: s.db, postgres: s.postgres} }

func (q *queries) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return q.executor.QueryContext(ctx, q.bind(query), args...)
}
func (q *queries) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return q.executor.QueryRowContext(ctx, q.bind(query), args...)
}
func (q *queries) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return q.executor.ExecContext(ctx, q.bind(query), args...)
}

// Identifiers and literal SQL fragments in these helpers come exclusively from
// the gradebook queries. Teacher and student data are always bound arguments.
func (q *queries) json(expr string) string {
	if q.postgres {
		return "CAST(" + expr + " AS jsonb)"
	}
	return expr
}
func (q *queries) arrayRows(expr, alias string) string {
	if q.postgres {
		return "(SELECT ordinal-1 AS key,value FROM jsonb_array_elements(" + q.json(expr) + ") WITH ORDINALITY AS entries(value,ordinal)) AS " + alias
	}
	return "json_each(" + expr + ") AS " + alias
}
func (q *queries) objectRows(expr, alias string) string {
	if q.postgres {
		return "jsonb_each_text(" + q.json(expr) + ") AS " + alias
	}
	return "json_each(" + expr + ") AS " + alias
}

func (q *queries) bind(query string) string {
	if !q.postgres {
		return query
	}
	query = strings.ReplaceAll(query, "unixepoch()", "CAST(EXTRACT(EPOCH FROM CURRENT_TIMESTAMP) AS bigint)")
	var b strings.Builder
	index := 0
	var quote byte
	for i := 0; i < len(query); i++ {
		c := query[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == quote {
				if i+1 < len(query) && query[i+1] == quote {
					b.WriteByte(quote)
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			b.WriteByte(c)
		case '?':
			start := i + 1
			for i+1 < len(query) && query[i+1] >= '0' && query[i+1] <= '9' {
				i++
			}
			b.WriteByte('$')
			if i+1 == start {
				index++
				b.WriteString(strconv.Itoa(index))
			} else {
				n := query[start : i+1]
				number, _ := strconv.Atoi(n)
				index = max(index, number)
				b.WriteString(n)
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
