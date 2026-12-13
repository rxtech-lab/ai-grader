package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

type gradingRunStats struct {
	graded     int
	identified int
	failed     int
	needsInput int
	canceled   int
}

type gradingCompleteEvent struct {
	ID           uint64 `json:"id"`
	ClassID      int64  `json:"classId"`
	ClassLabel   string `json:"classLabel,omitempty"`
	HomeworkID   string `json:"homeworkId"`
	HomeworkName string `json:"homeworkName"`
	GroupWork    bool   `json:"groupWork,omitempty"`
	Graded       int    `json:"graded"`
	Identified   int    `json:"identified,omitempty"`
	Failed       int    `json:"failed"`
	NeedsInput   int    `json:"needsInput,omitempty"`
	Canceled     int    `json:"canceled,omitempty"`
	Title        string `json:"title"`
	Body         string `json:"body"`
}

// finishRunLocked finalizes the current run counters once a session's queue is
// idle. Callers hold sess.mu.
func (sess *session) finishRunLocked() *gradingCompleteEvent {
	stats := sess.runStats
	stopped := sess.runStopped
	sess.runStats = gradingRunStats{}
	sess.runStopped = false
	if stopped || (stats.graded == 0 && stats.identified == 0 && stats.failed == 0 && stats.needsInput == 0) {
		return nil
	}
	name := sess.hw.GradebookTitle()
	title, body := formatGradingCompletion(name, sess.hw.GroupWork, stats)
	var classLabel string
	if sess.class.ID != 0 {
		classLabel = sess.class.Summary.Label()
	}
	return &gradingCompleteEvent{
		ClassID:      sess.hw.ClassID,
		ClassLabel:   classLabel,
		HomeworkID:   sess.hw.ID,
		HomeworkName: name,
		GroupWork:    sess.hw.GroupWork,
		Graded:       stats.graded,
		Identified:   stats.identified,
		Failed:       stats.failed,
		NeedsInput:   stats.needsInput,
		Canceled:     stats.canceled,
		Title:        title,
		Body:         body,
	}
}

func formatGradingCompletion(homeworkName string, groupWork bool, stats gradingRunStats) (string, string) {
	noun := func(n int) string {
		if groupWork {
			if n == 1 {
				return "group"
			}
			return "groups"
		}
		if n == 1 {
			return "submission"
		}
		return "submissions"
	}
	needsInputPart := func(n int) string {
		if n == 1 {
			return "1 needs input"
		}
		return fmt.Sprintf("%d need input", n)
	}

	var title string
	var parts []string
	switch {
	case stats.identified > 0 && stats.graded == 0:
		title = "Group identification complete"
		parts = append(parts, fmt.Sprintf("%d %s identified", stats.identified, noun(stats.identified)))
		if stats.needsInput > 0 {
			parts = append(parts, needsInputPart(stats.needsInput))
		}
		if stats.failed > 0 {
			parts = append(parts, fmt.Sprintf("%d failed", stats.failed))
		}
	case stats.graded > 0:
		title = "Grading complete"
		if stats.failed == 0 && stats.needsInput == 0 {
			parts = append(parts, fmt.Sprintf("%d %s graded", stats.graded, noun(stats.graded)))
		} else {
			parts = append(parts, fmt.Sprintf("%d graded", stats.graded))
			if stats.needsInput > 0 {
				parts = append(parts, needsInputPart(stats.needsInput))
			}
			if stats.failed > 0 {
				parts = append(parts, fmt.Sprintf("%d failed", stats.failed))
			}
		}
	case stats.needsInput > 0:
		title = "Grading needs input"
		verb := "need"
		if stats.needsInput == 1 {
			verb = "needs"
		}
		parts = append(parts, fmt.Sprintf("%d %s %s clarification", stats.needsInput, noun(stats.needsInput), verb))
		if stats.failed > 0 {
			parts = append(parts, fmt.Sprintf("%d failed", stats.failed))
		}
	default:
		title = "Grading failed"
		parts = append(parts, fmt.Sprintf("%d %s failed", stats.failed, noun(stats.failed)))
	}

	summary := strings.Join(parts, ", ")
	if homeworkName == "" {
		return title, summary
	}
	return title, homeworkName + " · " + summary
}

func (s *Server) publishGradingComplete(event gradingCompleteEvent) {
	s.notifyMu.Lock()
	defer s.notifyMu.Unlock()
	s.notifySeq++
	event.ID = s.notifySeq
	for ch := range s.notifyWaiters {
		select {
		case ch <- event:
		default:
		}
	}
}

func (s *Server) gradingEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Cache-Control", "no-store")

	ch := make(chan gradingCompleteEvent, 16)
	s.notifyMu.Lock()
	if s.ctx.Err() != nil {
		s.notifyMu.Unlock()
		return
	}
	s.notifyWaiters[ch] = struct{}{}
	s.notifyMu.Unlock()
	defer func() {
		s.notifyMu.Lock()
		delete(s.notifyWaiters, ch)
		s.notifyMu.Unlock()
	}()

	if _, err := w.Write([]byte(": connected\n\n")); err != nil {
		return
	}
	flusher.Flush()

	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case ev := <-ch:
			var out strings.Builder
			if err := writeEvent(&out, "gradingComplete", ev); err != nil {
				return
			}
			if _, err := w.Write([]byte(out.String())); err != nil {
				return
			}
			flusher.Flush()
		case <-ping.C:
			if _, err := w.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			flusher.Flush()
		case <-r.Context().Done():
			return
		case <-s.ctx.Done():
			return
		}
	}
}
