package viewer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/sirily11/ai-grader/internal/grader"
)

func (s *Server) SavedGrade(id string, index int) (grader.Grade, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.sess.Students {
		if st.ID == id {
			for _, g := range st.Grades {
				if g.Index == index {
					return g, true
				}
			}
		}
	}
	return grader.Grade{}, false
}

func (s *Server) checkPage(ctx context.Context, submission int, a *grader.PDFAnnotation) error {
	for i, f := range s.files {
		if f.Submission != submission || f.Key != a.File || f.Kind != "pdf" {
			continue
		}
		src, err := s.pages.source(i, f)
		if err != nil {
			return err
		}
		count, err := s.pages.pageCount(ctx, i, src)
		if err != nil {
			return err
		}
		if a.Page < 1 || a.Page > count {
			return errors.New("choose a page in the selected PDF")
		}
		return nil
	}
	return errors.New("choose a PDF belonging to this submission")
}

func (s *Server) saveAnnotation(w http.ResponseWriter, r *http.Request) {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "expected JSON"})
		return
	}
	var req struct {
		StudentID  string                `json:"studentId"`
		Index      *int                  `json:"index"`
		Position   *int                  `json:"position"` // -1 appends a mark. Legacy requests replace mark zero.
		Expected   *grader.PDFAnnotation `json:"expected"`
		Annotation json.RawMessage       `json:"annotation"`
	}
	var annotation *grader.PDFAnnotation
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil || req.Index == nil || json.Unmarshal(req.Annotation, &annotation) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "send studentId, index and annotation"})
		return
	}
	submission := -1
	if annotation != nil {
		if annotation.Bounds != nil && !annotation.Bounds.Valid() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "select a rectangle inside the page"})
			return
		}
		s.mu.Lock()
		st, _ := s.editableGrade(w, req.StudentID, *req.Index)
		if st == nil {
			s.mu.Unlock()
			return
		}
		submission = st.Submission
		s.mu.Unlock()
		annotation.Note = strings.TrimSpace(annotation.Note)
		if err := s.checkPage(r.Context(), submission, annotation); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, grade := s.editableGrade(w, req.StudentID, *req.Index)
	if grade == nil {
		return
	}
	if annotation != nil && submission != st.Submission {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "the student's submission changed; reopen the annotation"})
		return
	}
	if s.sess.SaveAnnotations == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "annotation editing is unavailable"})
		return
	}
	marks := slices.Clone(grade.Annotations)
	pos := 0
	if req.Position != nil {
		pos = *req.Position
	} else if len(marks) == 0 {
		pos = -1
	}
	if pos < -1 || pos >= len(marks) || (pos == -1 && annotation == nil) || (req.Expected != nil && (pos < 0 || !reflect.DeepEqual(marks[pos], *req.Expected))) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this annotation changed; reopen it to edit"})
		return
	}
	switch {
	case pos == -1:
		marks = append(marks, *annotation)
	case annotation == nil:
		marks = slices.Delete(marks, pos, pos+1)
	default:
		marks[pos] = *annotation
	}
	if annotation != nil && annotation.Deducted != nil && (*annotation.Deducted < 0 || *annotation.Deducted > s.sess.Homework.Questions[*req.Index].TotalPoints) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid deduction"})
		return
	}
	if err := s.sess.SaveAnnotations(r.Context(), st.ID, *req.Index, marks); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	grade.Annotations = marks
	s.finishEdit(w, st, *grade)
}
