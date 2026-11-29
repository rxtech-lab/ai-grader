// This executable is bundled only in the disposable desktop integration test.
// It runs the real bootstrap, passkey broker, gradebook and browser app. The
// harness can observe delivery of its own handoff to a virtual authenticator.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/bootstrap"
	"github.com/sirily11/ai-grader/internal/grader"
	"github.com/sirily11/ai-grader/internal/input"
	"github.com/sirily11/ai-grader/internal/web"
	frontend "github.com/sirily11/ai-grader/web"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type capture struct {
	http.ResponseWriter
	data bytes.Buffer
}

// The test controls when a grade completes so a real local event connection
// can drop between two generations without relying on an external AI account.
type gradingFixture struct{ dir string }

func (fixture gradingFixture) Grade(ctx context.Context, request agent.Request, progress func(string)) (grader.Result, error) {
	score := 4.0
	if request.RegradeInstruction == "Current run" {
		score = 9
	}
	grade := grader.Grade{Index: 0, Score: score, Feedback: request.RegradeInstruction}
	if err := request.Events(agent.Event{Kind: agent.EventGrade, Grade: grade}); err != nil {
		return grader.Result{}, err
	}
	ticker := time.NewTicker(60 * time.Millisecond)
	defer ticker.Stop()
	for {
		if os.Remove(filepath.Join(fixture.dir, "finish-grade")) == nil {
			return grader.Result{Grades: []grader.Grade{grade}, Feedback: grade.Feedback}, nil
		}
		select {
		case <-ctx.Done():
			return grader.Result{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (c *capture) Write(b []byte) (int, error) { c.data.Write(b); return c.ResponseWriter.Write(b) }

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "loopback address")
	dir := flag.String("data-dir", "", "isolated installation")
	flag.Bool("no-open", true, "native host opens browser")
	flag.Parse()
	probe := os.Getenv("GRADER_PROBE_DIR")
	if probe == "" && *dir != "" {
		parent := filepath.Dir(*dir)
		if _, err := os.Stat(filepath.Join(parent, "verification-run")); err == nil {
			probe = parent
			_ = os.Setenv("GRADER_PROBE_DIR", probe)
		}
	}
	if probe == "" || *dir == "" {
		panic("missing disposable installation")
	}
	_, discoveryFile := os.Stat(filepath.Join(probe, "check-graphical-tools"))
	if os.Getenv("GRADER_TEST_DISCOVERY") == "1" || discoveryFile == nil {
		checks := make(map[string]bool)
		for _, tool := range []string{"codex", "pdftoppm"} {
			_, err := exec.LookPath(tool)
			checks[tool] = err == nil
		}
		checks["soffice"] = input.OfficeExecutable() != ""
		if output, err := agent.CLICommand(context.Background(), "codex", "codex", "--version").Output(); err == nil {
			checks["codex version"] = len(output) > 0
		}
		data, _ := json.Marshal(checks)
		_ = os.WriteFile(filepath.Join(probe, "graphical-tools"), data, 0600)
	}
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		panic(err)
	}
	defer l.Close()
	origin := fmt.Sprintf("http://localhost:%d", l.Addr().(*net.TCPAddr).Port)
	token := os.Getenv("GRADER_DESKTOP_LAUNCH_TOKEN")
	os.Unsetenv("GRADER_DESKTOP_LAUNCH_TOKEN")
	defer func() { _ = os.Remove(filepath.Join(probe, "origin")) }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app, err := bootstrap.New(ctx, web.Options{Workspace: probe, UI: frontend.FS(), Provider: gradingFixture{probe}}, *dir, origin, token)
	if err != nil {
		panic(err)
	}
	defer app.Close()
	go func() {
		ticker := time.NewTicker(70 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if os.Remove(filepath.Join(probe, "prepare-relaunch")) != nil {
					continue
				}
				req, _ := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/api/desktop/prepare-relaunch", nil)
				req.Header.Set("Origin", origin)
				req.Header.Set("X-Grader-Desktop", token)
				if reply, e := http.DefaultClient.Do(req); e == nil {
					data, _ := io.ReadAll(reply.Body)
					reply.Body.Close()
					_ = os.WriteFile(filepath.Join(probe, "relaunch-result"), data, 0600)
				}
			}
		}
	}()
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/desktop/prepare-relaunch" && r.Header.Get("User-Agent") != "Go-http-client/1.1" {
			c := &capture{ResponseWriter: w}
			app.ServeHTTP(c, r)
			_ = os.WriteFile(filepath.Join(probe, "updater-permission"), c.data.Bytes(), 0600)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/events") && strings.Contains(r.URL.Path, "/homeworks/") {
			offline := filepath.Join(probe, "events-offline")
			if _, err := os.Stat(offline); err == nil {
				http.Error(w, "test connection offline", 503)
				return
			}
			stream, stop := context.WithCancel(r.Context())
			defer stop()
			go func() {
				ticker := time.NewTicker(50 * time.Millisecond)
				defer ticker.Stop()
				for {
					select {
					case <-stream.Done():
						return
					case <-ticker.C:
						if _, err := os.Stat(offline); err == nil {
							stop()
							_ = os.WriteFile(filepath.Join(probe, "disconnected-stream"), nil, 0600)
							return
						}
					}
				}
			}()
			app.ServeHTTP(w, r.WithContext(stream))
			return
		}
		if r.URL.Path == "/api/passkey/cancel" {
			app.ServeHTTP(w, r)
			_ = os.WriteFile(filepath.Join(probe, "canceled-handoff"), nil, 0600)
			return
		}
		if r.URL.Path == "/api/passkey/complete" && os.Remove(filepath.Join(probe, "stop-during-unlock")) == nil {
			_ = os.WriteFile(filepath.Join(probe, "stopped-during-unlock"), nil, 0600)
			os.Exit(86)
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/score") {
			if os.Remove(filepath.Join(probe, "delay-score")) == nil {
				_ = os.WriteFile(filepath.Join(probe, "score-in-flight"), nil, 0600)
				for i := 0; i < 400; i++ {
					if os.Remove(filepath.Join(probe, "fail-score")) == nil {
						break
					}
					select {
					case <-r.Context().Done():
						return
					case <-time.After(100 * time.Millisecond):
					}
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":"Test score rejected"}`)
				return
			}
		}
		if r.URL.Path == "/api/passkey/handoff" {
			c := &capture{ResponseWriter: w}
			app.ServeHTTP(c, r)
			var result struct{ URL string }
			if json.Unmarshal(c.data.Bytes(), &result) == nil && result.URL != "" {
				_ = os.WriteFile(filepath.Join(probe, "handoff"), []byte(result.URL), 0600)
			}
			return
		}
		if r.URL.Path == "/passkey" && r.URL.RawQuery == "" {
			_ = os.WriteFile(filepath.Join(probe, "delivered"), []byte("opened"), 0600)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, "<p>The desktop verification opened this browser. The test completes the passkey in its disposable browser profile.</p>")
			return
		}
		app.ServeHTTP(w, r)
	})
	server := http.Server{Handler: wrapped}
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); cancel(); server.Close() }()
	os.WriteFile(filepath.Join(probe, "origin"), []byte(origin), 0600)
	fmt.Printf("GRADER_DESKTOP %s %s\n", token, origin)
	_ = server.Serve(l)
}
