package web

import (
	"net/http"
	"slices"
)

func (s *Server) deleteSubmission(r *http.Request, in struct {
	Generation uint64 `json:"homeworkGeneration"`
}) (any, error) {
	if err := s.confirmDelete(r); err != nil {
		return nil, err
	}
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.op.Lock()
	defer sess.op.Unlock()
	sess.mu.Lock()
	id := r.PathValue("sid")
	i := slices.IndexFunc(sess.rows, func(item row) bool {
		return item.ID == id && (item.Kind == "student" || item.Kind == "record")
	})
	if sess.closed || sess.generation != in.Generation || i < 0 {
		sess.mu.Unlock()
		return nil, httpError(http.StatusConflict, "the submission changed; reopen the student menu")
	}
	item, hw := sess.rows[i], sess.hw
	if item.Queue >= 0 {
		status := sess.jobs[item.Queue].status
		if status == jobQueued || status == jobGrading || status == jobCanceling {
			sess.mu.Unlock()
			return nil, httpError(http.StatusConflict, "finish or cancel grading before removing this student")
		}
	}
	sess.mu.Unlock()
	if err := s.db.DeleteSubmission(r.Context(), hw, id, item.Name); err != nil {
		return nil, err
	}
	return nil, sess.reload(r.Context())
}
