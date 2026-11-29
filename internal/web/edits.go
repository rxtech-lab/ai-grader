package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/gradebookmcp"
	"github.com/sirily11/ai-grader/internal/grader"
)

func writeEvent(w io.Writer, event string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
	return err
}

// editable finds a student's saved grade and refuses edits while their
// hand-in is being graded. Callers hold mu.
func (sess *session) editable(studentID string, index int, needGrade bool) (row, *grader.Grade, error) {
	if index < 0 || index >= len(sess.hw.Questions) {
		return row{}, nil, errors.New("unknown question")
	}
	for _, rw := range sess.rows {
		if rw.ID != studentID || rw.Record < 0 {
			continue
		}
		if rw.Queue >= 0 && rw.Queue < len(sess.jobs) {
			if st := sess.jobs[rw.Queue].status; st == jobGrading || st == jobCanceling {
				return rw, nil, httpError(http.StatusConflict, "this submission is being graded; edit it after the turn ends")
			}
		}
		for i := range sess.records[rw.Record].Grades {
			if g := &sess.records[rw.Record].Grades[i]; g.Index == index {
				return rw, g, nil
			}
		}
		if needGrade {
			return rw, nil, httpError(http.StatusConflict, "this question is awaiting a grade")
		}
		return rw, &grader.Grade{Index: index}, nil
	}
	return row{}, nil, httpError(http.StatusNotFound, "unknown student")
}

// saveScore changes one question's score. PDF mark deductions stay as they are.
func (s *Server) saveScore(r *http.Request, in struct {
	StudentID string  `json:"studentId"`
	Index     int     `json:"index"`
	Score     float64 `json:"score"`
}) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	hw := sess.hw
	_, _, err = sess.editable(in.StudentID, in.Index, false)
	sess.mu.Unlock()
	if err != nil {
		return nil, err
	}
	possible := hw.Questions[in.Index].TotalPoints
	if math.IsNaN(in.Score) || math.IsInf(in.Score, 0) || in.Score < 0 || in.Score > possible {
		return nil, fmt.Errorf("Q%d score must be between 0 and %g", in.Index+1, possible)
	}
	if err := s.db.UpdateScoreForHomework(r.Context(), hw, in.StudentID, in.Index, in.Score); err != nil {
		return nil, err
	}
	return nil, sess.reload(r.Context())
}

// saveAnnotation adds (position -1), replaces or deletes (nil annotation) one
// mark. A mark's deduction is independent of the question score unless
// adjustScore asks to apply the change in deduction to the score as well.
func (s *Server) saveAnnotation(r *http.Request, in struct {
	StudentID   string                `json:"studentId"`
	Index       int                   `json:"index"`
	Position    int                   `json:"position"`
	Expected    *grader.PDFAnnotation `json:"expected"`
	Annotation  *grader.PDFAnnotation `json:"annotation"`
	AdjustScore bool                  `json:"adjustScore"`
}) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	hw, files := sess.hw, sess.files
	rw, grade, err := sess.editable(in.StudentID, in.Index, true)
	var marks grader.PDFAnnotations
	var score float64
	if err == nil {
		marks, score = slices.Clone(grade.Annotations), grade.Score
	}
	sess.mu.Unlock()
	if err != nil {
		return nil, err
	}
	possible := hw.Questions[in.Index].TotalPoints
	pos := in.Position
	if pos < -1 || pos >= len(marks) || (pos == -1 && in.Annotation == nil) ||
		(pos >= 0 && in.Expected != nil && !reflect.DeepEqual(marks[pos], *in.Expected)) {
		return nil, httpError(http.StatusConflict, "this annotation changed; reopen it to edit")
	}
	if in.Annotation == nil {
		if err := s.confirmDelete(r); err != nil {
			return nil, err
		}
		if in.Expected == nil {
			return nil, httpError(http.StatusConflict, "reopen this annotation before deleting it")
		}
		if err := s.db.DeleteAnnotation(r.Context(), hw, in.StudentID, in.Index, pos, *in.Expected, in.AdjustScore); err != nil {
			return nil, err
		}
		return nil, sess.reload(r.Context())
	}
	if a := in.Annotation; a != nil {
		a.Note, a.Part = strings.TrimSpace(a.Note), strings.TrimSpace(a.Part)
		if a.Bounds != nil && !a.Bounds.Valid() {
			return nil, errors.New("select a rectangle inside the page")
		}
		if a.Deducted != nil {
			if d := *a.Deducted; math.IsNaN(d) || d < 0 || d > possible {
				return nil, fmt.Errorf("a deduction must be between 0 and %g", possible)
			}
			if *a.Deducted == 0 {
				a.Deducted = nil
			}
		}
		if rw.Submission < 0 {
			return nil, errors.New("choose the submissions folder to annotate this student's files")
		}
		if err := files.CheckAnnotation(r.Context(), rw.Submission, a); err != nil {
			return nil, err
		}
	}
	deducted := func(a *grader.PDFAnnotation) float64 {
		if a == nil || a.Deducted == nil {
			return 0
		}
		return *a.Deducted
	}
	var before float64
	switch {
	case pos == -1:
		marks = append(marks, *in.Annotation)
	default:
		before = deducted(&marks[pos])
		marks[pos] = *in.Annotation
	}
	if err := s.db.UpdateAnnotationsForHomework(r.Context(), hw, in.StudentID, in.Index, marks); err != nil {
		return nil, err
	}
	if delta := before - deducted(in.Annotation); in.AdjustScore && math.Abs(delta) > 1e-9 {
		next := math.Round(max(0, min(possible, score+delta))*1e6) / 1e6
		if err := s.db.UpdateScoreForHomework(r.Context(), hw, in.StudentID, in.Index, next); err != nil {
			return nil, err
		}
	}
	return nil, sess.reload(r.Context())
}

// --- exports ---

type destination struct {
	Path      string `json:"path"`
	Overwrite bool   `json:"overwrite"`
}

func (s *Server) destination(d destination) (string, error) {
	path, err := s.absPath(d.Path)
	if err != nil {
		return "", err
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".csv" && ext != ".xlsx" {
		return "", errors.New("choose a file ending in .csv or .xlsx")
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return "", errors.New("choose an existing folder")
	}
	if _, err := os.Lstat(path); err == nil && !d.Overwrite {
		return "", &statusError{http.StatusConflict, fmt.Errorf("%s already exists", filepath.Base(path))}
	}
	return path, nil
}

func (s *Server) exportHomework(r *http.Request, in struct {
	destination
	GradedOnly bool `json:"gradedOnly"`
}) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	path, err := s.destination(in.destination)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	hw, rows := sess.hw, sess.class.ExportRows(sess.records, in.GradedOnly)
	sess.mu.Unlock()
	return map[string]string{"path": path}, export.Write(path, hw, rows, in.GradedOnly)
}

func (s *Server) classReport(r *http.Request, _ none) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	report, err := s.db.BuildExport(r.Context(), export.Plan{ClassIDs: []int64{id}})
	return reportOf(report), err
}

func (s *Server) exportReport(r *http.Request, in struct {
	Plan export.Plan `json:"plan"`
}) (any, error) {
	report, err := s.db.BuildExport(r.Context(), in.Plan)
	return reportOf(report), err
}

func (s *Server) writeReport(r *http.Request, in struct {
	destination
	Plan export.Plan `json:"plan"`
}) (any, error) {
	path, err := s.destination(in.destination)
	if err != nil {
		return nil, err
	}
	report, err := s.db.BuildExport(r.Context(), in.Plan)
	if err != nil {
		return nil, err
	}
	return map[string]string{"path": path}, export.WriteReport(path, report)
}

func (s *Server) savedExports(r *http.Request, _ none) (any, error) {
	saved, err := s.db.SavedExports(r.Context())
	out := make([]savedExportDTO, 0, len(saved))
	for _, e := range saved {
		out = append(out, savedExportDTO{e.ID, e.Name, e.Plan})
	}
	return out, err
}

func (s *Server) saveExport(r *http.Request, in struct {
	Name string      `json:"name"`
	Plan export.Plan `json:"plan"`
}) (any, error) {
	if strings.TrimSpace(in.Name) == "" {
		return nil, errors.New("enter an export name")
	}
	saved, err := s.db.SaveExport(r.Context(), strings.TrimSpace(in.Name), in.Plan)
	return savedExportDTO{saved.ID, saved.Name, saved.Plan}, err
}

type chatSelection struct {
	Agent string `json:"agent"`
	Model string `json:"model"`
}

func (s *Server) chatBackend(selection chatSelection) (any, string, error) {
	switch selection.Agent {
	case "", "codex":
		model := selection.Model
		if model == "" {
			model, _ = s.gradingSettings()
		}
		return s.provider, model, nil
	case "claude":
		if s.claude == nil {
			return nil, "", errors.New("Claude Code is unavailable")
		}
		return s.claude, selection.Model, nil
	default:
		return nil, "", fmt.Errorf("unknown chat agent %q", selection.Agent)
	}
}

// exportChat refines a declarative export plan; the report is built locally.
func (s *Server) exportChat(r *http.Request, in struct {
	chatSelection
	Messages []agent.ExportMessage `json:"messages"`
	Draft    *export.Plan          `json:"draft"`
}) (any, error) {
	backend, model, err := s.chatBackend(in.chatSelection)
	if err != nil {
		return nil, err
	}
	planner, ok := backend.(agent.ExportPlanner)
	if !ok {
		return nil, errors.New("the provider does not support export chat")
	}
	catalog, err := s.db.ExportCatalog(r.Context())
	if err != nil {
		return nil, err
	}
	req := agent.ExportRequest{Model: model, Catalog: catalog, Messages: in.Messages}
	if in.Draft != nil {
		req.Draft = *in.Draft
	}
	reply, err := planner.PlanExport(r.Context(), req)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"message": reply.Message}
	if reply.Plan != nil {
		report, err := s.db.BuildExport(r.Context(), *reply.Plan)
		if err != nil {
			return nil, err
		}
		out["plan"], out["report"] = reply.Plan, reportOf(report)
	}
	return out, nil
}

// chat streams a local agent conversation as newline-delimited JSON events.
func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		chatSelection
		Messages []agent.ExportMessage `json:"messages"`
		Context  string                `json:"context"`
	}
	if err := decode(r, &in); err != nil {
		respond(w, nil, err)
		return
	}
	backend, model, err := s.chatBackend(in.chatSelection)
	if err != nil {
		respond(w, nil, err)
		return
	}
	chatter, ok := backend.(agent.Chatter)
	if !ok {
		respond(w, nil, errors.New("the selected assistant agent is unavailable"))
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unavailable", http.StatusInternalServerError)
		return
	}
	tools, closeTools, err := gradebookmcp.ChatTools(r.Context(), s.db, s.workspace)
	if err != nil {
		respond(w, nil, err)
		return
	}
	defer closeTools()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	send := func(v map[string]any) {
		enc.Encode(v)
		flusher.Flush()
	}
	reply, err := chatter.Chat(r.Context(), agent.ChatRequest{Model: model, Context: in.Context, Messages: in.Messages, Tools: tools,
		Events: func(e agent.Event) error {
			kind := map[agent.EventKind]string{agent.EventMessage: "delta", agent.EventReasoning: "reasoning", agent.EventTool: "tool"}[e.Kind]
			if kind != "" {
				send(map[string]any{"type": kind, "text": e.Text, "itemId": e.ItemID})
			}
			return nil
		}})
	if err != nil {
		send(map[string]any{"type": "error", "error": err.Error()})
		return
	}
	send(map[string]any{"type": "done", "text": reply})
}
