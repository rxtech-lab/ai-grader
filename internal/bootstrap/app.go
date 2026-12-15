// Package bootstrap owns the loopback UI while gradebook services are locked,
// connecting, or being replaced.
package bootstrap

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/buildinfo"
	"github.com/sirily11/ai-grader/internal/gradebookmcp"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/passkey"
	"github.com/sirily11/ai-grader/internal/storage"
	"github.com/sirily11/ai-grader/internal/vault"
	"github.com/sirily11/ai-grader/internal/web"
)

type generation struct {
	db      *storage.Store
	app     *web.Server
	handler http.Handler
	cancel  context.CancelFunc
	streams sync.WaitGroup
}

func (g *generation) close() {
	if g != nil {
		g.cancel()
		g.streams.Wait()
		g.app.Close()
		g.db.Close()
	}
}

// App manages database activation, authentication, and routing for the local service.
type App struct {
	desktopToken           string
	relaunch               bool
	ctx                    context.Context
	opts                   web.Options
	dir, origin            string
	auth                   *passkey.Broker
	github                 *githubConnection
	ui, containers, agents http.Handler
	access                 sync.RWMutex // Every web or MCP write takes a read lease.
	active                 *generation
	mcp                    *gradebookmcp.Service
	mu                     sync.RWMutex // Status remains readable during a slow activation.
	state                  State
}

// State is the database status exposed to clients.
type State struct {
	GradebookID string   `json:"gradebookId,omitempty"`
	State       string   `json:"state"`
	Error       string   `json:"error,omitempty"`
	Generation  string   `json:"generation"`
	Active      string   `json:"active,omitempty"`
	Profiles    []string `json:"profiles"`
	Unlocked    bool     `json:"unlocked"`
	Detected    string   `json:"detected,omitempty"`
	Legacy      string   `json:"legacy,omitempty"`
	Migrations  []int    `json:"migrations,omitempty"`
}
type draft struct {
	Profile    vault.Profile `json:"profile"`
	Key        string        `json:"key"`
	Create     bool          `json:"create"`
	Generation string        `json:"generation"`
}

// New initializes the local service and discovers candidate database files.
func New(ctx context.Context, opts web.Options, dir, origin, desktopToken string) (*App, error) {
	b, err := passkey.New(dir, origin, desktopToken)
	if err != nil {
		return nil, err
	}
	a := &App{desktopToken: desktopToken, ctx: ctx, opts: opts, dir: dir, origin: origin, auth: b, ui: web.UIHandler(opts.UI)}
	a.containers = web.ContainerHandler(opts.Sandboxes, func() bool { return a.snapshot().State == "Ready" })
	a.agents = web.AgentHandler(opts.Runtimes)
	a.state.State = "Setup required"
	a.state.Generation = rand.Text()
	if locked, _, err := b.Status(); locked || err != nil {
		a.state.State = "Locked"
		if err != nil {
			a.state.Error = err.Error()
		}
	}
	for _, f := range []struct {
		name  string
		field *string
	}{{"grader.db", &a.state.Detected}, {".env", &a.state.Legacy}} {
		path := filepath.Join(opts.Workspace, f.name)
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			*f.field = path
		}
	}
	return a, nil
}

// SetDevelopmentUI is configured before serving the first request.
func (a *App) SetDevelopmentUI(handler http.Handler) { a.ui = handler }

// Close shuts down the active gradebook, MCP listener, and passkey broker.
func (a *App) Close() {
	a.access.Lock()
	defer a.access.Unlock()
	if a.mcp != nil {
		a.mcp.Close()
	}
	a.active.close()
	a.auth.Close()
}
func (a *App) snapshot() State { a.mu.RLock(); defer a.mu.RUnlock(); return a.state }

// Busy reports whether the active gradebook has grading work in progress.
func (a *App) Busy() bool {
	a.access.RLock()
	defer a.access.RUnlock()
	return a.active != nil && a.active.app.GradingActive()
}

func jsonResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, code int, message string) {
	jsonResponse(w, code, map[string]string{"error": message})
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	if "http://"+r.Host != a.origin {
		host, port, err := net.SplitHostPort(r.Host)
		ip := net.ParseIP(host)
		// Redirect loopback navigations only. Never forward a credential or request body.
		if err == nil && ip.IsLoopback() && strings.HasSuffix(a.origin, ":"+port) && r.Method == "GET" && !strings.HasPrefix(r.URL.Path, "/api/") {
			http.Redirect(w, r, a.origin+(&url.URL{Path: r.URL.Path}).EscapedPath(), http.StatusFound)
			return
		}
		failure(w, 403, "use the canonical Grader address")
		return
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" && (r.Method != "GET" || strings.HasPrefix(r.URL.Path, "/api/")) {
		failure(w, 403, "cross-site request rejected")
		return
	}
	p := r.URL.Path
	if p == "/api/desktop/prepare-relaunch" {
		if r.Method != "POST" || r.Header.Get("Origin") != a.origin || a.desktopToken == "" ||
			subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Grader-Desktop")), []byte(a.desktopToken)) != 1 {
			failure(w, 403, "desktop session required")
			return
		}
		a.access.Lock()
		ready := a.active == nil || !a.active.app.GradingActive()
		if ready {
			a.relaunch = true
		}
		a.access.Unlock()
		jsonResponse(w, 200, map[string]bool{"ready": ready})
		return
	}
	if strings.Contains(p, "/files/") {
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
	}
	if !strings.HasPrefix(p, "/api/") {
		a.ui.ServeHTTP(w, r)
		return
	}
	if strings.HasPrefix(p, "/api/passkey/") {
		a.auth.ServeHTTP(w, r)
		return
	}
	write := r.Method != "GET" && r.Method != "HEAD"
	if write && (r.Header.Get("Origin") != a.origin || !a.auth.Valid(r)) {
		failure(w, 403, "open a current local administrative session")
		return
	}
	switch {
	case p == "/api/build" && r.Method == "GET":
		jsonResponse(w, 200, buildinfo.Current())
	case p == "/api/grading-active" && r.Method == "GET":
		jsonResponse(w, 200, map[string]bool{"active": a.Busy()})
	case p == "/api/github" || strings.HasPrefix(p, "/api/github/"):
		if !a.auth.Valid(r) {
			failure(w, 403, "open a local administrative session")
			return
		}
		a.access.RLock()
		defer a.access.RUnlock()
		if write && a.relaunch {
			failure(w, 503, "Grader is installing an update")
			return
		}
		a.githubSettings(w, r)
	case p == "/api/containers" || strings.HasPrefix(p, "/api/containers/"):
		if !a.auth.Valid(r) {
			failure(w, 403, "open a local administrative session")
			return
		}
		a.containers.ServeHTTP(w, r)
	case p == "/api/agents" || strings.HasPrefix(p, "/api/agents/") || p == "/api/acp" || strings.HasPrefix(p, "/api/acp/"):
		if !a.auth.Valid(r) {
			failure(w, 403, "open a local administrative session")
			return
		}
		a.agents.ServeHTTP(w, r)
	case p == "/api/database" || strings.HasPrefix(p, "/api/database/"):
		if !a.auth.Valid(r) {
			failure(w, 403, "open a local administrative session")
			return
		}
		a.database(w, r)
	default:
		a.serveGradebook(w, r, write)
	}
}

func (a *App) serveGradebook(w http.ResponseWriter, r *http.Request, write bool) {
	// Events may remain open forever. Join their handlers after canceling the
	// old generation. Finite requests always finish before a switch can start.
	a.access.RLock()
	g := a.active
	if a.relaunch && write {
		a.access.RUnlock()
		failure(w, 503, "Grader is installing an update")
		return
	}
	if g == nil {
		a.access.RUnlock()
		w.Header().Set("Retry-After", "1")
		failure(w, 503, "connect a gradebook to continue")
		return
	}
	gen := r.Header.Get("X-Grader-Generation")
	if gen == "" {
		gen = r.URL.Query().Get("generation")
	}
	if (gen != "" || write || strings.HasSuffix(r.URL.Path, "/events")) && gen != a.snapshot().Generation {
		a.access.RUnlock()
		failure(w, 409, "the active gradebook changed; reload this window")
		return
	}
	if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/events") {
		g.streams.Add(1)
		a.access.RUnlock()
		defer g.streams.Done()
	} else {
		defer a.access.RUnlock()
	}
	g.handler.ServeHTTP(w, r)
}

func (a *App) database(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && r.URL.Path == "/api/database" {
		state := a.snapshot()
		_, state.Unlocked, _ = a.auth.Status()
		if state.Unlocked {
			_ = a.auth.WithOpen(func(v *vault.Opened) error {
				state.Profiles = slices.Sorted(maps.Keys(v.Contents.Profiles))
				if state.Active == "" {
					state.Active = v.Contents.Active
				}
				return nil
			})
		}
		jsonResponse(w, 200, state)
		return
	}
	if r.Method != "POST" {
		failure(w, 405, "expected POST")
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		failure(w, 415, "expected JSON")
		return
	}
	var in draft
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&in); err != nil {
		failure(w, 400, "invalid connection request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	switch r.URL.Path {
	case "/api/database/import":
		p, err := importLegacy(a.opts.Workspace)
		if err != nil {
			failure(w, 400, err.Error())
			return
		}
		jsonResponse(w, 200, p)
	case "/api/database/edit":
		if in.Key == "" {
			failure(w, 400, "choose a saved connection")
			return
		}
		p, err := a.profile(draft{Key: in.Key})
		if err != nil {
			failure(w, 400, err.Error())
			return
		}
		jsonResponse(w, 200, p)
	case "/api/database/probe":
		p, err := a.profile(in)
		if err != nil {
			failure(w, 400, err.Error())
			return
		}
		res, err := storage.Probe(ctx, p)
		if err != nil {
			failure(w, 400, err.Error())
			return
		}
		jsonResponse(w, 200, res)
	case "/api/database/reset", "/api/database/activate":
		a.access.Lock()
		defer a.access.Unlock()
		if in.Generation != a.snapshot().Generation {
			failure(w, 409, "the active gradebook changed; reload this window")
			return
		}
		if a.active != nil && a.active.app.GradingActive() {
			failure(w, 409, "finish or cancel grading before changing connections")
			return
		}
		if r.URL.Path == "/api/database/reset" {
			if err := a.auth.Reset(); err != nil {
				failure(w, 500, "could not delete saved connections: "+err.Error())
				return
			}
			if a.github != nil {
				a.github.clearFlow()
			}
			if a.mcp != nil {
				a.mcp.Close()
				a.mcp = nil
			}
			a.active.close()
			a.active = nil
			a.mu.Lock()
			a.state.State, a.state.Error, a.state.Active, a.state.Generation = "Setup required", "", "", rand.Text()
			a.state.Profiles = nil
			a.state.Migrations = nil
			a.state.GradebookID = ""
			a.mu.Unlock()
		} else {
			err := a.activate(ctx, in, false)
			if err != nil {
				failure(w, 400, err.Error())
				return
			}
		}
		jsonResponse(w, 200, a.snapshot())
	default:
		failure(w, 404, "unknown database operation")
	}
}
func (a *App) profile(d draft) (vault.Profile, error) {
	if d.Key == "" && d.Profile.Kind != "" {
		return d.Profile, nil
	}
	var p vault.Profile
	err := a.auth.WithOpen(func(v *vault.Opened) error {
		key := d.Key
		if key == "" {
			key = v.Contents.Active
		}
		var ok bool
		p, ok = v.Contents.Profiles[key]
		if !ok {
			return errors.New("select a saved connection or enter its details")
		}
		return nil
	})
	return p, err
}

// CLI activates an explicitly requested local SQLite destination without
// enrolling, reading, or modifying saved profiles.
func (a *App) CLI(ctx context.Context, path string) error {
	a.access.Lock()
	defer a.access.Unlock()
	return a.activate(ctx, draft{Profile: vault.Profile{Kind: "sqlite", Location: path}, Create: true}, true)
}

// activate is called with the exclusive web/MCP barrier. The old service is
// usable again on every pre-commit failure, including a vault write failure.
func (a *App) activate(ctx context.Context, in draft, cli bool) (retErr error) {
	p, err := a.profile(in)
	if err != nil {
		return err
	}
	if !cli {
		if err := a.auth.WithOpen(func(*vault.Opened) error { return nil }); err != nil {
			return err
		}
		if p.Kind == "sqlite" {
			p.Location, err = storage.SQLitePath(p.Location)
			if err != nil {
				return err
			}
		}
	}
	a.mu.Lock()
	a.state.State = "Connecting"
	a.state.Error = ""
	a.state.Migrations = nil
	a.mu.Unlock()
	var committed []int
	defer func() {
		if retErr == nil {
			return
		}
		if len(committed) > 0 {
			retErr = fmt.Errorf("%w (candidate migrations committed: %v)", retErr, committed)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.state.State = "Connection failed"
		if a.active != nil {
			a.state.State = "Ready"
		}
		a.state.Error = retErr.Error()
		a.state.Migrations = committed
	}()
	var db *storage.Store
	if cli {
		db, committed, err = storage.ActivateSQLiteCLI(ctx, p.Location)
	} else {
		db, committed, err = storage.Activate(ctx, p, in.Create)
	}
	if err != nil {
		return err
	}
	bookID, err := db.Identity(ctx)
	if err != nil {
		db.Close()
		return err
	}
	service := a.mcp
	swap := func() {}
	if service == nil {
		service = gradebookmcp.OpenWithGate(db, a.opts.Workspace, &a.access, a.addSubmissionFile)
		if err := service.StartupError(); err != nil {
			service.Close()
			db.Close()
			return err
		}
	} else {
		swap = service.PrepareReplacement(db)
	}
	gctx, cancel := context.WithCancel(a.ctx)
	opts := a.opts
	opts.DB = db
	opts.MCP = service
	opts.SubmissionDirectory = filepath.Join(a.dir, ".grader-submissions")
	key := p.Key()
	if !cli {
		opts.Sources = profileSources{broker: a.auth, dir: a.dir, profile: key}
	}
	app := web.New(gctx, opts)
	next := &generation{db: db, app: app, handler: app.Handler(), cancel: cancel}
	profiles := []string{}
	if cli {
		key = "local-cli"
	} else {
		err = a.auth.WithOpen(func(v *vault.Opened) error {
			contents := v.Contents.Select(p)
			profiles = slices.Sorted(maps.Keys(contents.Profiles))
			if key == v.Contents.Active && v.Contents.Profiles[key] == p {
				return nil
			}
			return v.Save(a.dir, contents)
		})
		if err != nil {
			next.close()
			if a.mcp == nil {
				service.Close()
			}
			return err
		}
	}
	old := a.active
	swap()
	a.active = next
	a.mcp = service
	old.close()
	a.mu.Lock()
	a.state.State, a.state.Active, a.state.Generation = "Ready", key, rand.Text()
	a.state.GradebookID = bookID
	a.state.Profiles, a.state.Migrations = profiles, committed
	a.mu.Unlock()
	return nil
}

// The MCP request holds the activation barrier while resolving the active app.
func (a *App) addSubmissionFile(ctx context.Context, classID int64, homeworkID, studentID string, file agent.ChatAttachment) (grader.Student, bool, error) {
	if a.active == nil {
		return grader.Student{}, false, errors.New("open a gradebook before adding a submission file")
	}
	return a.active.app.AddSubmissionFile(ctx, classID, homeworkID, studentID, file)
}

// Source paths travel with their saved database across working directories.
// The caller holds an active-generation lease for the whole web request.
type profileSources struct {
	broker       *passkey.Broker
	dir, profile string
}

func (s profileSources) Source(homework string) (string, string) {
	var source vault.SubmissionSource
	_ = s.broker.WithOpen(func(v *vault.Opened) error {
		source = v.Contents.Sources[s.profile][homework]
		return nil
	})
	return source.Path, source.Reference
}

func (s profileSources) SetSource(homework, path, reference string) error {
	return s.broker.WithOpen(func(v *vault.Opened) error {
		if v.Contents.Active != s.profile {
			return errors.New("the active gradebook changed")
		}
		source := vault.SubmissionSource{Path: path, Reference: reference}
		if v.Contents.Sources[s.profile][homework] == source {
			return nil
		}
		return v.Save(s.dir, v.Contents.WithSource(s.profile, homework, source))
	})
}
