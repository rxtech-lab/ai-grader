package storage

import (
	"context"

	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/roster"
)

// CourseHomework describes a homework and its grading progress for the course view.
type CourseHomework struct {
	Homework grader.Homework
	Graded   int
}

// CourseWorkspace contains the assignments and roster information for a course.
type CourseWorkspace struct {
	Class     roster.Summary
	Homeworks []CourseHomework
}

// CourseWorkspace loads the data for a course's workspace view.
func (s *Store) CourseWorkspace(ctx context.Context, classID int64) (data CourseWorkspace, err error) {
	err = s.transaction(ctx, func(tx *queries) error {
		class, err := readClass(ctx, tx, classID, "")
		if err != nil {
			return err
		}
		data = CourseWorkspace{Class: class.Summary}
		homeworks, err := classHomeworks(ctx, tx, classID)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `WITH totals AS (
			SELECT q.homework_id,count(*) AS total FROM questions q
			JOIN homework_classes c ON c.homework_id=q.homework_id AND c.class_id=?
			GROUP BY q.homework_id
		), complete AS (
			SELECT q.homework_id,g.student_id FROM graded_questions g JOIN questions q ON q.id=g.question_id
			JOIN totals t ON t.homework_id=q.homework_id WHERE g.graded_at IS NOT NULL
			AND NOT (`+studentInBin("q.homework_id", "g.student_id")+`)
			GROUP BY q.homework_id,g.student_id HAVING count(*)=max(t.total)
		) SELECT homework_id,count(*) FROM complete GROUP BY homework_id`, classID)
		if err != nil {
			return err
		}
		defer rows.Close()
		counts := make(map[string]int)
		for rows.Next() {
			var id string
			var n int
			if err := rows.Scan(&id, &n); err != nil {
				return err
			}
			counts[id] = n
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, hw := range homeworks {
			data.Homeworks = append(data.Homeworks, CourseHomework{Homework: hw, Graded: counts[hw.GradebookID()]})
		}
		return nil
	})
	return data, err
}
