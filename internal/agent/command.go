package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// CLICommand runs the installed provider executable. Windows npm installs put a
// cmd shim on PATH. Invoke that package's declared entry point directly so the
// provider receives the original argument vector, including spaces and quotes.
func CLICommand(ctx context.Context, binary, provider string, args ...string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		if found, err := exec.LookPath(binary); err == nil && strings.EqualFold(filepath.Ext(found), ".cmd") {
			if entry := npmEntry(found, provider); entry != "" {
				if strings.EqualFold(filepath.Ext(entry), ".exe") {
					return exec.CommandContext(ctx, entry, args...)
				}
				return exec.CommandContext(ctx, "node", append([]string{entry}, args...)...)
			}
		}
	}
	return exec.CommandContext(ctx, binary, args...)
}

func npmEntry(shim, provider string) string {
	pkg := map[string]string{"codex": "@openai/codex", "claude": "@anthropic-ai/claude-code"}[provider]
	if pkg == "" {
		return ""
	}
	dir := filepath.Dir(shim)
	modules := filepath.Join(dir, "node_modules")
	if filepath.Base(dir) == ".bin" {
		modules = filepath.Dir(dir)
	}
	root := filepath.Join(modules, filepath.FromSlash(pkg))
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return ""
	}
	var manifest struct {
		Bin json.RawMessage `json:"bin"`
	}
	if json.Unmarshal(data, &manifest) != nil {
		return ""
	}
	var entry string
	if json.Unmarshal(manifest.Bin, &entry) != nil {
		var entries map[string]string
		if json.Unmarshal(manifest.Bin, &entries) != nil {
			return ""
		}
		entry = entries[provider]
	}
	if !filepath.IsLocal(entry) {
		return ""
	}
	path := filepath.Join(root, entry)
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path
}
