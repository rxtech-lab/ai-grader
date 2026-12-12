package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Claude runs assistant and export turns through the installed Claude Code CLI.
type Claude struct{ Binary string }

const gradebookToolPrefix = "mcp__gradebook__"

func (p Claude) command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	base := []string{"--print", "--output-format", "stream-json", "--verbose", "--no-session-persistence",
		"--setting-sources", "", "--disable-slash-commands", "--no-chrome", "--tools", "",
		"--permission-mode", "dontAsk", "--strict-mcp-config"}
	cmd := CLICommand(ctx, p.Binary, "claude", append(base, args...)...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "ENABLE_TOOL_SEARCH=false", "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1")
	return cmd
}

// Models reads the installed CLI's initialization response without starting a model turn.
func (p Claude) Models(ctx context.Context) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := p.command(ctx, os.TempDir(), "--input-format", "stream-json")
	cmd.Stdin = strings.NewReader(`{"type":"control_request","request_id":"models","request":{"subtype":"initialize"}}` + "\n")
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list Claude Code models: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(output))
	for {
		var msg struct {
			Type     string
			Response struct {
				RequestID      string `json:"request_id"`
				Subtype, Error string
				Response       struct {
					Models []struct{ Value, DisplayName string }
				}
			}
		}
		if err := dec.Decode(&msg); err != nil {
			return nil, fmt.Errorf("read Claude Code model catalog: %w", err)
		}
		if msg.Type != "control_response" || msg.Response.RequestID != "models" {
			continue
		}
		if msg.Response.Subtype != "success" {
			return nil, fmt.Errorf("list Claude Code models: %s", msg.Response.Error)
		}
		var models []Model
		for _, m := range msg.Response.Response.Models {
			if m.Value != "" && m.Value != "default" {
				models = append(models, Model{ID: m.Value, Name: m.DisplayName})
			}
		}
		return models, nil
	}
}

// Chat answers a workspace question using the Claude provider.
func (p Claude) Chat(ctx context.Context, req ChatRequest) (string, error) {
	transcript, err := req.transcript()
	if err != nil {
		return "", err
	}
	return p.runTurn(ctx, transcript, claudeTurn{model: req.Model, instructions: req.instructions(), tools: req.Tools, events: req.Events, attachments: req.Attachments})
}

// PlanExport asks Claude to compose an export plan from the gradebook catalog.
func (p Claude) PlanExport(ctx context.Context, req ExportRequest) (ExportReply, error) {
	prompt, err := req.prompt()
	if err != nil {
		return ExportReply{}, err
	}
	text, err := p.runTurn(ctx, prompt, claudeTurn{model: req.Model, instructions: exportInstructions, schema: exportPlanSchema})
	if err != nil {
		return ExportReply{}, err
	}
	return parseExportReply(text, req.Catalog)
}

type claudeTurn struct {
	model, instructions, schema string
	attachments                 []ChatAttachment
	tools                       []ChatTool
	events                      func(Event) error
}

func (p Claude) runTurn(ctx context.Context, prompt []byte, turn claudeTurn) (string, error) {
	dir, err := os.MkdirTemp("", "grader-claude-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	args := []string{"--system-prompt", turn.instructions}
	if len(turn.attachments) > 0 {
		parts, err := chatFileInputs(ctx, dir, turn.attachments)
		if err != nil {
			return "", err
		}
		prompt, err = claudeFilePrompt(prompt, parts)
		if err != nil {
			return "", err
		}
		args = append(args, "--input-format", "stream-json")
	}
	if turn.model != "" {
		args = append(args, "--model", turn.model)
	}
	if turn.schema != "" {
		args = append(args, "--json-schema", turn.schema)
	} else {
		args = append(args, "--include-partial-messages")
	}
	if len(turn.tools) > 0 {
		config, closeMCP, err := startClaudeMCP(ctx, turn.tools)
		if err != nil {
			return "", fmt.Errorf("connect Claude Code to the gradebook: %w", err)
		}
		defer closeMCP()
		configPath := filepath.Join(dir, "mcp.json")
		if err := os.WriteFile(configPath, config, 0600); err != nil {
			return "", err
		}
		args = append(args, "--mcp-config", configPath, "--allowedTools", gradebookToolPrefix+"*")
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := p.command(ctx, dir, args...)
	cmd.Stdin = bytes.NewReader(prompt)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start Claude Code: %w", err)
	}
	reply, streamErr := readClaudeReply(stdout, turn.events)
	ctxErr := ctx.Err()
	if streamErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if ctxErr != nil {
		return "", ctxErr
	}
	if streamErr != nil {
		return "", streamErr
	}
	if waitErr != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("Claude Code: %s", msg)
		}
		return "", fmt.Errorf("Claude Code: %w", waitErr)
	}
	if strings.TrimSpace(reply) == "" {
		return "", errors.New("Claude Code returned an empty reply")
	}
	return reply, nil
}

func readClaudeReply(r io.Reader, emit func(Event) error) (string, error) {
	dec := json.NewDecoder(r)
	type block struct {
		Type, Name, ID string
		ToolUseID      string `json:"tool_use_id"`
		IsError        bool   `json:"is_error"`
	}
	activeTools := map[string]string{}
	startTool := func(b block) error {
		name, ok := strings.CutPrefix(b.Name, gradebookToolPrefix)
		if emit == nil || b.Type != "tool_use" || !ok || b.ID == "" || activeTools[b.ID] != "" {
			return nil
		}
		label := "Using " + strings.ReplaceAll(name, "_", " ")
		activeTools[b.ID] = label
		return emit(Event{Kind: EventTool, ItemID: b.ID, Text: label, ToolStatus: "running"})
	}
	var reply string
	var resultErr error
	for {
		var msg struct {
			Type, Subtype, Result string
			IsError               bool            `json:"is_error"`
			StructuredOutput      json.RawMessage `json:"structured_output"`
			Errors                []string
			Event                 struct {
				Type  string
				Delta struct{ Type, Text string }
				Block block `json:"content_block"`
			}
			Message struct {
				Content []block
			}
		}
		if err := dec.Decode(&msg); errors.Is(err, io.EOF) {
			return reply, resultErr
		} else if err != nil {
			return "", fmt.Errorf("read Claude Code output: %w", err)
		}
		switch msg.Type {
		case "stream_event":
			if msg.Event.Type == "content_block_start" {
				if err := startTool(msg.Event.Block); err != nil {
					return "", err
				}
			}
			if emit != nil && msg.Event.Type == "content_block_delta" && msg.Event.Delta.Type == "text_delta" {
				if err := emit(Event{Kind: EventMessage, Text: msg.Event.Delta.Text}); err != nil {
					return "", err
				}
			}
		case "assistant":
			for _, block := range msg.Message.Content {
				if err := startTool(block); err != nil {
					return "", err
				}
			}
		case "user":
			for _, block := range msg.Message.Content {
				if label := activeTools[block.ToolUseID]; block.Type == "tool_result" && label != "" {
					status := "succeeded"
					if block.IsError {
						status = "failed"
					}
					delete(activeTools, block.ToolUseID)
					if err := emit(Event{Kind: EventTool, ItemID: block.ToolUseID, Text: label, ToolStatus: status}); err != nil {
						return "", err
					}
				}
			}
		case "result":
			reply = msg.Result
			if msg.IsError {
				detail := strings.TrimSpace(strings.Join(msg.Errors, "\n"))
				if detail == "" {
					detail = strings.TrimSpace(msg.Result)
				}
				if detail == "" {
					detail = msg.Subtype
				}
				resultErr = fmt.Errorf("Claude Code: %s", detail)
			} else if len(msg.StructuredOutput) > 0 && string(msg.StructuredOutput) != "null" {
				reply = string(msg.StructuredOutput)
			}
		}
	}
}

// startClaudeMCP exposes only the tools assigned to this turn. The per-turn
// credential stays in the temporary CLI config, outside the model transcript.
func startClaudeMCP(ctx context.Context, tools []ChatTool) ([]byte, func(), error) {
	server := mcp.NewServer(&mcp.Implementation{Name: "ai-grader-chat", Version: "1"}, nil)
	for _, tool := range tools {
		server.AddTool(&mcp.Tool{Name: tool.Name, Description: tool.Description, InputSchema: tool.InputSchema},
			func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				result, err := tool.Call(ctx, req.Params.Arguments)
				if err != nil {
					return nil, err
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: result}}}, nil
			})
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	auth := "Bearer " + rand.Text()
	config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"gradebook": map[string]any{"type": "http", "url": "http://" + listener.Addr().String() + "/mcp",
			"headers": map[string]string{"Authorization": auth}},
	}})
	if err != nil {
		listener.Close()
		return nil, nil, err
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(auth)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		handler.ServeHTTP(w, r)
	})
	httpServer := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	go httpServer.Serve(listener)
	return config, func() { httpServer.Close(); listener.Close() }, nil
}
