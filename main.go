// Command grader serves the homework grading app in the browser.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/bootstrap"
	"github.com/sirily11/ai-grader/internal/buildinfo"
	"github.com/sirily11/ai-grader/internal/localfs"
	"github.com/sirily11/ai-grader/internal/repository"
	"github.com/sirily11/ai-grader/internal/runner"
	"github.com/sirily11/ai-grader/internal/viewer"
	"github.com/sirily11/ai-grader/internal/web"
	frontend "github.com/sirily11/ai-grader/web"
)

func run(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("grader", flag.ContinueOnError)
	flags.SetOutput(out)
	model := os.Getenv("GRADING_MODEL")
	flags.StringVar(&model, "model", model, "Codex model ID (defaults to the saved choice or the Codex default)")
	flags.StringVar(&model, "m", model, "shorthand for --model")
	list := flags.Bool("list-models", false, "list grading models from Codex app-server")
	dbPath := flags.String("db", "", "explicit local SQLite file for this CLI session")
	build := flags.Bool("build-info", false, "print the embedded build record and exit")
	dataDir := flags.String("data-dir", "", "application-support directory for this installation")
	devUI := flags.Bool("dev-ui", false, "use the loopback Vite server for frontend development")
	uiDir := flags.String("ui-dir", "", "serve a local web UI build during development")
	binary := flags.String("codex", "codex", "Codex CLI executable")
	claudeBinary := flags.String("claude", "claude", "Claude Code CLI executable for assistant and export chat")
	runCode := flags.Bool("run-code", false, "enable code checks using the configured container runtime")
	addr := flags.String("addr", "127.0.0.1:7420", "loopback address for the web interface")
	noOpen := flags.Bool("no-open", false, "do not open the browser")
	concurrency := flags.Int("concurrency", 0, "submissions graded in parallel (defaults to the saved choice or 3)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if *build {
		return json.NewEncoder(out).Encode(buildinfo.Current())
	}
	provider := agent.Codex{Binary: *binary}
	if *list {
		return printModels(ctx, out, provider)
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		return fmt.Errorf("invalid --addr: %w", err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("--addr must be a loopback address such as 127.0.0.1:7420")
	}
	if *dbPath != "" && strings.Contains(*dbPath, "://") && !strings.HasPrefix(*dbPath, "file:") {
		return errors.New("--db accepts a local SQLite filename; configure remote databases in Admin → Database")
	}
	workspace, err := os.Getwd()
	if err != nil {
		return err
	}
	workspace, err = filepath.EvalSymlinks(workspace)
	if err != nil {
		return err
	}
	if *dataDir == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		*dataDir = filepath.Join(root, "AI Grader")
	}
	if err := localfs.EnsureDirectory(*dataDir); err != nil {
		return err
	}
	manager, err := runner.OpenManager(filepath.Join(*dataDir, "sandbox"))
	if err != nil {
		return err
	}
	defer manager.Close()
	acpManager, err := agent.NewACPManager(*dataDir)
	if err != nil {
		return err
	}
	runtimes := agent.NewRuntimeManager(*binary, *claudeBinary, acpManager)
	var claude agent.Chatter
	if path, err := exec.LookPath(*claudeBinary); err == nil {
		if path, err = filepath.Abs(path); err == nil {
			claude = agent.Claude{Binary: path}
		}
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return fmt.Errorf("start web interface: %w", err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	origin := fmt.Sprintf("http://localhost:%d", port)
	files := frontend.FS()
	if *uiDir != "" {
		files = os.DirFS(*uiDir)
	}
	token := os.Getenv("GRADER_DESKTOP_LAUNCH_TOKEN")
	os.Unsetenv("GRADER_DESKTOP_LAUNCH_TOKEN")
	if token != "" {
		var parentGone context.CancelFunc
		ctx, parentGone = context.WithCancel(ctx)
		defer parentGone()
		go func() {
			// The native parent keeps the write end open. A crash closes it too.
			var b [1]byte
			_, _ = os.Stdin.Read(b[:])
			parentGone()
		}()
	}
	app, err := bootstrap.New(ctx, web.Options{Provider: provider, Claude: claude, Runtimes: runtimes, Workspace: workspace,
		Model: model, RunCode: *runCode, Concurrency: *concurrency, UI: files, Sandboxes: manager}, *dataDir, origin, token)
	if err != nil {
		return err
	}
	defer app.Close()
	clientID := strings.TrimSpace(os.Getenv("GRADER_GITHUB_CLIENT_ID"))
	if clientID == "" {
		clientID = githubClientID
	}
	app.ConfigureGitHub(clientID, githubFallback)
	repository.SetGitHubTokenSource(app.GitHubToken)
	if *devUI {
		target, _ := url.Parse("http://127.0.0.1:5173")
		app.SetDevelopmentUI(httputil.NewSingleHostReverseProxy(target))
	}
	server := &http.Server{Handler: app, ReadHeaderTimeout: 10 * time.Second}
	if token != "" {
		// Private pipe read by the parent macOS app. This line is never logged.
		fmt.Fprintf(out, "GRADER_DESKTOP %s %s\n", token, origin)
	} else {
		fmt.Fprintf(out, "AI Grader is running at %s/\nPress Ctrl+C to stop.\n", origin)
	}
	errs := make(chan error, 1)
	go func() { errs <- server.Serve(listener) }()
	defer server.Close()
	recovered := make(chan struct{})
	go func() {
		defer close(recovered)
		_ = manager.ReconcileLaunch(ctx, *runCode) // failures remain retryable in Admin → Containers
	}()
	if *dbPath != "" {
		if err := app.CLI(ctx, *dbPath); err != nil {
			return err
		}
	}
	if !*noOpen {
		if err := viewer.OpenBrowser(origin + "/"); err != nil {
			fmt.Fprintln(out, "Open the address above in your browser.")
		}
	}
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	server.Shutdown(shutdown)
	select {
	case <-recovered:
	case <-shutdown.Done():
	}
	return nil
}

func printModels(ctx context.Context, out io.Writer, provider agent.Provider) error {
	catalog, ok := provider.(agent.ModelCatalog)
	if !ok {
		_, err := fmt.Fprintln(out, "This provider uses its configured model.")
		return err
	}
	choices, err := catalog.Models(ctx)
	if err != nil {
		return err
	}
	if len(choices) == 0 {
		_, err := fmt.Fprintln(out, "Use the provider's configured model.")
		return err
	}
	fmt.Fprintln(out, "Available grading models (--model ID)")
	for _, choice := range choices {
		fmt.Fprintf(out, "%s\t%s\n", choice.ID, choice.Name)
	}
	return nil
}

// Public Client ID of the rxtech-lab AI Grader OAuth app. Builds can override it.
var githubClientID = "Ov23li32tLtqkXnsYe6h"
var githubFallback bool

func main() {
	// Keep the repository credential out of the environment inherited by grading agents.
	githubToken := strings.TrimSpace(os.Getenv("GRADER_GITHUB_TOKEN"))
	githubFallback = githubToken != ""
	repository.ConfigureGitHubToken(githubToken)
	os.Unsetenv("GRADER_GITHUB_TOKEN")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
