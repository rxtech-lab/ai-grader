package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"

	"github.com/sirily11/ai-grader/internal/grader"
)

// AnnotationEdit identifies an annotation mutation and its expected prior value.
type AnnotationEdit struct {
	OperationID string                `json:"operationId,omitempty"`
	GradebookID string                `json:"gradebookId,omitempty"`
	StudentID   string                `json:"studentId"`
	Index       int                   `json:"index"`
	Position    int                   `json:"position"`
	Expected    *grader.PDFAnnotation `json:"expected"`
	Annotation  *grader.PDFAnnotation `json:"annotation"`
	AdjustScore bool                  `json:"adjustScore"`
}

// AnnotationResult contains the persisted annotation and score after an edit.
type AnnotationResult struct {
	Score       float64               `json:"score"`
	Annotations grader.PDFAnnotations `json:"annotations"`
}

// ErrAnnotationConflict indicates that the annotation or operation changed before the edit could apply.
var ErrAnnotationConflict = errors.New("this annotation or operation changed; reopen it to edit")

// Fingerprint identifies the edit payload for idempotent retries.
func (e AnnotationEdit) Fingerprint(homework string) string {
	data, _ := json.Marshal(struct {
		Homework string
		Payload  AnnotationEdit
	}{homework, e})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Identity returns the stable identifier of the open gradebook.
func (s *Store) Identity(ctx context.Context) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, "SELECT id FROM gradebook_identity WHERE singleton=1").Scan(&id)
	return id, err
}
func receipt(ctx context.Context, q *queries, id, fingerprint string) (*AnnotationResult, error) {
	var digest, raw string
	err := q.QueryRowContext(ctx, "SELECT fingerprint,result FROM annotation_receipts WHERE operation_id=?", id).Scan(&digest, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if digest != fingerprint {
		return nil, ErrAnnotationConflict
	}
	var result AnnotationResult
	err = json.Unmarshal([]byte(raw), &result)
	return &result, err
}

// AnnotationReceipt looks up the result of a previously submitted annotation operation.
func (s *Store) AnnotationReceipt(ctx context.Context, id, digest string) (*AnnotationResult, error) {
	return receipt(ctx, s.queries(), id, digest)
}
func deduction(mark *grader.PDFAnnotation) float64 {
	if mark != nil && mark.Deducted != nil {
		return *mark.Deducted
	}
	return 0
}

// ApplyAnnotation validates and persists an annotation edit and its receipt.
func (s *Store) ApplyAnnotation(ctx context.Context, hw grader.Homework, e AnnotationEdit, digest string) (AnnotationResult, error) {
	var result AnnotationResult
	err := s.transaction(ctx, func(tx *queries) error {
		if e.OperationID != "" {
			// Reserve inside the transaction. Conflicting inserts serialize even across service instances.
			r, err := tx.ExecContext(ctx, "INSERT INTO annotation_receipts(operation_id,fingerprint,result) VALUES(?,?,'') ON CONFLICT(operation_id) DO NOTHING", e.OperationID, digest)
			if err != nil {
				return err
			}
			n, err := r.RowsAffected()
			if err != nil {
				return err
			}
			if n == 0 {
				saved, err := receipt(ctx, tx, e.OperationID, digest)
				if err != nil {
					return err
				}
				if saved == nil {
					return ErrAnnotationConflict
				}
				result = *saved
				return nil
			}
		}
		if err := checkCurrentHomework(ctx, tx, hw); err != nil {
			return err
		}
		if err := checkStudentDeletion(ctx, tx, hw.GradebookID(), e.StudentID); err != nil {
			return err
		}
		var gradeID int64
		var score, possible float64
		var raw string
		err := tx.QueryRowContext(ctx, `SELECT g.id,g.score,q.possible_score,coalesce(g.pdf_annotation,'null') FROM graded_questions g JOIN questions q ON q.id=g.question_id WHERE q.homework_id=? AND q."index"=? AND g.student_id=?`, hw.GradebookID(), e.Index, e.StudentID).Scan(&gradeID, &score, &possible, &raw)
		if err != nil {
			return err
		}
		var marks grader.PDFAnnotations
		if err = json.Unmarshal([]byte(raw), &marks); err != nil {
			return err
		}
		p := e.Position
		if p < -1 || p >= len(marks) || (e.Annotation == nil && (p < 0 || e.Expected == nil)) || (p >= 0 && e.Expected != nil && !reflect.DeepEqual(marks[p], *e.Expected)) {
			return ErrAnnotationConflict
		}
		var prior float64
		if p >= 0 {
			prior = deduction(&marks[p])
		}
		switch {
		case p == -1:
			marks = append(marks, *e.Annotation)
		case e.Annotation != nil:
			marks[p] = *e.Annotation
		default:
			payload, _ := json.Marshal(marks[p])
			_, err = tx.ExecContext(ctx, `INSERT INTO deleted_annotations(id,grade_id,annotation,homework_id,student_id,deleted_at) VALUES(?,?,?,?,?,unixepoch())`, rand.Text(), gradeID, string(payload), hw.GradebookID(), e.StudentID)
			if err != nil {
				return err
			}
			marks = slices.Delete(marks, p, p+1)
		}
		if err = updateAnnotations(ctx, tx.ExecContext, hw.GradebookID(), e.StudentID, e.Index, marks); err != nil {
			return err
		}
		if delta := prior - deduction(e.Annotation); e.AdjustScore && math.Abs(delta) > 1e-9 {
			score = math.Round(max(0, min(possible, score+delta))*1e6) / 1e6
			if err = updateScore(ctx, tx.ExecContext, hw.GradebookID(), e.StudentID, e.Index, score); err != nil {
				return err
			}
		}
		result = AnnotationResult{Score: score, Annotations: marks}
		if e.OperationID != "" {
			encoded, _ := json.Marshal(result)
			_, err = tx.ExecContext(ctx, "UPDATE annotation_receipts SET result=? WHERE operation_id=?", string(encoded), e.OperationID)
		}
		if err == nil && e.OperationID != "" {
			annotationBoundary("before")
		}
		return err
	})
	if err == nil && e.OperationID != "" {
		annotationBoundary("after")
	}
	return result, err
}
