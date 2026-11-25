package viewer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/sirily11/ai-grader/internal/grader"
)

// Live is the current TUI hand-in. Grades are provisional until the turn finishes.
type Live struct {
	Drawings   map[int]grader.PDFAnnotations `json:"drawings,omitempty"`
	Submission int                           `json:"submission"`
	Phase      string                        `json:"phase"`
	Detail     string                        `json:"detail,omitempty"`
	Log        []Line                        `json:"log"`
	Grades     []grader.Grade                `json:"grades"`
	Question   *int                          `json:"question,omitempty"` // Current question, from the start of assessment through recording the grade.
}

type Line struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Publish takes ownership of the snapshot. A completed or interrupted turn
// also refreshes its roster records, leaving concurrent edits to peers intact.
func (s *Server) Publish(live Live, students []Student) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if students != nil {
		previous := make(map[string]Student, len(s.sess.Students))
		for _, st := range s.sess.Students {
			previous[st.ID] = st
		}
		for i, st := range students {
			if old, ok := previous[st.ID]; ok && st.Submission != live.Submission && old.Submission == st.Submission {
				students[i] = old
			}
		}
		s.sess.Students = students
		s.revision++
	}
	s.sess.Live = live
	s.notify()
}

// All callers hold mu. A slow tab only needs the latest snapshot.
func (s *Server) notify() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Server) snapshot() map[string]any {
	return map[string]any{"title": s.sess.Title, "homework": s.sess.Homework, "students": s.sess.Students, "files": s.files, "live": s.sess.Live}
}

func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	var revision uint64
	for {
		s.mu.Lock()
		changed := s.changed
		event, payload := "live", any(s.sess.Live)
		if revision != s.revision {
			event, payload, revision = "session", s.snapshot(), s.revision
		}
		data, err := json.Marshal(payload)
		s.mu.Unlock()
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-s.Done():
			return
		case <-changed:
		}
		// Batch token bursts. Reconnecting clients always get a full snapshot.
		select {
		case <-time.After(50 * time.Millisecond):
		case <-r.Context().Done():
			return
		case <-s.Done():
			return
		}
	}
}

func (s *Server) editableGrade(w http.ResponseWriter, id string, index int) (*Student, *grader.Grade) {
	if index < 0 || index >= len(s.sess.Homework.Questions) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown question"})
		return nil, nil
	}
	for i := range s.sess.Students {
		st := &s.sess.Students[i]
		if st.ID != id {
			continue
		}
		live := s.sess.Live
		if st.Submission == live.Submission && (live.Phase == "grading" || live.Phase == "canceling") {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "This submission is being graded. Edit it after the turn ends."})
			return nil, nil
		}
		for j := range st.Grades {
			if st.Grades[j].Index == index {
				return st, &st.Grades[j]
			}
		}
		writeJSON(w, http.StatusConflict, map[string]string{"error": "This question is awaiting a grade."})
		return nil, nil
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown student"})
	return nil, nil
}

func (s *Server) finishEdit(w http.ResponseWriter, st *Student, grade grader.Grade) {
	s.pendingEdits = append(s.pendingEdits, Edit{st.ID, grade.Index, grade.Score})
	s.revision++
	s.notify()
	writeJSON(w, http.StatusOK, st)
}

// Deliver committed edits in order without making grading wait for the TUI
// to drain its commands while it is publishing the next live update.
func (s *Server) forwardEdits() {
	defer close(s.edits)
	for {
		s.mu.Lock()
		if len(s.pendingEdits) == 0 {
			changed := s.changed
			s.mu.Unlock()
			select {
			case <-s.Done():
				return
			case <-changed:
				continue
			}
		}
		e := s.pendingEdits[0]
		s.pendingEdits = s.pendingEdits[1:]
		s.mu.Unlock()
		select {
		case <-s.Done():
			return
		case s.edits <- e:
		}
	}
}
