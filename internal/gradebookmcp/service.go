package gradebookmcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirily11/ai-grader/internal/storage"
)

// DefaultPort is the initial port for the local gradebook MCP listener.
const DefaultPort = 8765

// Settings controls whether and where the local gradebook MCP listener runs.
type Settings struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"`
}

// Service runs one local HTTP listener for the lifetime of the app.
// A mutex serializes changes to the listener and its settings.
type Service struct {
	mu        sync.Mutex
	gate      *sync.RWMutex
	endpoint  http.Handler
	addFile   SubmissionFileAdder
	workspace string
	path      string
	settings  Settings
	server    *http.Server
	listener  net.Listener
	err       error
}

// Open loads the workspace's MCP settings and starts the listener if enabled.
func Open(db *storage.Store, workspace string) *Service {
	return OpenWithGate(db, workspace, new(sync.RWMutex), nil)
}

// OpenWithGate shares the activation barrier with web requests and grading.
func OpenWithGate(db *storage.Store, workspace string, gate *sync.RWMutex, addFile SubmissionFileAdder) *Service {
	s := &Service{gate: gate, endpoint: handler(db, workspace, addFile), addFile: addFile, workspace: workspace, path: filepath.Join(workspace, ".grader-mcp.json"), settings: Settings{Port: DefaultPort}}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s
	}
	if err != nil {
		s.err = fmt.Errorf("read MCP settings: %w", err)
		return s
	}
	var saved Settings
	if err := json.Unmarshal(data, &saved); err != nil || !validPort(saved.Port) {
		s.err = errors.New("invalid saved MCP settings")
		return s
	}
	s.settings = saved
	if saved.Enabled {
		s.server, s.listener, s.err = s.listen(saved.Port)
		if s.err == nil {
			go s.server.Serve(s.listener)
		}
	}
	return s
}

// Settings returns the current gradebook MCP configuration.
func (s *Service) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

// StartupError returns the error from loading settings or starting the configured listener.
func (s *Service) StartupError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// URL returns the active MCP endpoint, or an empty string if the listener is stopped.
func (s *Service) URL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.server == nil {
		return ""
	}
	return "http://" + s.server.Addr + "/mcp"
}

func validPort(port int) bool { return port >= 1 && port <= 65535 }

// Apply keeps the previous listener active if binding or saving fails.
func (s *Service) Apply(settings Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validPort(settings.Port) {
		return errors.New("enter a port from 1 to 65535")
	}
	var next *http.Server
	var listener net.Listener
	if settings.Enabled {
		if s.server != nil && s.settings.Port == settings.Port {
			next = s.server
		} else {
			var err error
			next, listener, err = s.listen(settings.Port)
			if err != nil {
				return err
			}
		}
	}
	if err := saveSettings(s.path, settings); err != nil {
		if listener != nil {
			listener.Close()
		}
		return fmt.Errorf("save MCP settings: %w", err)
	}
	if s.server != next {
		s.close()
	}
	s.settings, s.server, s.err = settings, next, nil
	if listener != nil {
		s.listener = listener
		go next.Serve(listener)
	}
	return nil
}

// Close shuts down the local MCP listener.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.close()
}

func (s *Service) close() {
	if s.server != nil {
		s.listener.Close()
		s.server.Close()
		s.server = nil
		s.listener = nil
	}
}

func (s *Service) listen(port int) (*http.Server, net.Listener, error) {
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	listener, err := net.Listen("tcp4", address)
	if err != nil {
		return nil, nil, fmt.Errorf("start MCP on port %d: %w", port, err)
	}
	return &http.Server{Addr: address, Handler: http.HandlerFunc(s.serve), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}, listener, nil
}

// PrepareReplacement builds a fresh MCP session namespace. The caller holds
// the exclusive activation barrier until the replacement is committed.
func (s *Service) PrepareReplacement(db *storage.Store) func() {
	next := handler(db, s.workspace, s.addFile)
	return func() { s.endpoint = next }
}

func (s *Service) serve(w http.ResponseWriter, r *http.Request) {
	// Responses use JSON. A standalone SSE connection would pin a retired database.
	if r.Method == http.MethodGet {
		w.Header().Set("Allow", "POST, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	s.gate.RLock()
	defer s.gate.RUnlock()
	if r.Context().Err() == nil {
		s.endpoint.ServeHTTP(w, r)
	}
}

func handler(db *storage.Store, workspace string, addFile SubmissionFileAdder) http.Handler {
	server := newServer(db, workspace, db.UpdateHomework)
	if addFile != nil {
		registerSubmissionFile(server, addFile)
	}
	transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		JSONResponse: true, SessionTimeout: 10 * time.Minute,
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		transport.ServeHTTP(w, r)
	})
	return mux
}

func saveSettings(path string, settings Settings) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".grader-mcp-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(settings)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
