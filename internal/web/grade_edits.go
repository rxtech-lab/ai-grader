package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/sirily11/ai-grader/internal/agent"
)

// UI rows carry internal submission IDs. The assistant sees roster IDs in
// get_homework_grades, which can differ after matching an uploaded file.
func (sess *session) gradeTargets(ids []string, rosterIDs bool) ([]string, error) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	lookup := make(map[string]string, len(sess.rows))
	for _, rw := range sess.rows {
		if rw.Record < 0 || rw.Kind == "group" {
			continue
		}
		key := rw.ID
		if rosterIDs {
			key = rw.DisplayID
			if rw.RosterStudent != nil && rw.RosterStudent.DisplayID != "" {
				key = rw.RosterStudent.DisplayID
			}
		}
		if _, exists := lookup[key]; exists {
			lookup[key] = ""
		} else {
			lookup[key] = rw.ID
		}
	}
	targets := make([]string, 0, len(ids))
	for _, id := range ids {
		target, found := lookup[id]
		if !found || id == "" {
			return nil, fmt.Errorf("no submission for student ID %q", id)
		}
		if target == "" {
			return nil, fmt.Errorf("ambiguous student ID %q", id)
		}
		targets = append(targets, target)
	}
	return targets, nil
}

type adjustmentEdit struct {
	StudentIDs []string `json:"studentIds"`
	Points     *float64 `json:"points"`
	Reason     string   `json:"reason"`
}

func (s *Server) saveAdjustments(r *http.Request, in adjustmentEdit) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	return nil, sess.setAdjustments(r.Context(), in, false)
}

func (sess *session) setAdjustments(ctx context.Context, in adjustmentEdit, rosterIDs bool) error {
	if in.Points == nil {
		return errors.New("provide signed points or zero to clear")
	}
	sess.op.Lock()
	defer sess.op.Unlock()
	if sess.busy() {
		return httpError(http.StatusConflict, "finish or cancel grading before adjusting points")
	}
	ids, err := sess.gradeTargets(in.StudentIDs, rosterIDs)
	if err != nil {
		return err
	}
	sess.mu.Lock()
	hw := sess.hw
	sess.mu.Unlock()
	if err = sess.srv.db.SetAdjustments(ctx, hw, ids, *in.Points, in.Reason); err != nil {
		return err
	}
	return sess.reload(ctx)
}

type gradeToolInput struct {
	ClassID    *int64 `json:"classId"`
	HomeworkID string `json:"homeworkId"`
}

func decodeGradeEdit(args json.RawMessage, in any, target *gradeToolInput) error {
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(in); err != nil {
		return err
	}
	if target.ClassID == nil || target.HomeworkID == "" {
		return errors.New("provide classId and homeworkId")
	}
	return nil
}

func (s *Server) gradeTools() []agent.ChatTool {
	return []agent.ChatTool{
		{Name: agent.UpdateQuestionGradeToolName, Description: "Set one student's absolute question score. Use the one-based question number and exact student ID from get_homework_grades. Preserves feedback and annotations.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"classId":{"type":"integer"},"homeworkId":{"type":"string"},"studentId":{"type":"string"},"questionNumber":{"type":"integer","minimum":1},"score":{"type":"number","minimum":0}},"required":["classId","homeworkId","studentId","questionNumber","score"],"additionalProperties":false}`),
			Call: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in struct {
					gradeToolInput
					StudentID      string   `json:"studentId"`
					QuestionNumber int      `json:"questionNumber"`
					Score          *float64 `json:"score"`
				}
				if err := decodeGradeEdit(args, &in, &in.gradeToolInput); err != nil {
					return "", err
				}
				if in.Score == nil || in.QuestionNumber < 1 {
					return "", errors.New("provide score and a one-based question number")
				}
				sess, err := s.homeworkSession(ctx, *in.ClassID, in.HomeworkID)
				if err != nil {
					return "", err
				}
				sess.op.Lock()
				defer sess.op.Unlock()
				if sess.busy() {
					return "", errors.New("finish or cancel grading before editing scores")
				}
				ids, err := sess.gradeTargets([]string{in.StudentID}, true)
				if err != nil {
					return "", err
				}
				if err = sess.updateScore(ctx, ids[0], in.QuestionNumber-1, *in.Score); err != nil {
					return "", err
				}
				return fmt.Sprintf("Saved Q%d score %g for student %s.", in.QuestionNumber, *in.Score, in.StudentID), nil
			}},
		{Name: agent.SetGradeAdjustmentToolName, Description: "Set the same signed final-point adjustment for one or more exact student IDs. Replaces each previous adjustment. Negative deducts, positive adds a bonus, zero clears. Does not change rubric grades.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"classId":{"type":"integer"},"homeworkId":{"type":"string"},"studentIds":{"type":"array","items":{"type":"string"},"minItems":1,"uniqueItems":true},"points":{"type":"number"},"reason":{"type":"string"}},"required":["classId","homeworkId","studentIds","points"],"additionalProperties":false}`),
			Call: func(ctx context.Context, args json.RawMessage) (string, error) {
				var in struct {
					gradeToolInput
					adjustmentEdit
				}
				if err := decodeGradeEdit(args, &in, &in.gradeToolInput); err != nil {
					return "", err
				}
				sess, err := s.homeworkSession(ctx, *in.ClassID, in.HomeworkID)
				if err != nil {
					return "", err
				}
				if err = sess.setAdjustments(ctx, in.adjustmentEdit, true); err != nil {
					return "", err
				}
				return fmt.Sprintf("Saved adjustment %g for %d students.", *in.Points, len(in.StudentIDs)), nil
			}},
	}
}
