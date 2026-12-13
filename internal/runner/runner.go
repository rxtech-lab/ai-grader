// Package runner owns the sandbox used for one grading attempt.
package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirily11/ai-grader/internal/repository"
)

// ToolName is the name exposed to agents for running code in a grading container.
const ToolName = "run_grading_code"
const helper = "/opt/grader/workspace.py"
const cloneRepositoryTool = "clone_submission_repository"

type attemptExecutor interface {
	Alive() error
	Context(context.Context) (context.Context, context.CancelFunc)
	Exec(context.Context, []string, io.Reader) (string, error)
}

func helperArgs(action string) []string {
	// Isolated Python never imports sitecustomize or a module from the submission.
	return []string{"/usr/bin/python3", "-I", helper, action}
}

func object(properties map[string]any, required ...string) map[string]any {
	out := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func textProperty(maximum int) map[string]any {
	return map[string]any{"type": "string", "maxLength": maximum}
}

// Spec returns the agent tool schema for running grading code.
func Spec() map[string]any {
	return map[string]any{"type": "function", "name": ToolName,
		"description": "Run source in this attempt's offline workspace. For Solidity, provide a JavaScript test using solc, ethers and Ganache with the Shanghai EVM target.",
		"inputSchema": object(map[string]any{
			"language": map[string]any{"type": "string", "enum": []string{"python", "javascript", "typescript", "bun", "go", "c", "cpp", "solidity"}},
			"code":     textProperty(256 << 10),
			"cwd":      textProperty(4096),
		}, "language", "code")}
}

// NewToolServer closes every tool over the handle issued by the scheduler.
// This server is private to that turn. Its tools accept no attempt selector.
func NewToolServer(h attemptExecutor, repos repository.Reader) *mcp.Server {
	return newToolServer(h, repos, true)
}

// NewCodeToolServer exposes only snippet execution to the Assistant.
func NewCodeToolServer(h *Handle) *mcp.Server {
	return newToolServer(h, nil, false)
}

func newToolServer(h attemptExecutor, repos repository.Reader, workspaceTools bool) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "grader-attempt", Version: "1"}, nil)
	path := textProperty(4096)
	content := textProperty(256 << 10)
	add := func(name, description string, schema any, call func(context.Context, json.RawMessage) (string, error)) {
		timeout := 2 * time.Minute
		if name == cloneRepositoryTool {
			// Leave time for ref resolution and offline checkout around the five-minute download.
			timeout = 7 * time.Minute
		}
		mcp.AddTool(s, &mcp.Tool{Name: name, Description: description, InputSchema: schema},
			func(ctx context.Context, _ *mcp.CallToolRequest, in json.RawMessage) (*mcp.CallToolResult, any, error) {
				if err := h.Alive(); err != nil {
					return nil, nil, err
				}
				bound, cancel := h.Context(ctx)
				defer cancel()
				ctx, stop := context.WithTimeout(bound, timeout)
				defer stop()
				output, err := call(ctx, in)
				if err != nil {
					return nil, nil, fmt.Errorf("%s%w", outputPrefix(output), err)
				}
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: output}}}, nil, nil
			})
	}
	operation := func(action string) func(context.Context, json.RawMessage) (string, error) {
		return func(ctx context.Context, in json.RawMessage) (string, error) {
			return h.Exec(ctx, helperArgs(action), bytes.NewReader(in))
		}
	}
	run := Spec()
	add(ToolName, run["description"].(string), run["inputSchema"], operation("run"))
	if !workspaceTools {
		return s
	}
	add("list_grading_files", "List names in a workspace directory. Pass after for the next page.",
		object(map[string]any{"path": path, "after": path}), operation("list"))
	add("read_grading_file", "Read a page from a workspace text file. Use nextOffset to continue.",
		object(map[string]any{"path": path, "offset": map[string]any{"type": "integer", "minimum": 0}}, "path"), operation("read"))
	add("write_grading_file", "Create or replace a text file in an existing workspace directory.",
		object(map[string]any{"path": path, "content": content}, "path", "content"), operation("write"))
	add("edit_grading_file", "Replace a unique exact text occurrence in a workspace file.",
		object(map[string]any{"path": path, "old": content, "new": content}, "path", "old", "new"), operation("edit"))
	add("delete_grading_file", "Delete a workspace file or directory.",
		object(map[string]any{"path": path}, "path"), operation("delete"))
	add("execute_grading_command", "Execute a command or tests offline in the selected workspace directory. Pass an argument array.",
		object(map[string]any{"cwd": path, "argv": map[string]any{"type": "array", "items": textProperty(16384), "minItems": 1, "maxItems": 128}}, "argv"), operation("exec"))
	add("install_grading_dependencies", "Install locked public dependencies offline. Select npm (package-lock.json v2 or v3, install scripts disabled), pip (pinned requirements.txt, wheels only), or go (go.mod and go.sum). Defaults to npm.",
		object(map[string]any{"cwd": path, "manager": map[string]any{"type": "string", "enum": []string{"npm", "pip", "go"}}}), func(ctx context.Context, in json.RawMessage) (string, error) {
			var req struct{ Cwd, Manager string }
			if err := json.Unmarshal(in, &req); err != nil {
				return "", err
			}
			if req.Manager == "" || req.Manager == "npm" {
				return installLocked(ctx, h, req.Cwd)
			}
			return installPackages(ctx, h, req.Manager, req.Cwd)
		})
	if len(repos) > 0 {
		add(cloneRepositoryTool, "Make a shallow checkout of the selected commit, branch or tag from a submitted public GitHub repository. Use HEAD for a link to its default branch. Select a new workspace directory.",
			object(map[string]any{"repository": map[string]any{"type": "string", "enum": []string(repos)}, "ref": textProperty(255), "path": path}, "repository", "ref", "path"),
			func(ctx context.Context, in json.RawMessage) (string, error) {
				var args struct{ Repository, Ref, Path string }
				if err := json.Unmarshal(in, &args); err != nil {
					return "", err
				}
				if args.Path == "." || !fs.ValidPath(args.Path) || strings.ContainsAny(args.Path, "\\\x00") {
					return "", errors.New("choose a relative checkout directory")
				}
				pack, err := os.CreateTemp("", "grader-repository-*.pack")
				if err != nil {
					return "", errors.New("could not prepare the repository download")
				}
				defer os.Remove(pack.Name())
				defer pack.Close()
				sha, err := repos.CheckoutPack(ctx, args.Repository, args.Ref, pack)
				if err != nil {
					return "", err
				}
				if _, err := pack.Seek(0, io.SeekStart); err != nil {
					return "", errors.New("could not open the downloaded repository pack")
				}
				return h.Exec(ctx, append(helperArgs("checkout"), args.Path, sha), pack)
			})
	}
	return s
}

func outputPrefix(output string) string {
	if output == "" {
		return ""
	}
	return strings.TrimSpace(output) + "\n"
}
