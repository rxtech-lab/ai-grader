# Grader development

Build with `make build`, which compiles the Vite UI in `web/` and embeds it in
the Go binary. Run `make dev` for the Go API and a watched UI build on the same localhost origin (port 7420). Use a temporary SQLite
file with `--db` when testing interactively. Run `go test ./...` and
`go vet ./...` from the repository root. Use `gofmt` for Go source.

The web server in `internal/web` depends on `agent.Provider`. Keep Codex
app-server protocol messages inside `internal/agent` and persist validated
results through `internal/storage`. The UI talks only to the JSON API under
`/api`; local file paths come from the server-side picker (`GET /api/fs`).
