package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/gradebookmcp"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/roster"
	"github.com/sirily11/ai-grader/internal/storage"
)

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", handle(s.getSettings))
	mux.HandleFunc("PUT /api/settings", handle(s.putSettings))
	mux.HandleFunc("GET /api/models", handle(s.getModels))
	mux.HandleFunc("PUT /api/mcp", handle(s.putMCP))
	mux.HandleFunc("GET /api/fs", handle(s.listDir))
	mux.HandleFunc("GET /api/recycle-bin", handle(s.recycleBin))
	mux.HandleFunc("POST /api/recycle-bin/restore", handle(s.restoreRecycledItem))
	mux.HandleFunc("POST /api/recycle-bin/confirm-delete", handle(s.beginDelete))

	mux.HandleFunc("GET /api/classes", handle(s.listClasses))
	mux.HandleFunc("POST /api/classes", handle(s.createClass))
	mux.HandleFunc("GET /api/classes/{cid}", handle(s.getClass))
	mux.HandleFunc("PUT /api/classes/{cid}", handle(s.updateClass))
	mux.HandleFunc("DELETE /api/classes/{cid}", handle(s.deleteClass))
	mux.HandleFunc("POST /api/classes/{cid}/roster", handle(s.importRoster))
	mux.HandleFunc("GET /api/classes/{cid}/students", handle(s.classStudents))
	mux.HandleFunc("PUT /api/classes/{cid}/students/{sid}", handle(s.updateStudent))
	mux.HandleFunc("POST /api/classes/{cid}/students/{sid}/delete", handle(s.removeClassStudent))
	mux.HandleFunc("GET /api/classes/{cid}/report", handle(s.classReport))
	mux.HandleFunc("POST /api/roster/preview", handle(s.previewRoster))
	mux.HandleFunc("POST /api/roster/suggest-name", handle(s.suggestClassName))
	mux.HandleFunc("GET /api/students", handle(s.listStudents))
	mux.HandleFunc("PUT /api/students/{sid}", handle(s.updateStudent))
	mux.HandleFunc("GET /api/students/{sid}/impact", handle(s.studentImpact))
	mux.HandleFunc("POST /api/students/{sid}/delete", handle(s.deleteStudent))
	mux.HandleFunc("GET /api/students/{sid}/history", handle(s.studentHistory))

	mux.HandleFunc("POST /api/classes/{cid}/homeworks", handle(s.createHomework))
	mux.HandleFunc("POST /api/classes/{cid}/homeworks/import", handle(s.importHomework))
	mux.HandleFunc("POST /api/homework-file", handle(s.readHomeworkFile))
	hw := "/api/classes/{cid}/homeworks/{hid}"
	mux.HandleFunc("GET "+hw, handle(s.getHomework))
	mux.HandleFunc("PUT "+hw+"/rubric", handle(s.saveRubric))
	mux.HandleFunc("PUT "+hw+"/name", handle(s.renameHomework))
	mux.HandleFunc("DELETE "+hw, handle(s.deleteHomework))
	mux.HandleFunc("POST "+hw+"/source", handle(s.setSource))
	mux.HandleFunc("POST "+hw+"/source/confirm", handle(s.confirmSource))
	mux.HandleFunc("POST "+hw+"/answer-group-question", handle(s.answerGroupQuestion))
	mux.HandleFunc("POST "+hw+"/identify-groups", handle(s.identifyGroups))
	mux.HandleFunc("PUT "+hw+"/group-name", handle(s.renameGroup))
	mux.HandleFunc("POST "+hw+"/submissions/{sid}/delete", handle(s.deleteSubmission))
	mux.HandleFunc("POST "+hw+"/grade", handle(s.grade))
	mux.HandleFunc("PUT "+hw+"/grading-pause", handle(s.setGradingPaused))
	mux.HandleFunc("POST "+hw+"/cancel", handle(s.cancel))
	mux.HandleFunc("POST "+hw+"/score", handle(s.saveScore))
	mux.HandleFunc("POST "+hw+"/annotation", handle(s.saveAnnotation))
	mux.HandleFunc("POST "+hw+"/export", handle(s.exportHomework))
	mux.HandleFunc("GET "+hw+"/events", s.events)
	mux.HandleFunc("GET "+hw+"/files/{rest...}", s.serveFiles)

	mux.HandleFunc("POST /api/export/chat", handle(s.exportChat))
	mux.HandleFunc("POST /api/export/preview", handle(s.marksPreview))
	mux.HandleFunc("POST /api/export/report", handle(s.exportReport))
	mux.HandleFunc("POST /api/export/write", handle(s.writeReport))
	mux.HandleFunc("POST /api/export/downloads", handle(s.prepareDownload))
	mux.HandleFunc("GET /api/export/downloads/{token}", s.downloadReport)
	mux.HandleFunc("GET /api/export/saved", handle(s.savedExports))
	mux.HandleFunc("POST /api/export/saved", handle(s.saveExport))
	mux.HandleFunc("POST /api/chat", s.chat)
}

// --- settings ---

type settingsDTO struct {
	GradingAgent     string                   `json:"gradingAgent"`
	Model            string                   `json:"model"`
	Concurrency      int                      `json:"concurrency"`
	RunCode          bool                     `json:"runCode"`
	Workspace        string                   `json:"workspace"`
	Home             string                   `json:"home"`
	Separator        string                   `json:"separator"`
	Chat             bool                     `json:"chat"`
	ClaudeChat       bool                     `json:"claudeChat"`
	ExportChat       bool                     `json:"exportChat"`
	ClaudeExportChat bool                     `json:"claudeExportChat"`
	ACPClients       []agent.ACPClientSummary `json:"acpClients"`
	MCP              *struct {
		Enabled bool   `json:"enabled"`
		Port    int    `json:"port"`
		URL     string `json:"url"`
		Error   string `json:"error,omitempty"`
	} `json:"mcp"`
}

func (s *Server) getSettings(*http.Request, none) (any, error) {
	gradingAgent, model, concurrency := s.gradingSettingsAll()
	out := settingsDTO{
		GradingAgent: gradingAgent,
		Model:        model,
		Concurrency:  concurrency,
		RunCode:      s.runCode,
		Workspace:    s.workspace,
		Separator:    string(os.PathSeparator),
		ACPClients:   []agent.ACPClientSummary{},
	}
	if s.sandboxes != nil {
		out.RunCode = s.sandboxes.Settings().Enabled
	}
	out.Home, _ = os.UserHomeDir()
	_, out.Chat = s.provider.(agent.Chatter)
	claude := s.claudeBackend()
	out.ClaudeChat = claude != nil
	_, out.ExportChat = s.provider.(agent.ExportPlanner)
	_, out.ClaudeExportChat = claude.(agent.ExportPlanner)
	if s.runtimes != nil && s.runtimes.ACP != nil {
		if list := s.runtimes.ACP.InstalledSummaries(); len(list) > 0 {
			out.ACPClients = list
		}
	}
	if s.mcp != nil {
		settings := s.mcp.Settings()
		out.MCP = &struct {
			Enabled bool   `json:"enabled"`
			Port    int    `json:"port"`
			URL     string `json:"url"`
			Error   string `json:"error,omitempty"`
		}{Enabled: settings.Enabled, Port: settings.Port, URL: s.mcp.URL()}
		if err := s.mcp.StartupError(); err != nil {
			out.MCP.Error = err.Error()
		}
	}
	return out, nil
}

func (s *Server) putSettings(r *http.Request, in struct {
	GradingAgent string `json:"gradingAgent"`
	Model        string `json:"model"`
	Concurrency  int    `json:"concurrency"`
}) (any, error) {
	if in.Concurrency < 1 || in.Concurrency > maxConcurrency {
		return nil, fmt.Errorf("choose between 1 and %d parallel submissions", maxConcurrency)
	}
	selectedAgent := strings.TrimSpace(in.GradingAgent)
	if selectedAgent != "" && selectedAgent != "codex" {
		id, ok := agent.ParseACPAgent(selectedAgent)
		if !ok {
			return nil, fmt.Errorf("unsupported grading agent %q", selectedAgent)
		}
		if s.runtimes == nil || s.runtimes.ACP == nil {
			return nil, errors.New("ACP clients are unavailable")
		}
		if _, err := s.runtimes.ACP.ResolveLaunch(id); err != nil {
			return nil, err
		}
		selectedAgent = agent.ACPAgentKey(id)
	}
	s.settingsMu.Lock()
	if selectedAgent == "" {
		selectedAgent = s.gradingAgent
		if selectedAgent == "" {
			selectedAgent = "codex"
		}
	}
	s.gradingAgent, s.model, s.concurrency = selectedAgent, in.Model, in.Concurrency
	s.settingsMu.Unlock()
	s.mu.Lock()
	sessions := make([]*session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()
	s.prefs.SetGrading(selectedAgent, in.Model, in.Concurrency)
	for _, sess := range sessions {
		sess.pump()
	}
	return s.getSettings(r, none{})
}

func (s *Server) gradingSettings() (string, int) {
	_, model, concurrency := s.gradingSettingsAll()
	return model, concurrency
}

func (s *Server) gradingSettingsAll() (string, string, int) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	selected := s.gradingAgent
	if selected == "" {
		selected = "codex"
	}
	return selected, s.model, s.concurrency
}

func (s *Server) getModels(r *http.Request, _ none) (any, error) {
	selected := r.URL.Query().Get("agent")
	if selected == "" {
		selected, _, _ = s.gradingSettingsAll()
	}
	backend, _, err := s.chatBackend(chatSelection{Agent: selected})
	if err != nil {
		return nil, err
	}
	catalog, ok := backend.(agent.ModelCatalog)
	if !ok {
		return []agent.Model{}, nil
	}
	models, err := catalog.Models(r.Context())
	type model struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	out := make([]model, 0, len(models))
	for _, m := range models {
		out = append(out, model{m.ID, m.Name})
	}
	return out, err
}

func (s *Server) putMCP(r *http.Request, in gradebookmcp.Settings) (any, error) {
	if s.mcp == nil {
		return nil, errors.New("MCP is unavailable")
	}
	if err := s.mcp.Apply(in); err != nil {
		return nil, err
	}
	return s.getSettings(r, none{})
}

// --- local file picker ---

type dirEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Dir     bool   `json:"dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"`
}

// listDir lets the browser pick real local paths, which a sandboxed file input cannot reveal.
func (s *Server) listDir(r *http.Request, _ none) (any, error) {
	q := r.URL.Query()
	dir := strings.TrimSpace(q.Get("path"))
	if dir == "" {
		dir = s.workspace
	}
	dir, err := s.absPath(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	file := ""
	if !info.IsDir() {
		file, dir = dir, filepath.Dir(dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	hidden := q.Get("hidden") == "1"
	out := []dirEntry{}
	for _, e := range entries {
		if !hidden && strings.HasPrefix(e.Name(), ".") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		isDir := e.IsDir()
		var size, mod int64
		if info, err := os.Stat(full); err == nil {
			isDir, size, mod = info.IsDir(), info.Size(), info.ModTime().UnixMilli()
		} else if e.Type()&os.ModeSymlink != 0 {
			continue
		}
		out = append(out, dirEntry{e.Name(), full, isDir, size, mod})
	}
	slices.SortFunc(out, func(a, b dirEntry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	parent := filepath.Dir(dir)
	if parent == dir {
		parent = ""
	}
	return map[string]any{"path": dir, "parent": parent, "file": file, "entries": out}, nil
}

// absPath resolves ~ and paths relative to the launch directory.
func (s *Server) absPath(p string) (string, error) {
	p, err := input.ExpandHome(strings.TrimSpace(p))
	if err != nil {
		return "", err
	}
	if p == "" {
		return "", errors.New("choose a path")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(s.workspace, p)
	}
	return filepath.Clean(p), nil
}

// --- classes ---

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil || id < 0 {
		return 0, httpError(http.StatusNotFound, "unknown class")
	}
	return id, nil
}

func (s *Server) listClasses(r *http.Request, _ none) (any, error) {
	classes, err := s.db.Classes(r.Context())
	if err != nil {
		return nil, err
	}
	homeworks, err := s.db.Homeworks(r.Context())
	if err != nil {
		return nil, err
	}
	legacy := []homeworkDTO{}
	counts := map[int64]int{}
	for _, hw := range homeworks {
		if hw.ClassID == 0 {
			legacy = append(legacy, homeworkOf(hw))
		}
		counts[hw.ClassID]++
	}
	type classSummary struct {
		classDTO
		Homeworks int `json:"homeworks"`
	}
	out := make([]classSummary, 0, len(classes))
	for _, c := range classes {
		out = append(out, classSummary{classOf(c), counts[c.ID]})
	}
	return map[string]any{"classes": out, "legacy": legacy}, nil
}

type classInput struct {
	Name         string `json:"name"`
	CourseNumber string `json:"courseNumber"`
	Term         string `json:"term"`
	Year         int    `json:"year"`
	RosterPath   string `json:"rosterPath"`
}

func (in classInput) summary(id int64) (roster.Summary, error) {
	term, err := roster.ParseTerm(in.Term)
	if err != nil {
		return roster.Summary{}, err
	}
	number := strings.ToUpper(strings.TrimSpace(in.CourseNumber))
	if strings.TrimSpace(in.Name) == "" || number == "" {
		return roster.Summary{}, errors.New("enter a class name and course number")
	}
	if in.Year < 1000 || in.Year > 9999 {
		return roster.Summary{}, errors.New("enter a four-digit academic year")
	}
	return roster.Summary{ID: id, Name: strings.TrimSpace(in.Name), CourseNumber: number, Term: term, Year: in.Year}, nil
}

func (s *Server) readRoster(p string) (input.RosterCSV, error) {
	p, err := s.absPath(p)
	if err != nil {
		return input.RosterCSV{}, err
	}
	return input.ReadRoster(p)
}

func (s *Server) createClass(r *http.Request, in classInput) (any, error) {
	offering, err := in.summary(0)
	if err != nil {
		return nil, err
	}
	var members []grader.Student
	if in.RosterPath != "" {
		csv, err := s.readRoster(in.RosterPath)
		if err != nil {
			return nil, err
		}
		members = csv.Members
	}
	c, err := s.db.NewCourseClass(r.Context(), offering, members...)
	return classOf(c), err
}

func (s *Server) updateClass(r *http.Request, in classInput) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	offering, err := in.summary(id)
	if err != nil {
		return nil, err
	}
	c, err := s.db.UpdateCourseClass(r.Context(), offering)
	return classOf(c), err
}

func (s *Server) deleteClass(r *http.Request, _ none) (any, error) {
	if err := s.confirmDelete(r); err != nil {
		return nil, err
	}
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	homeworks, err := s.db.ClassHomeworks(r.Context(), id)
	if err != nil {
		return nil, err
	}
	for _, hw := range homeworks {
		if sess := s.existingSession(hw.GradebookID()); sess != nil && sess.busy() {
			return nil, httpError(http.StatusConflict, "finish or cancel grading before deleting the class")
		}
	}
	if err := s.db.DeleteCourseClass(r.Context(), id); err != nil {
		return nil, err
	}
	for _, hw := range homeworks {
		s.dropSession(hw.GradebookID())
	}
	return nil, nil
}

func (s *Server) importRoster(r *http.Request, in struct {
	Path string `json:"path"`
}) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	csv, err := s.readRoster(in.Path)
	if err != nil {
		return nil, err
	}
	c, err := s.db.ImportClassRoster(r.Context(), id, csv.Members)
	return classOf(c), err
}

func (s *Server) getClass(r *http.Request, _ none) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	data, err := s.db.CourseWorkspace(r.Context(), id)
	if err != nil {
		return nil, err
	}
	type entry struct {
		Homework homeworkDTO `json:"homework"`
		Graded   int         `json:"graded"`
	}
	homeworks := make([]entry, 0, len(data.Homeworks))
	for _, hw := range data.Homeworks {
		homeworks = append(homeworks, entry{homeworkOf(hw.Homework), hw.Graded})
	}
	return map[string]any{"class": classOf(data.Class), "homeworks": homeworks}, nil
}

func (s *Server) classStudents(r *http.Request, _ none) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	c, err := s.db.Class(r.Context(), id, "")
	return studentsOf(c.Members), err
}

func (s *Server) previewRoster(r *http.Request, in struct {
	Path string `json:"path"`
}) (any, error) {
	csv, err := s.readRoster(in.Path)
	if err != nil {
		return nil, err
	}
	name := csv.ClassHint
	if name == "" {
		base := filepath.Base(in.Path)
		name = strings.NewReplacer("_", " ", "-", " ").Replace(strings.TrimSuffix(base, filepath.Ext(base)))
	}
	_, canSuggest := s.gradingProvider().(agent.ClassNamer)
	return map[string]any{"members": studentsOf(csv.Members), "name": name, "courseNumber": csv.CourseNumber,
		"term": string(csv.Term), "year": csv.Year, "canSuggest": canSuggest}, nil
}

func (s *Server) suggestClassName(r *http.Request, in struct {
	Path string `json:"path"`
}) (any, error) {
	namer, ok := s.gradingProvider().(agent.ClassNamer)
	if !ok {
		return nil, errors.New("the provider cannot suggest class names")
	}
	csv, err := s.readRoster(in.Path)
	if err != nil {
		return nil, err
	}
	model, _ := s.gradingSettings()
	name, err := namer.SuggestClassName(r.Context(), agent.ClassNameRequest{Model: model, Filename: filepath.Base(in.Path), ClassHint: csv.ClassHint})
	return map[string]string{"name": name}, err
}

// --- students ---

func (s *Server) listStudents(r *http.Request, _ none) (any, error) {
	list, err := s.db.StudentProfiles(r.Context())
	return studentsOf(list), err
}

func (s *Server) updateStudent(r *http.Request, in struct {
	Original grader.Student `json:"original"`
	Student  grader.Student `json:"student"`
}) (any, error) {
	if in.Original.ID != r.PathValue("sid") {
		return nil, errors.New("student changed; reopen the directory")
	}
	if in.Original.DisplayID() == "" {
		return nil, errors.New("this legacy roster entry needs an official student ID in its roster CSV")
	}
	var saved grader.Student
	var classID int64
	var err error
	if r.PathValue("cid") != "" {
		classID, err = pathID(r)
		if err != nil {
			return nil, err
		}
		saved, err = s.db.UpdateClassStudent(r.Context(), classID, in.Original, in.Student)
	} else {
		saved, err = s.db.UpdateStudent(r.Context(), in.Original, in.Student)
	}
	if err == nil {
		s.refreshStudentSessions(r.Context(), classID)
	}
	return studentOf(saved), err
}

type impactDTO struct {
	Classes int `json:"classes"`
	Grades  int `json:"grades"`
}

func (s *Server) studentImpact(r *http.Request, _ none) (any, error) {
	impact, err := s.db.StudentImpact(r.Context(), r.PathValue("sid"))
	return impactDTO{impact.Classes, impact.Grades}, err
}

func (s *Server) deleteStudent(r *http.Request, in impactDTO) (any, error) {
	if err := s.confirmDelete(r); err != nil {
		return nil, err
	}
	if err := s.db.DeleteStudent(r.Context(), r.PathValue("sid"), storage.StudentImpact{Classes: in.Classes, Grades: in.Grades}); err != nil {
		return nil, err
	}
	s.refreshStudentSessions(r.Context(), 0)
	return nil, nil
}

func (s *Server) studentHistory(r *http.Request, _ none) (any, error) {
	id := r.PathValue("sid")
	homeworks, err := s.db.StudentHomeworks(r.Context(), id)
	if err != nil {
		return nil, err
	}
	type entry struct {
		Homework homeworkDTO `json:"homework"`
		Record   recordDTO   `json:"record"`
	}
	out := []entry{}
	for _, hw := range homeworks {
		records, err := s.db.StudentRecords(r.Context(), hw.GradebookID(), id)
		if err != nil {
			return nil, err
		}
		for _, record := range records {
			out = append(out, entry{homeworkOf(hw), recordOf(hw, record)})
		}
	}
	return out, nil
}

// --- homework management ---

func (s *Server) createHomework(r *http.Request, in struct {
	Homework grader.Homework `json:"homework"`
}) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return s.addHomework(r.Context(), id, in.Homework)
}

func (s *Server) addHomework(ctx context.Context, classID int64, hw grader.Homework) (any, error) {
	hw.RecordID, hw.DisplayTitle = "", ""
	if classID != 0 {
		var err error
		if hw, err = s.db.HomeworkForClass(ctx, hw, classID); err != nil {
			return nil, err
		}
	}
	if err := s.db.CreateHomework(ctx, hw, s.workspace); err != nil {
		return nil, err
	}
	saved, err := s.db.Homework(ctx, classID, hw.ID)
	return homeworkOf(saved), err
}

func (s *Server) readHomeworkFile(r *http.Request, in struct {
	Path string `json:"path"`
}) (any, error) {
	p, err := s.absPath(in.Path)
	if err != nil {
		return nil, err
	}
	file, err := input.OpenHomework(p)
	if err != nil {
		return nil, err
	}
	return homeworkOf(file.Homework), nil
}

func (s *Server) importHomework(r *http.Request, in struct {
	Path string `json:"path"`
}) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	p, err := s.absPath(in.Path)
	if err != nil {
		return nil, err
	}
	file, err := input.OpenHomework(p)
	if err != nil {
		return nil, err
	}
	return s.addHomework(r.Context(), id, file.Homework)
}

func (s *Server) homeworkFor(r *http.Request) (grader.Homework, error) {
	id, err := pathID(r)
	if err != nil {
		return grader.Homework{}, err
	}
	hw, err := s.db.Homework(r.Context(), id, r.PathValue("hid"))
	if err != nil {
		return hw, &statusError{http.StatusNotFound, err}
	}
	return hw, nil
}

func (s *Server) saveRubric(r *http.Request, in struct {
	Homework grader.Homework `json:"homework"`
	Mode     string          `json:"mode"` // update, replace or copy
	NewID    string          `json:"newId"`
}) (any, error) {
	previous, err := s.homeworkFor(r)
	if err != nil {
		return nil, err
	}
	revised := in.Homework
	revised.ClassID, revised.RecordID, revised.DisplayTitle = previous.ClassID, previous.RecordID, previous.DisplayTitle
	revised.CourseNumber, revised.Term, revised.Year = previous.CourseNumber, previous.Term, previous.Year
	if err := revised.Validate(); err != nil {
		return nil, err
	}
	if in.Mode == "copy" {
		revised.ID = strings.TrimSpace(in.NewID)
		if revised.ID == "" || revised.ID == previous.ID {
			return nil, errors.New("enter a new homework ID for the copy")
		}
		revised.RecordID = ""
		return s.addHomework(r.Context(), previous.ClassID, revised)
	}
	revised.ID = previous.ID
	err = s.applyRubric(r.Context(), previous, revised, in.Mode == "replace")
	var conflict *storage.GradedQuestionConflict
	if errors.As(err, &conflict) {
		return nil, &statusError{http.StatusConflict, err}
	}
	if err != nil {
		return nil, err
	}
	saved, err := s.db.Homework(r.Context(), previous.ClassID, previous.ID)
	return homeworkOf(saved), err
}

func (s *Server) renameHomework(r *http.Request, in struct {
	Name string `json:"name"`
}) (any, error) {
	hw, err := s.homeworkFor(r)
	if err != nil {
		return nil, err
	}
	if err := s.db.RenameHomework(r.Context(), hw, in.Name); err != nil {
		return nil, err
	}
	if sess := s.existingSession(hw.GradebookID()); sess != nil {
		sess.reload(r.Context())
	}
	return nil, nil
}

func (s *Server) deleteHomework(r *http.Request, _ none) (any, error) {
	if err := s.confirmDelete(r); err != nil {
		return nil, err
	}
	hw, err := s.homeworkFor(r)
	if err != nil {
		return nil, err
	}
	if sess := s.existingSession(hw.GradebookID()); sess != nil && sess.busy() {
		return nil, httpError(http.StatusConflict, "finish or cancel grading before deleting the homework")
	}
	if err := s.db.SoftDeleteHomework(r.Context(), hw); err != nil {
		return nil, err
	}
	s.dropSession(hw.GradebookID())
	return nil, nil
}

func (s *Server) dropSession(key string) {
	s.mu.Lock()
	sess := s.sessions[key]
	delete(s.sessions, key)
	s.mu.Unlock()
	if sess != nil {
		sess.close()
	}
}

func (s *Server) refreshStudentSessions(ctx context.Context, classID int64) {
	s.mu.Lock()
	sessions := make([]*session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()
	for _, sess := range sessions {
		if classID == 0 || sess.belongsToClass(classID) {
			sess.refreshRecords(ctx)
		}
	}
}

func (s *Server) recycleBin(r *http.Request, _ none) (any, error) {
	return s.db.RecycleBin(r.Context())
}

func (s *Server) restoreRecycledItem(r *http.Request, in struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}) (any, error) {
	if err := s.db.Restore(r.Context(), in.Kind, in.ID); err != nil {
		return nil, err
	}
	if in.Kind == "enrollment" || in.Kind == "student" || in.Kind == "submission" || in.Kind == "annotation" {
		s.refreshStudentSessions(r.Context(), 0)
	}
	return nil, nil
}

func (s *Server) beginDelete(r *http.Request, in struct {
	Path string `json:"path"`
}) (any, error) {
	target, err := url.PathUnescape(in.Path)
	if err != nil || len(target) > 2048 || !strings.HasPrefix(target, "/api/") {
		return nil, errors.New("invalid deletion target")
	}
	return map[string]string{"confirmation": s.deletions.Begin(target)}, nil
}

func (s *Server) confirmDelete(r *http.Request) error {
	if !s.deletions.Consume(r.Header.Get("X-Grader-Delete-Token"), r.URL.Path) {
		return httpError(http.StatusPreconditionRequired, "confirm the deletion again before moving this item to the recycle bin")
	}
	return nil
}
