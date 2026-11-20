# Grader development

Run the Bubble Tea application with `go run .`. Use a temporary SQLite file with
`--db` when testing interactively. Run `go test ./...` and `go vet ./...`
from the repository root. Use `gofmt` for Go source.

The terminal UI depends on `agent.Provider`. Keep Codex app-server protocol
messages inside `internal/agent` and persist validated results through
`internal/storage`.
