// Command grader serves the homework grading app in the browser.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/gradebookmcp"
	"github.com/sirily11/ai-grader/internal/storage"
	"github.com/sirily11/ai-grader/internal/viewer"
	"github.com/sirily11/ai-grader/internal/web"
	"github.com/sirily11/ai-grader/ui"
)

func run(ctx context.Context, args []string, out io.Writer) error {
	// Keep Bun's .env behavior for existing installations. Exported variables win.
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	flags := flag.NewFlagSet("grader", flag.ContinueOnError)
	flags.SetOutput(out)
	model := os.Getenv("GRADING_MODEL")
	flags.StringVar(&model, "model", model, "Codex model ID (defaults to the saved choice or the Codex default)")
	flags.StringVar(&model, "m", model, "shorthand for --model")
	list := flags.Bool("list-models", false, "list grading models from Codex app-server")
	dbPath := flags.String("db", "", "SQLite file or Turso URL (defaults to TURSO_DATABASE_URL or grader.db)")
	binary := flags.String("codex", "codex", "Codex CLI executable")
	claudeBinary := flags.String("claude", "claude", "Claude Code CLI executable for assistant and export chat")
	runCode := flags.Bool("run-code", false, "enable code checks in local Docker containers")
	addr := flags.String("addr", "127.0.0.1:7420", "loopback address for the web interface")
	noOpen := flags.Bool("no-open", false, "do not open the browser")
	concurrency := flags.Int("concurrency", 0, "submissions graded in parallel (defaults to the saved choice or 3)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	provider := agent.Codex{Binary: *binary, RunCode: *runCode}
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
	if *dbPath == "" {
		*dbPath = os.Getenv("TURSO_DATABASE_URL")
	}
	db, err := storage.Open(ctx, *dbPath, os.Getenv("TURSO_AUTH_TOKEN"))
	if err != nil {
		return err
	}
	defer db.Close()
	workspace, err := os.Getwd()
	if err != nil {
		return err
	}
	workspace, err = filepath.EvalSymlinks(workspace)
	if err != nil {
		return err
	}
	mcpService := gradebookmcp.Open(db, workspace)
	defer mcpService.Close()

	var claude agent.Chatter
	if path, err := exec.LookPath(*claudeBinary); err == nil {
		if path, err = filepath.Abs(path); err == nil {
			claude = agent.Claude{Binary: path}
		}
	}
	app := web.New(ctx, web.Options{DB: db, Provider: provider, Claude: claude, MCP: mcpService, Workspace: workspace,
		Model: model, RunCode: *runCode, Concurrency: *concurrency, UI: ui.FS()})
	defer app.Close()
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return fmt.Errorf("start web interface: %w", err)
	}
	server := &http.Server{Handler: app.Handler(), ReadHeaderTimeout: 10 * time.Second}
	url := "http://" + listener.Addr().String() + "/"
	fmt.Fprintf(out, "AI Grader is running at %s\nPress Ctrl+C to stop.\n", url)
	if !*noOpen {
		if err := viewer.OpenBrowser(url); err != nil {
			fmt.Fprintln(out, "Open the address above in your browser.")
		}
	}
	errs := make(chan error, 1)
	go func() { errs <- server.Serve(listener) }()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	server.Shutdown(shutdown)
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

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
