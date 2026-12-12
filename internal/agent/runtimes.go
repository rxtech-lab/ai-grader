package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// RuntimeStatus describes the installed version, update availability, and
// authentication state of an agent CLI runtime (Codex, Claude Code, or ACP).
type RuntimeStatus struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Kind            string `json:"kind"` // codex, claude, acp
	FirstClass      bool   `json:"firstClass,omitempty"`
	Installed       bool   `json:"installed"`
	Binary          string `json:"binary,omitempty"`
	Version         string `json:"version,omitempty"`
	LatestVersion   string `json:"latestVersion,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
	InstallMethod   string `json:"installMethod,omitempty"` // native, homebrew, npm, binary, npx, uvx
	CanInstall      bool   `json:"canInstall"`
	CanUpdate       bool   `json:"canUpdate"`
	Authenticated   *bool  `json:"authenticated,omitempty"`
	AuthDetail      string `json:"authDetail,omitempty"`
	Detail          string `json:"detail,omitempty"`
}

// RuntimeUpdateResult reports the outcome of installing or updating a runtime.
type RuntimeUpdateResult struct {
	Runtime RuntimeStatus `json:"runtime"`
	Message string        `json:"message"`
	Output  string        `json:"output,omitempty"`
}

// RuntimeManager inspects, installs, and updates Codex, Claude Code, and ACP runtimes.
type RuntimeManager struct {
	CodexBinary  string
	ClaudeBinary string
	ACP          *ACPManager

	npmRegistryBase string
	httpClient      *http.Client

	mu          sync.Mutex
	latestCache map[string]cachedVersion
}

type cachedVersion struct {
	version string
	at      time.Time
}

// NewRuntimeManager creates a manager for Codex, Claude Code, and ACP runtimes.
func NewRuntimeManager(codexBinary, claudeBinary string, acp *ACPManager) *RuntimeManager {
	if codexBinary == "" {
		codexBinary = "codex"
	}
	if claudeBinary == "" {
		claudeBinary = "claude"
	}
	return &RuntimeManager{
		CodexBinary:     codexBinary,
		ClaudeBinary:    claudeBinary,
		ACP:             acp,
		npmRegistryBase: "https://registry.npmjs.org",
		httpClient:      &http.Client{Timeout: 8 * time.Second},
		latestCache:     map[string]cachedVersion{},
	}
}

// ResolveCodex returns the resolved Codex executable path or empty string.
func (r *RuntimeManager) ResolveCodex() string {
	return resolveCLIPath(r.CodexBinary)
}

// ResolveClaude returns the resolved Claude Code executable path or empty string.
func (r *RuntimeManager) ResolveClaude() string {
	return resolveCLIPath(r.ClaudeBinary)
}

func resolveCLIPath(binary string) string {
	if binary == "" {
		return ""
	}
	if p, err := exec.LookPath(binary); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
		return p
	}
	return ""
}

// ListRuntimes returns the status of Codex, Claude Code, Google Antigravity,
// and any additional installed ACP clients.
func (r *RuntimeManager) ListRuntimes(ctx context.Context, refresh bool) []RuntimeStatus {
	var wg sync.WaitGroup
	var codexStatus, claudeStatus RuntimeStatus
	var acpClients []ACPClientInfo

	wg.Add(3)
	go func() {
		defer wg.Done()
		codexStatus = r.codexStatus(ctx, refresh)
	}()
	go func() {
		defer wg.Done()
		claudeStatus = r.claudeStatus(ctx, refresh)
	}()
	go func() {
		defer wg.Done()
		if r.ACP != nil {
			snap := r.ACP.ListClients(ctx, refresh)
			for _, c := range snap.Clients {
				if c.ID == AntigravityClientID || c.Installed {
					acpClients = append(acpClients, c)
				}
			}
		}
	}()
	wg.Wait()

	out := []RuntimeStatus{codexStatus, claudeStatus}
	for _, c := range acpClients {
		out = append(out, runtimeStatusFromACP(c))
	}
	return out
}

func runtimeStatusFromACP(c ACPClientInfo) RuntimeStatus {
	return RuntimeStatus{
		ID:              c.ID,
		Name:            c.Name,
		Kind:            "acp",
		FirstClass:      c.FirstClass,
		Installed:       c.Installed,
		Binary:          c.BinaryPath,
		Version:         c.InstalledVersion,
		LatestVersion:   c.LatestVersion,
		UpdateAvailable: c.UpdateAvailable,
		InstallMethod:   c.InstallMethod,
		CanInstall:      c.Installable && !c.Installed,
		CanUpdate:       c.CanUpdate,
		Authenticated:   c.Authenticated,
		AuthDetail:      c.AuthDetail,
		Detail:          c.Detail,
	}
}

func (r *RuntimeManager) codexStatus(ctx context.Context, refresh bool) RuntimeStatus {
	bin := r.ResolveCodex()
	st := RuntimeStatus{
		ID:         "codex",
		Name:       "Codex",
		Kind:       "codex",
		Installed:  bin != "",
		Binary:     bin,
		CanInstall: hasExecutable("npm"),
		CanUpdate:  bin != "",
	}
	if bin != "" {
		st.Version = readCommandVersion(ctx, bin, "--version")
		st.InstallMethod = detectCLIInstallMethod(bin)
		st.Authenticated, st.AuthDetail = probeCodexAuth(ctx, bin)
	} else {
		st.Detail = "Install OpenAI Codex CLI (`npm install -g @openai/codex`)."
	}
	if latest := r.npmLatestVersion(ctx, "@openai/codex", refresh); latest != "" {
		st.LatestVersion = latest
		if st.Installed {
			st.UpdateAvailable = isNewerVersion(st.Version, latest)
		}
	}
	return st
}

func (r *RuntimeManager) claudeStatus(ctx context.Context, refresh bool) RuntimeStatus {
	bin := r.ResolveClaude()
	st := RuntimeStatus{
		ID:         "claude",
		Name:       "Claude Code",
		Kind:       "claude",
		Installed:  bin != "",
		Binary:     bin,
		CanInstall: hasExecutable("npm"),
		CanUpdate:  bin != "",
	}
	if bin != "" {
		st.Version = readCommandVersion(ctx, bin, "--version")
		st.InstallMethod = detectCLIInstallMethod(bin)
	} else {
		st.Detail = "Install Claude Code (`npm install -g @anthropic-ai/claude-code`)."
	}
	if latest := r.npmLatestVersion(ctx, "@anthropic-ai/claude-code", refresh); latest != "" {
		st.LatestVersion = latest
		if st.Installed {
			st.UpdateAvailable = isNewerVersion(st.Version, latest)
		}
	}
	return st
}

func probeCodexAuth(ctx context.Context, bin string) (*bool, string) {
	tctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(tctx, bin, "login", "status").CombinedOutput()
	line := firstUsefulLine(string(out))
	if err == nil {
		v := true
		if line == "" {
			line = "Signed in"
		}
		return &v, line
	}
	if strings.Contains(strings.ToLower(string(out)), "not logged") || strings.Contains(strings.ToLower(string(out)), "not signed") {
		v := false
		return &v, "Not signed in"
	}
	return nil, ""
}

func detectCLIInstallMethod(bin string) string {
	resolved := bin
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		resolved = real
	}
	lower := strings.ToLower(filepath.ToSlash(resolved))
	switch {
	case strings.Contains(lower, "/cellar/") || strings.Contains(lower, "/caskroom/") || strings.Contains(lower, "/homebrew/"):
		return "homebrew"
	case strings.Contains(lower, "/node_modules/"):
		return "npm"
	default:
		return "native"
	}
}

func hasExecutable(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func (r *RuntimeManager) npmLatestVersion(ctx context.Context, pkg string, refresh bool) string {
	r.mu.Lock()
	cached, ok := r.latestCache[pkg]
	base := r.npmRegistryBase
	client := r.httpClient
	r.mu.Unlock()
	if ok && !refresh && time.Since(cached.at) < 10*time.Minute {
		return cached.version
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/"+pkg+"/latest", nil)
	if err != nil {
		return cached.version
	}
	req.Header.Set("User-Agent", "ai-grader")
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return cached.version
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return cached.version
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&payload); err != nil {
		return cached.version
	}
	if payload.Version != "" {
		r.mu.Lock()
		r.latestCache[pkg] = cachedVersion{version: payload.Version, at: time.Now()}
		r.mu.Unlock()
		return payload.Version
	}
	return cached.version
}

// InstallRuntime installs Codex, Claude Code, Google Antigravity, or an ACP client.
func (r *RuntimeManager) InstallRuntime(ctx context.Context, id string) (RuntimeUpdateResult, error) {
	switch id {
	case "codex":
		out, err := runGlobalNPMInstall(ctx, "@openai/codex@latest")
		if err != nil {
			return RuntimeUpdateResult{Output: out}, err
		}
		st := r.codexStatus(ctx, true)
		return RuntimeUpdateResult{Runtime: st, Message: versionResultMessage("Codex", st.Version, "Installed"), Output: out}, nil
	case "claude":
		out, err := runGlobalNPMInstall(ctx, "@anthropic-ai/claude-code@latest")
		if err != nil {
			return RuntimeUpdateResult{Output: out}, err
		}
		st := r.claudeStatus(ctx, true)
		return RuntimeUpdateResult{Runtime: st, Message: versionResultMessage("Claude Code", st.Version, "Installed"), Output: out}, nil
	default:
		if r.ACP == nil {
			return RuntimeUpdateResult{}, errors.New("ACP runtime manager is unavailable")
		}
		info, err := r.ACP.Install(ctx, id)
		if err != nil {
			return RuntimeUpdateResult{}, err
		}
		st := runtimeStatusFromACP(info)
		return RuntimeUpdateResult{Runtime: st, Message: versionResultMessage(st.Name, st.Version, "Installed")}, nil
	}
}

// UpdateRuntime updates Codex, Claude Code, Google Antigravity, or an installed ACP client.
func (r *RuntimeManager) UpdateRuntime(ctx context.Context, id string) (RuntimeUpdateResult, error) {
	switch id {
	case "codex":
		out, err := r.updateCodex(ctx)
		if err != nil {
			return RuntimeUpdateResult{Output: out}, err
		}
		st := r.codexStatus(ctx, true)
		return RuntimeUpdateResult{Runtime: st, Message: versionResultMessage("Codex", st.Version, "Updated"), Output: out}, nil
	case "claude":
		out, err := r.updateClaude(ctx)
		if err != nil {
			return RuntimeUpdateResult{Output: out}, err
		}
		st := r.claudeStatus(ctx, true)
		return RuntimeUpdateResult{Runtime: st, Message: versionResultMessage("Claude Code", st.Version, "Updated"), Output: out}, nil
	default:
		if r.ACP == nil {
			return RuntimeUpdateResult{}, errors.New("ACP runtime manager is unavailable")
		}
		info, out, err := r.ACP.Update(ctx, id)
		if err != nil {
			return RuntimeUpdateResult{Output: out}, err
		}
		st := runtimeStatusFromACP(info)
		return RuntimeUpdateResult{Runtime: st, Message: versionResultMessage(st.Name, st.Version, "Updated"), Output: out}, nil
	}
}

func (r *RuntimeManager) updateCodex(ctx context.Context) (string, error) {
	bin := r.ResolveCodex()
	if bin == "" {
		return runGlobalNPMInstall(ctx, "@openai/codex@latest")
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	switch detectCLIInstallMethod(bin) {
	case "homebrew":
		if brew, err := exec.LookPath("brew"); err == nil {
			out, err := exec.CommandContext(tctx, brew, "upgrade", "codex").CombinedOutput()
			text := strings.TrimSpace(string(out))
			if err == nil {
				return text, nil
			}
			// Fallback to cask upgrade or native codex update.
			if out2, err2 := exec.CommandContext(tctx, brew, "upgrade", "--cask", "codex").CombinedOutput(); err2 == nil {
				return strings.TrimSpace(string(out2)), nil
			}
		}
	case "npm":
		return runGlobalNPMInstall(tctx, "@openai/codex@latest")
	}
	out, err := exec.CommandContext(tctx, bin, "update").CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("update Codex: %s", firstUsefulLine(text))
	}
	return text, nil
}

func (r *RuntimeManager) updateClaude(ctx context.Context) (string, error) {
	bin := r.ResolveClaude()
	if bin == "" {
		return runGlobalNPMInstall(ctx, "@anthropic-ai/claude-code@latest")
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	switch detectCLIInstallMethod(bin) {
	case "homebrew":
		if brew, err := exec.LookPath("brew"); err == nil {
			out, err := exec.CommandContext(tctx, brew, "upgrade", "claude-code").CombinedOutput()
			if err == nil {
				return strings.TrimSpace(string(out)), nil
			}
			if out2, err2 := exec.CommandContext(tctx, brew, "upgrade", "--cask", "claude-code").CombinedOutput(); err2 == nil {
				return strings.TrimSpace(string(out2)), nil
			}
		}
	case "npm":
		return runGlobalNPMInstall(tctx, "@anthropic-ai/claude-code@latest")
	}
	out, err := exec.CommandContext(tctx, bin, "update").CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("update Claude Code: %s", firstUsefulLine(text))
	}
	return text, nil
}

func runGlobalNPMInstall(ctx context.Context, pkg string) (string, error) {
	npmPath, err := exec.LookPath("npm")
	if err != nil {
		return "", fmt.Errorf("npm is required to install %s", pkg)
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(tctx, npmPath, "install", "-g", pkg).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("npm install %s: %s", pkg, firstUsefulLine(text))
	}
	return text, nil
}

func versionResultMessage(name, version, verb string) string {
	if version != "" {
		return fmt.Sprintf("%s %s (%s)", verb, name, version)
	}
	return fmt.Sprintf("%s %s", verb, name)
}
