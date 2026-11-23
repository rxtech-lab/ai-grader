// Package runner executes coding checks in short-lived containers when enabled.
package runner

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

const ToolName = "run_grading_code"

func Spec() map[string]any {
	return map[string]any{
		"type": "function", "name": ToolName,
		"description": "Run a self-contained grading check in a disposable container. Supply student code and a small test together. For Solidity, supply a JavaScript test using require('solc'), require('ethers'), and require('ganache'). Compile for evmVersion shanghai to match the in-memory chain. Print observed results.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"language": map[string]any{"type": "string", "enum": []string{"python", "javascript", "typescript", "solidity"}},
			"code":     map[string]any{"type": "string"},
		}, "required": []string{"language", "code"}, "additionalProperties": false},
	}
}

func runtimeArgs(language string) ([]string, error) {
	switch language {
	case "python":
		return []string{"python:3.13-slim", "python", "-I", "-"}, nil
	case "javascript":
		return []string{"node:24-slim", "node", "-"}, nil
	case "typescript":
		return []string{"node:24-slim", "node", "--input-type=module-typescript", "-"}, nil
	case "solidity":
		return []string{"ai-grader-solidity:local", "node", "-"}, nil
	default:
		return nil, fmt.Errorf("unsupported language %q", language)
	}
}

// Limited output still drains the process pipes so a noisy program cannot hang the grader.
type outputBuffer struct {
	buf       bytes.Buffer
	truncated bool
}

func (b *outputBuffer) Write(p []byte) (int, error) {
	const limit = 16 << 10
	count := len(p)
	if count > limit-b.buf.Len() {
		p = p[:limit-b.buf.Len()]
		b.truncated = true
	}
	_, err := b.buf.Write(p)
	return count, err
}

func Call(ctx context.Context, args json.RawMessage) (string, error) {
	var req struct {
		Language string
		Code     string
	}
	if err := json.Unmarshal(args, &req); err != nil {
		return "", err
	}
	if req.Code == "" || len(req.Code) > 256<<10 {
		return "", fmt.Errorf("expected 1 to 262144 bytes of code")
	}
	runtime, err := runtimeArgs(req.Language)
	if err != nil {
		return "", err
	}
	var id [12]byte
	if _, err := io.ReadFull(rand.Reader, id[:]); err != nil {
		return "", err
	}
	name := fmt.Sprintf("ai-grader-%x", id)
	flags := []string{"run", "--rm", "--pull=never", "--name", name, "-i", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--user=65534:65534", "--pids-limit=64", "--memory=512m", "--cpus=1", "--tmpfs=/tmp:rw,nosuid,nodev,size=32m", "--env", "HOME=/tmp"}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", append(flags, runtime...)...)
	cmd.Stdin = strings.NewReader(req.Code)
	output := &outputBuffer{}
	cmd.Stdout, cmd.Stderr = output, output
	err = cmd.Run()
	if ctx.Err() != nil {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = exec.CommandContext(cleanup, "docker", "rm", "-f", name).Run()
		return "", ctx.Err()
	}
	result := output.buf.String()
	if output.truncated {
		result += "\n(output truncated)"
	}
	return result, err
}
