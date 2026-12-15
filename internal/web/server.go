// Package web serves the grader's browser interface and its JSON API. The
// server binds to loopback only and rejects cross-site requests, so other web
// pages cannot read submissions or change grades.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/confirmation"
	"github.com/sirily11/ai-grader/internal/gradebookmcp"
	"github.com/sirily11/ai-grader/internal/runner"
	"github.com/sirily11/ai-grader/internal/storage"
)

// Options configures a Server.
type Options struct {
	DB          *storage.Store
	Sandboxes   *runner.Manager
	Provider    agent.Provider
	Claude      agent.Chatter         // Optional Claude Code backend for assistant and export chat.
	Runtimes    *agent.RuntimeManager // Optional manager for Codex, Claude Code, and ACP clients.
	MCP         *gradebookmcp.Service
	Workspace   string            // Launch directory, used for workspace settings and relative paths.
	Sources     SourcePreferences // Scoped to the active connection when using a vault.
	Model       string            // Preset grading model, empty for the provider default.
	RunCode     bool
	Concurrency int
	UI          fs.FS // Built single-page app. Nil serves a placeholder page.

	SubmissionDirectory string // Local storage for files explicitly added to individual students.
}

// SourcePreferences provides persistence for a homework's submission and reference paths.
type SourcePreferences interface {
	Source(homework string) (string, string)
	SetSource(homework, path, reference string) error
}

// Server owns per-homework grading sessions for the life of the process.
type Server struct {
	ctx       context.Context
	stop      context.CancelFunc
	db        *storage.Store
	provider  agent.Provider
	claude    agent.Chatter
	runtimes  *agent.RuntimeManager
	mcp       *gradebookmcp.Service
	workspace string
	sandboxes *runner.Manager
	workers   sync.WaitGroup
	closed    bool
	runCode   bool
	ui        fs.FS

	submissionDirectory string

	mu            sync.Mutex // Guards sessions. Acquire before a session's mutex.
	sessions      map[string]*session
	downloads     sync.Map // One-time export tickets, keyed by a random token.
	deletions     confirmation.Deletions
	notifyMu      sync.Mutex // Leaf lock for gradebook-wide grading completion subscribers.
	notifySeq     uint64
	notifyWaiters map[chan gradingCompleteEvent]struct{}

	settingsMu   sync.Mutex // Leaf lock for grading settings.
	team         gradingTeam
	gradingAgent string
	model        string
	concurrency  int
	prefs        *preferences
	sources      SourcePreferences
}

const maxConcurrency = 16

// New creates a server. ctx bounds every grading turn it starts.
func New(ctx context.Context, opts Options) *Server {
	ctx, cancel := context.WithCancel(ctx)
	s := &Server{ctx: ctx, stop: cancel, sandboxes: opts.Sandboxes, db: opts.DB, provider: opts.Provider, claude: opts.Claude, runtimes: opts.Runtimes, mcp: opts.MCP, workspace: opts.Workspace,
		runCode: opts.RunCode, ui: opts.UI, model: opts.Model, sessions: map[string]*session{},
		notifyWaiters: map[chan gradingCompleteEvent]struct{}{}}
	s.prefs = loadPreferences(opts.Workspace)
	s.submissionDirectory = opts.SubmissionDirectory
	if s.submissionDirectory == "" {
		s.submissionDirectory = filepath.Join(opts.Workspace, ".grader-submissions")
	}
	s.sources = opts.Sources
	s.team = s.prefs.data.Team
	s.gradingAgent = s.prefs.GradingAgent()
	s.concurrency = opts.Concurrency
	if s.concurrency <= 0 {
		s.concurrency = s.prefs.Concurrency()
	}
	if s.model == "" {
		s.model = s.prefs.Model()
	}
	s.concurrency = max(1, min(s.concurrency, maxConcurrency))
	return s
}

func (s *Server) claudeBackend() agent.Chatter {
	if s.claude != nil {
		return s.claude
	}
	if s.runtimes != nil {
		if bin := s.runtimes.ResolveClaude(); bin != "" {
			return agent.Claude{Binary: bin}
		}
	}
	return nil
}

func (s *Server) gradingProvider() agent.Provider {
	s.settingsMu.Lock()
	selected := s.gradingAgent
	s.settingsMu.Unlock()
	if id, ok := agent.ParseACPAgent(selected); ok && s.runtimes != nil && s.runtimes.ACP != nil {
		return s.runtimes.ACP.Provider(id)
	}
	return s.provider
}

// Close stops admission to the old gradebook and joins in-flight writes and
// sandbox disposal before its caller releases the database.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	s.stop()
	for _, sess := range s.sessions {
		sess.close()
	}
	s.mu.Unlock()
	s.workers.Wait()
}

// GradingActive reports whether any homework session has active grading work.
func (s *Server) GradingActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.sessions {
		if sess.busy() {
			return true
		}
	}
	return false
}

// Handler returns the HTTP handler for the API and the UI.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)
	mux.Handle("/", UIHandler(s.ui))
	return guard(mux)
}

// guard rejects DNS rebinding and cross-site requests.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && host != "127.0.0.1" && host != "::1" && host != "[::1]" {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "cross-site request rejected", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodDelete {
				// A JSON content type forces a CORS preflight for cross-origin pages.
				if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
					writeError(w, http.StatusUnsupportedMediaType, errors.New("expected JSON"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// UIHandler serves the application assets and the entry page for client-side routes.
func UIHandler(ui fs.FS) http.Handler {
	if ui == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, placeholder)
		})
	}
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" {
			if info, err := fs.Stat(ui, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		// Client-side routes load the app shell.
		index, err := fs.ReadFile(ui, "index.html")
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, placeholder)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(index)
	})
}

const placeholder = `<!doctype html><meta charset="utf-8"><title>AI Grader</title>
<body style="font-family:system-ui;padding:3rem"><h1>AI Grader</h1>
<p>The web interface has not been built. Run <code>make build</code>, or start the Vite dev server in <code>web/</code> with <code>npm run dev</code>.</p></body>`

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

// statusError carries an HTTP status through handler helpers.
type statusError struct {
	status int
	err    error
}

func (e *statusError) Error() string { return e.err.Error() }
func (e *statusError) Unwrap() error { return e.err }

func httpError(status int, format string) error {
	return &statusError{status, errors.New(format)}
}

func respond(w http.ResponseWriter, v any, err error) {
	if err != nil {
		status := http.StatusBadRequest
		var se *statusError
		if errors.As(err, &se) {
			status = se.status
		} else if errors.Is(err, context.Canceled) {
			status = 499
		}
		if status == http.StatusServiceUnavailable {
			w.Header().Set("Retry-After", "2")
		}
		writeError(w, status, err)
		return
	}
	if v == nil {
		v = map[string]bool{"ok": true}
	}
	writeJSON(w, http.StatusOK, v)
}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(v); err != nil {
		return httpError(http.StatusBadRequest, "invalid request body: "+err.Error())
	}
	return nil
}

// handle adapts a typed JSON handler.
func handle[I any](fn func(*http.Request, I) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if r.Method != http.MethodGet && r.Method != http.MethodDelete && r.ContentLength != 0 {
			if err := decode(r, &in); err != nil {
				respond(w, nil, err)
				return
			}
		}
		v, err := fn(r, in)
		respond(w, v, err)
	}
}

type none struct{}
