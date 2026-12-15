package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/export"
	"github.com/sirily11/ai-grader/internal/gradebookmcp"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/storage"
)

func writeEvent(w io.Writer, event string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
	return err
}

func (s *Server) updateRubric(ctx context.Context, previous, revised grader.Homework) error {
	return s.applyRubric(ctx, previous, revised, false)
}

func (s *Server) applyRubric(ctx context.Context, previous, revised grader.Homework, replace bool) error {
	sess := s.existingSession(previous.GradebookID())
	if sess != nil {
		sess.op.Lock()
		defer sess.op.Unlock()
		if sess.busy() {
			return httpError(http.StatusConflict, "finish or cancel grading before changing the rubric")
		}
	}
	save := s.db.UpdateHomework
	if replace {
		save = s.db.ReplaceHomework
	}
	if err := save(ctx, previous, revised); err != nil {
		return err
	}
	if sess != nil {
		if err := sess.reload(ctx); err != nil {
			return fmt.Errorf("rubric saved but the open session could not refresh: %w", err)
		}
	}
	return nil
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
			if st := sess.jobs[rw.Queue].status; st == jobGrading || st == jobCanceling || (sess.hw.GroupWork && st == jobQueued) {
				return rw, nil, httpError(http.StatusConflict, "this submission has pending work; edit it after the turn ends")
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
	sess.op.Lock()
	defer sess.op.Unlock()
	return nil, sess.updateScore(r.Context(), in.StudentID, in.Index, in.Score)
}

func (sess *session) updateScore(ctx context.Context, studentID string, index int, score float64) error {
	sess.mu.Lock()
	hw := sess.hw
	rw, _, err := sess.editable(studentID, index, false)
	var paths []string
	if err == nil && rw.Queue >= 0 && rw.Submission == rw.Queue && len(sess.records[rw.Record].SubmissionPaths) == 0 {
		paths = sess.queue[rw.Queue].Files()
	}
	sess.mu.Unlock()
	if err != nil {
		return err
	}
	possible := hw.Questions[index].TotalPoints
	if math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > possible {
		return fmt.Errorf("Q%d score must be between 0 and %g", index+1, possible)
	}
	if err := sess.srv.db.UpdateScoreForHomework(ctx, hw, studentID, index, score, paths...); err != nil {
		return err
	}
	return sess.reload(ctx)
}

// saveAnnotation adds (position -1), replaces or deletes (nil annotation) one
// mark. A mark's deduction is independent of the question score unless
// adjustScore asks to apply the change in deduction to the score as well.
var operationID = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

func (s *Server) saveAnnotation(r *http.Request, in storage.AnnotationEdit) (any, error) {
	sess, err := s.session(r)
	if err != nil {
		return nil, err
	}
	var result storage.AnnotationResult
	err = func() error {
		sess.mu.Lock()
		defer sess.mu.Unlock()
		hw := sess.hw
		fingerprint := in.Fingerprint(hw.GradebookID())
		if in.OperationID != "" {
			if !operationID.MatchString(in.OperationID) {
				return errors.New("invalid annotation operation ID")
			}
			id, err := s.db.Identity(r.Context())
			if err != nil {
				return httpError(http.StatusServiceUnavailable, "could not confirm the active gradebook; retry this edit")
			}
			if id != in.GradebookID {
				return httpError(http.StatusConflict, "the edit belongs to another gradebook")
			}
			saved, err := s.db.AnnotationReceipt(r.Context(), in.OperationID, fingerprint)
			if err != nil {
				if !errors.Is(err, storage.ErrAnnotationConflict) {
					return httpError(http.StatusServiceUnavailable, "could not read the annotation receipt; retry this edit")
				}
				return err
			}
			if saved != nil {
				result = *saved
				return nil
			}
		}
		rw, grade, err := sess.editable(in.StudentID, in.Index, true)
		if err != nil {
			return err
		}
		if a := in.Annotation; a != nil {
			possible := hw.Questions[in.Index].TotalPoints
			a.Note, a.Part = strings.TrimSpace(a.Note), strings.TrimSpace(a.Part)
			if a.Bounds != nil && !a.Bounds.Valid() {
				return errors.New("select a rectangle inside the page")
			}
			if a.Deducted != nil {
				if *a.Deducted < 0 || *a.Deducted > possible {
					return fmt.Errorf("a deduction must be between 0 and %g", possible)
				}
				if *a.Deducted == 0 {
					a.Deducted = nil
				}
			}
			if rw.Submission < 0 {
				return errors.New("choose the submissions folder to annotate this student's files")
			}
			if err := sess.files.CheckAnnotation(r.Context(), rw.Submission, a); err != nil {
				return err
			}
		} else {
			if in.Position < 0 || in.Position >= len(grade.Annotations) || in.Expected != nil && !reflect.DeepEqual(grade.Annotations[in.Position], *in.Expected) {
				return storage.ErrAnnotationConflict
			}
			if err = s.confirmDelete(r); err != nil {
				return err
			}
		}
		result, err = s.db.ApplyAnnotation(r.Context(), hw, in, fingerprint)
		if in.OperationID != "" && err != nil && !errors.Is(err, storage.ErrAnnotationConflict) {
			return httpError(http.StatusServiceUnavailable, "could not confirm the annotation transaction; retry this edit")
		}
		return err
	}()
	if errors.Is(err, storage.ErrAnnotationConflict) {
		return nil, httpError(http.StatusConflict, err.Error())
	}
	if err != nil {
		return nil, err
	}
	if err = sess.reload(r.Context()); err != nil {
		if in.OperationID != "" {
			return nil, httpError(http.StatusServiceUnavailable, "annotation saved; retry to refresh the gradebook")
		}
		return nil, err
	}
	if in.OperationID == "" {
		return nil, nil
	}
	return result, nil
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
	report, err := s.db.BuildExport(r.Context(), export.Plan{Sheet: export.Sheet{ClassIDs: []int64{id}}})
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
			if gradingAgent, gradingModel, _ := s.gradingSettingsAll(); gradingAgent == "codex" {
				model = gradingModel
			}
		}
		return s.provider, model, nil
	case "claude":
		claude := s.claudeBackend()
		if claude == nil {
			return nil, "", errors.New("Claude Code is unavailable")
		}
		return claude, selection.Model, nil
	default:
		if id, ok := agent.ParseACPAgent(selection.Agent); ok {
			if s.runtimes == nil || s.runtimes.ACP == nil {
				return nil, "", errors.New("ACP clients are unavailable")
			}
			if _, err := s.runtimes.ACP.ResolveLaunch(id); err != nil {
				return nil, "", err
			}
			model := selection.Model
			if model == "" {
				if gradingAgent, gradingModel, _ := s.gradingSettingsAll(); gradingAgent == agent.ACPAgentKey(id) {
					model = gradingModel
				}
			}
			return s.runtimes.ACP.Provider(id), model, nil
		}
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
		Messages      []agent.ExportMessage  `json:"messages"`
		Context       string                 `json:"context"`
		Attachments   []agent.ChatAttachment `json:"attachments"`
		NativeExports bool                   `json:"nativeExports"`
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
	files, err := chatAttachments(r.Context(), in.Messages, in.Attachments)
	if err != nil {
		respond(w, nil, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unavailable", http.StatusInternalServerError)
		return
	}
	tools, closeTools, err := gradebookmcp.ChatToolsWithUpdater(r.Context(), s.db, s.workspace, s.updateRubric)
	if err != nil {
		respond(w, nil, err)
		return
	}
	defer closeTools()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	var scope chatSelectionScope
	if err := json.Unmarshal([]byte(in.Context), &scope); err != nil {
		scope = chatSelectionScope{}
	}
	groups, err := s.chatGroupTools(scope)
	if err != nil {
		respond(w, nil, err)
		return
	}
	tools = append(tools, groups...)
	if len(in.Messages) > 0 && in.Messages[len(in.Messages)-1].Role == "user" {
		tools = append(tools, s.chatSubmissionTool(files))
		tools = append(tools, s.gradeTools()...)
	}
	var finishCode func(error) error
	if s.sandboxes != nil && s.sandboxes.Settings().Enabled {
		var tool agent.ChatTool
		tool, finishCode = s.chatCodeTool(ctx, cancel, scope)
		tools = append(tools, tool)
	}
	var tablesMu sync.Mutex
	var tables []marksTable
	if in.NativeExports {
		marks, err := s.marksTools(func(table marksTable) {
			tablesMu.Lock()
			defer tablesMu.Unlock()
			tables = append(tables, table)
		})
		if err != nil {
			respond(w, nil, err)
			return
		}
		tools = append(tools, marks...)
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	send := func(v map[string]any) {
		enc.Encode(v)
		flusher.Flush()
	}
	reply, err := chatter.Chat(ctx, agent.ChatRequest{Model: model, Context: in.Context, Messages: in.Messages, Attachments: files, Tools: tools,
		Events: func(e agent.Event) error {
			kind := map[agent.EventKind]string{agent.EventMessage: "delta", agent.EventReasoning: "reasoning", agent.EventTool: "tool", agent.EventCommentary: "commentary"}[e.Kind]
			if kind != "" {
				event := map[string]any{"type": kind, "text": e.Text, "itemId": e.ItemID}
				if e.ToolStatus != "" {
					event["status"] = e.ToolStatus
				}
				if e.ToolStatus == "failed" && e.ToolError != "" {
					event["error"] = e.ToolError
				}
				send(event)
			}
			return nil
		}})
	if finishCode != nil {
		outcome := errors.Join(ctx.Err(), err)
		cancel()
		err = errors.Join(err, finishCode(outcome))
	}
	if err != nil {
		send(map[string]any{"type": "error", "error": err.Error()})
		return
	}
	tablesMu.Lock()
	defer tablesMu.Unlock()
	for _, table := range tables {
		data, err := json.Marshal(table)
		if err != nil {
			send(map[string]any{"type": "error", "error": err.Error()})
			return
		}
		send(map[string]any{"type": "marks", "text": string(data)})
	}
	send(map[string]any{"type": "done", "text": reply})
}
