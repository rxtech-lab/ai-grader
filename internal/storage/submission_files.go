package storage

import (
	"context"
	"encoding/json"
)

// Keep the evidence paths and the grades they produced in one transaction.
func saveSubmissionFiles(ctx context.Context, tx *queries, homework, student string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	raw, err := json.Marshal(paths)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO submission_files(homework_id,student_id,paths) VALUES(?,?,?)
		ON CONFLICT(homework_id,student_id) DO UPDATE SET paths=excluded.paths
		WHERE submission_files.paths<>excluded.paths`, homework, student, string(raw))
	return err
}
