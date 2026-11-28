// Command grader runs the interactive homework grading terminal.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/joho/godotenv"
	"github.com/sirily11/ai-grader/internal/agent"
	"github.com/sirily11/ai-grader/internal/gradebookmcp"
	"github.com/sirily11/ai-grader/internal/storage"
	"github.com/sirily11/ai-grader/internal/tui"
)

func run(ctx context.Context, args []string, out io.Writer) error {
	// Keep Bun's .env behavior for existing installations. Exported variables win.
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	flags := flag.NewFlagSet("grader", flag.ContinueOnError)
	flags.SetOutput(out)
	model := os.Getenv("GRADING_MODEL")
	flags.StringVar(&model, "model", model, "Codex model ID (skips the interactive picker)")
	flags.StringVar(&model, "m", model, "shorthand for --model")
	list := flags.Bool("list-models", false, "list grading models from Codex app-server")
	dbPath := flags.String("db", "", "SQLite file or Turso URL (defaults to TURSO_DATABASE_URL or grader.db)")
	binary := flags.String("codex", "codex", "Codex CLI executable")
	runCode := flags.Bool("run-code", false, "enable code checks in local Docker containers")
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
	program := tea.NewProgram(tui.New(ctx, db, provider, model, mcpService), tea.WithAltScreen(), tea.WithContext(ctx), tea.WithOutput(out))
	animate, stop := context.WithCancel(ctx)
	defer stop()
	go tui.Animate(animate, program.Send)
	_, err = program.Run()
	return err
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
