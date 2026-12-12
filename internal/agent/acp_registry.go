package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"
)

// ACPRegistryURL is the official Agent Client Protocol registry index.
const ACPRegistryURL = "https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json"

// AntigravityClientID identifies the first-class Google Antigravity ACP client.
const AntigravityClientID = "antigravity"

// ACPAgentPrefix namespaces ACP client IDs in agent selection fields.
const ACPAgentPrefix = "acp:"

var acpIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ACPAgentKey returns the agent selector value for an ACP client ID.
func ACPAgentKey(id string) string {
	return ACPAgentPrefix + id
}

// ParseACPAgent extracts the ACP client ID from an agent selector string.
func ParseACPAgent(agent string) (string, bool) {
	if id, ok := strings.CutPrefix(agent, ACPAgentPrefix); ok && acpIDPattern.MatchString(id) {
		return id, true
	}
	if agent == AntigravityClientID {
		return AntigravityClientID, true
	}
	return "", false
}

// ACPBinaryTarget describes a platform-specific binary archive in the ACP registry.
type ACPBinaryTarget struct {
	Archive string            `json:"archive"`
	SHA256  string            `json:"sha256,omitempty"`
	Cmd     string            `json:"cmd"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// ACPPackageTarget describes an npx or uvx distribution in the ACP registry.
type ACPPackageTarget struct {
	Package string            `json:"package"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// ACPDistribution holds the distribution methods for a registry agent.
type ACPDistribution struct {
	Binary map[string]ACPBinaryTarget `json:"binary,omitempty"`
	NPX    *ACPPackageTarget          `json:"npx,omitempty"`
	UVX    *ACPPackageTarget          `json:"uvx,omitempty"`
}

// ACPRegistryAgent is one entry in the upstream ACP registry.
type ACPRegistryAgent struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Version      string          `json:"version"`
	Description  string          `json:"description"`
	Repository   string          `json:"repository,omitempty"`
	Website      string          `json:"website,omitempty"`
	Authors      []string        `json:"authors,omitempty"`
	License      string          `json:"license,omitempty"`
	Icon         string          `json:"icon,omitempty"`
	Distribution ACPDistribution `json:"distribution"`
}

// ACPRegistry is the parsed ACP registry payload.
type ACPRegistry struct {
	Version string             `json:"version"`
	Agents  []ACPRegistryAgent `json:"agents"`
}

// ACPClientInfo is the full status of an ACP client returned to Settings UIs.
type ACPClientInfo struct {
	ID               string          `json:"id"`
	AgentKey         string          `json:"agentKey"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	Repository       string          `json:"repository,omitempty"`
	Website          string          `json:"website,omitempty"`
	Icon             string          `json:"icon,omitempty"`
	FirstClass       bool            `json:"firstClass"`
	Featured         bool            `json:"featured"`
	Installed        bool            `json:"installed"`
	Installable      bool            `json:"installable"`
	InstallMethod    string          `json:"installMethod,omitempty"`
	InstalledVersion string          `json:"installedVersion,omitempty"`
	LatestVersion    string          `json:"latestVersion,omitempty"`
	UpdateAvailable  bool            `json:"updateAvailable"`
	CanUpdate        bool            `json:"canUpdate"`
	CanUninstall     bool            `json:"canUninstall"`
	BinaryPath       string          `json:"binaryPath,omitempty"`
	Authenticated    *bool           `json:"authenticated,omitempty"`
	AuthStatus       string          `json:"authStatus,omitempty"` // signed_in, signed_out, unknown, not_required
	AuthDetail       string          `json:"authDetail,omitempty"`
	AuthMethods      []ACPAuthMethod `json:"authMethods,omitempty"`
	Detail           string          `json:"detail,omitempty"`
}

// ACPClientSummary is a lightweight entry exposed in GET /api/settings for pickers.
type ACPClientSummary struct {
	ID            string `json:"id"`
	AgentKey      string `json:"agentKey"`
	Name          string `json:"name"`
	FirstClass    bool   `json:"firstClass"`
	Version       string `json:"version,omitempty"`
	Authenticated *bool  `json:"authenticated,omitempty"`
}

// ACPClientsSnapshot is the payload returned by GET /api/acp/clients.
type ACPClientsSnapshot struct {
	RegistryError string          `json:"registryError,omitempty"`
	Clients       []ACPClientInfo `json:"clients"`
}

// ACPSignInRequest carries user choices for signing into an ACP client.
type ACPSignInRequest struct {
	MethodID string `json:"methodId"`
	APIKey   string `json:"apiKey,omitempty"`
	EnvVar   string `json:"envVar,omitempty"`
}

type installedACPClient struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Version     string            `json:"version,omitempty"`
	Method      string            `json:"method"` // native, binary, npx, uvx
	Command     string            `json:"command"`
	Args        []string          `json:"args,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	InstallDir  string            `json:"installDir,omitempty"`
	InstalledAt string            `json:"installedAt,omitempty"`
}

type acpStoredCredential struct {
	MethodID string            `json:"methodId,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	SignedIn bool              `json:"signedIn,omitempty"`
}

// ACPManager coordinates ACP registry discovery, client installation, updates,
// authentication, and execution.
type ACPManager struct {
	dir         string
	registryURL string
	httpClient  *http.Client

	mu            sync.Mutex
	installed     map[string]installedACPClient
	credentials   map[string]acpStoredCredential
	registry      ACPRegistry
	registryAt    time.Time
	registryError string
	authCache     map[string]acpAuthCacheEntry
}

type acpAuthCacheEntry struct {
	authenticated *bool
	status        string
	detail        string
	methods       []ACPAuthMethod
	at            time.Time
}

// NewACPManager opens or creates the ACP client store inside dataDir/acp.
func NewACPManager(dataDir string) (*ACPManager, error) {
	root := filepath.Join(dataDir, "acp")
	if err := os.MkdirAll(filepath.Join(root, "clients"), 0700); err != nil {
		return nil, err
	}
	m := &ACPManager{
		dir:         root,
		registryURL: ACPRegistryURL,
		httpClient:  &http.Client{Timeout: 20 * time.Second},
		installed:   map[string]installedACPClient{},
		credentials: map[string]acpStoredCredential{},
		authCache:   map[string]acpAuthCacheEntry{},
	}
	m.loadDiskState()
	return m, nil
}

// SetRegistryURL overrides the ACP registry URL (primarily for tests).
func (m *ACPManager) SetRegistryURL(url string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.registryURL = url
}

// SetHTTPClient overrides the HTTP client used for registry/archive downloads.
func (m *ACPManager) SetHTTPClient(client *http.Client) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.httpClient = client
}

func (m *ACPManager) loadDiskState() {
	if data, err := os.ReadFile(filepath.Join(m.dir, "installed.json")); err == nil {
		var list map[string]installedACPClient
		if json.Unmarshal(data, &list) == nil && list != nil {
			m.installed = list
		}
	}
	if data, err := os.ReadFile(filepath.Join(m.dir, "credentials.json")); err == nil {
		var creds map[string]acpStoredCredential
		if json.Unmarshal(data, &creds) == nil && creds != nil {
			m.credentials = creds
		}
	}
	if data, err := os.ReadFile(filepath.Join(m.dir, "registry-cache.json")); err == nil {
		var reg ACPRegistry
		if json.Unmarshal(data, &reg) == nil {
			m.registry = reg
		}
	}
}

func (m *ACPManager) saveInstalledLocked() error {
	return writeAtomicJSON(filepath.Join(m.dir, "installed.json"), m.installed, 0600)
}

func (m *ACPManager) saveCredentialsLocked() error {
	return writeAtomicJSON(filepath.Join(m.dir, "credentials.json"), m.credentials, 0600)
}

func (m *ACPManager) saveRegistryCacheLocked() {
	_ = writeAtomicJSON(filepath.Join(m.dir, "registry-cache.json"), m.registry, 0600)
}

func writeAtomicJSON(path string, v any, perm os.FileMode) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// acpPlatformKey maps the current OS and CPU architecture to ACP registry keys.
func acpPlatformKey() string {
	arch := runtime.GOARCH
	switch arch {
	case "arm64":
		arch = "aarch64"
	case "amd64":
		arch = "x86_64"
	}
	return runtime.GOOS + "-" + arch
}

// FetchRegistry loads the official ACP registry, caching results for 10 minutes.
func (m *ACPManager) FetchRegistry(ctx context.Context, force bool) (ACPRegistry, error) {
	m.mu.Lock()
	url := m.registryURL
	client := m.httpClient
	cached := m.registry
	fresh := !force && !m.registryAt.IsZero() && time.Since(m.registryAt) < 10*time.Minute && len(cached.Agents) > 0
	m.mu.Unlock()
	if fresh {
		return cached, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return cached, err
	}
	req.Header.Set("User-Agent", "ai-grader")
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		m.mu.Lock()
		m.registryError = err.Error()
		m.mu.Unlock()
		return cached, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		err = fmt.Errorf("ACP registry returned %s", res.Status)
		m.mu.Lock()
		m.registryError = err.Error()
		m.mu.Unlock()
		return cached, err
	}
	var reg ACPRegistry
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&reg); err != nil {
		m.mu.Lock()
		m.registryError = err.Error()
		m.mu.Unlock()
		return cached, fmt.Errorf("read ACP registry: %w", err)
	}
	m.mu.Lock()
	m.registry = reg
	m.registryAt = time.Now()
	m.registryError = ""
	m.saveRegistryCacheLocked()
	m.mu.Unlock()
	return reg, nil
}

// InstalledSummaries returns a fast list of installed ACP clients for UI pickers.
func (m *ACPManager) InstalledSummaries() []ACPClientSummary {
	if m == nil {
		return nil
	}
	var out []ACPClientSummary
	if bin := findAntigravityBinary(); bin != "" {
		m.mu.Lock()
		cached := m.authCache[AntigravityClientID]
		cred := m.credentials[AntigravityClientID]
		m.mu.Unlock()
		auth := cached.authenticated
		if auth == nil && cred.SignedIn {
			v := true
			auth = &v
		}
		out = append(out, ACPClientSummary{
			ID:            AntigravityClientID,
			AgentKey:      ACPAgentKey(AntigravityClientID),
			Name:          "Google Antigravity",
			FirstClass:    true,
			Authenticated: auth,
		})
	}
	m.mu.Lock()
	var others []installedACPClient
	for id, inst := range m.installed {
		if id == AntigravityClientID {
			continue
		}
		if inst.Method == "binary" && inst.Command != "" {
			if _, err := os.Stat(inst.Command); err != nil {
				continue
			}
		}
		others = append(others, inst)
	}
	creds := make(map[string]acpStoredCredential, len(m.credentials))
	for k, v := range m.credentials {
		creds[k] = v
	}
	auths := make(map[string]acpAuthCacheEntry, len(m.authCache))
	for k, v := range m.authCache {
		auths[k] = v
	}
	m.mu.Unlock()
	sort.Slice(others, func(i, j int) bool { return strings.ToLower(others[i].Name) < strings.ToLower(others[j].Name) })
	for _, inst := range others {
		name := inst.Name
		if name == "" {
			name = inst.ID
		}
		auth := auths[inst.ID].authenticated
		if auth == nil && creds[inst.ID].SignedIn {
			v := true
			auth = &v
		}
		out = append(out, ACPClientSummary{
			ID:            inst.ID,
			AgentKey:      ACPAgentKey(inst.ID),
			Name:          name,
			Version:       inst.Version,
			Authenticated: auth,
		})
	}
	return out
}

// ListClients returns Google Antigravity followed by all ACP registry and installed clients.
func (m *ACPManager) ListClients(ctx context.Context, refresh bool) ACPClientsSnapshot {
	reg, regErr := m.FetchRegistry(ctx, refresh)
	snapshot := ACPClientsSnapshot{}
	if regErr != nil {
		snapshot.RegistryError = regErr.Error()
	}

	regByID := map[string]ACPRegistryAgent{}
	for _, a := range reg.Agents {
		if a.ID != "" {
			regByID[a.ID] = a
		}
	}

	// 1. Always put first-class Google Antigravity at the top.
	agyInfo := m.antigravityInfo(ctx, regByID[AntigravityClientID], refresh)
	snapshot.Clients = append(snapshot.Clients, agyInfo)

	// 2. Add all other registry agents and locally installed clients.
	seen := map[string]bool{AntigravityClientID: true}
	var rest []ACPClientInfo
	m.mu.Lock()
	installedCopy := make(map[string]installedACPClient, len(m.installed))
	for k, v := range m.installed {
		installedCopy[k] = v
	}
	credsCopy := make(map[string]acpStoredCredential, len(m.credentials))
	for k, v := range m.credentials {
		credsCopy[k] = v
	}
	authCopy := make(map[string]acpAuthCacheEntry, len(m.authCache))
	for k, v := range m.authCache {
		authCopy[k] = v
	}
	m.mu.Unlock()

	for _, a := range reg.Agents {
		if a.ID == "" || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		rest = append(rest, buildRegistryClientInfo(a, installedCopy[a.ID], credsCopy[a.ID], authCopy[a.ID]))
	}
	for id, inst := range installedCopy {
		if seen[id] {
			continue
		}
		seen[id] = true
		rest = append(rest, buildRegistryClientInfo(ACPRegistryAgent{
			ID:          id,
			Name:        inst.Name,
			Description: inst.Description,
			Version:     inst.Version,
		}, inst, credsCopy[id], authCopy[id]))
	}
	sort.Slice(rest, func(i, j int) bool {
		if rest[i].Installed != rest[j].Installed {
			return rest[i].Installed
		}
		return strings.ToLower(rest[i].Name) < strings.ToLower(rest[j].Name)
	})
	snapshot.Clients = append(snapshot.Clients, rest...)
	return snapshot
}

func buildRegistryClientInfo(reg ACPRegistryAgent, inst installedACPClient, cred acpStoredCredential, auth acpAuthCacheEntry) ACPClientInfo {
	name := reg.Name
	if name == "" {
		name = inst.Name
	}
	if name == "" {
		name = reg.ID
	}
	installed := inst.ID != ""
	if installed && inst.Method == "binary" && inst.Command != "" {
		if _, err := os.Stat(inst.Command); err != nil {
			installed = false
		}
	}
	installable, method := canInstallDistribution(reg.Distribution)
	if installed && inst.Method != "" {
		method = inst.Method
	}
	updateAvail := installed && reg.Version != "" && isNewerVersion(inst.Version, reg.Version)
	info := ACPClientInfo{
		ID:               reg.ID,
		AgentKey:         ACPAgentKey(reg.ID),
		Name:             name,
		Description:      reg.Description,
		Repository:       reg.Repository,
		Website:          reg.Website,
		Icon:             reg.Icon,
		Installed:        installed,
		Installable:      installable,
		InstallMethod:    method,
		InstalledVersion: inst.Version,
		LatestVersion:    reg.Version,
		UpdateAvailable:  updateAvail,
		CanUpdate:        installed && installable,
		CanUninstall:     installed,
		BinaryPath:       inst.Command,
		AuthMethods:      auth.methods,
	}
	if auth.authenticated != nil {
		info.Authenticated = auth.authenticated
		info.AuthStatus = auth.status
		info.AuthDetail = auth.detail
	} else if cred.SignedIn || len(cred.Env) > 0 {
		v := true
		info.Authenticated = &v
		info.AuthStatus = "signed_in"
		info.AuthDetail = "Credentials configured"
	} else if installed {
		info.AuthStatus = "unknown"
	}
	if !installable && !installed {
		info.Detail = "No compatible package or binary for " + acpPlatformKey() + "."
	}
	return info
}

func canInstallDistribution(dist ACPDistribution) (bool, string) {
	if _, ok := dist.Binary[acpPlatformKey()]; ok {
		return true, "binary"
	}
	if dist.NPX != nil && dist.NPX.Package != "" {
		return true, "npx"
	}
	if dist.UVX != nil && dist.UVX.Package != "" {
		return true, "uvx"
	}
	return false, ""
}

func (m *ACPManager) antigravityInfo(ctx context.Context, reg ACPRegistryAgent, refresh bool) ACPClientInfo {
	bin := findAntigravityBinary()
	installed := bin != ""
	var version string
	if installed {
		version = readCommandVersion(ctx, bin, "--version")
	}
	m.mu.Lock()
	cred := m.credentials[AntigravityClientID]
	cached := m.authCache[AntigravityClientID]
	m.mu.Unlock()

	latest := reg.Version
	updateAvail := installed && latest != "" && isNewerVersion(version, latest)
	info := ACPClientInfo{
		ID:               AntigravityClientID,
		AgentKey:         ACPAgentKey(AntigravityClientID),
		Name:             "Google Antigravity",
		Description:      "Google Antigravity agent via native ACP (agy acp) with Google OAuth, Gemini API key, and multimodal grading support.",
		Repository:       "https://antigravity.google",
		Website:          "https://antigravity.google",
		FirstClass:       true,
		Featured:         true,
		Installed:        installed,
		Installable:      true,
		InstallMethod:    "native",
		InstalledVersion: version,
		LatestVersion:    latest,
		UpdateAvailable:  updateAvail,
		CanUpdate:        installed,
		CanUninstall:     false,
		BinaryPath:       bin,
		AuthMethods:      defaultAntigravityAuthMethods(),
	}
	if len(cached.methods) > 0 {
		info.AuthMethods = cached.methods
	}
	if installed {
		if refresh || cached.at.IsZero() || time.Since(cached.at) > 2*time.Minute {
			authState := probeAntigravityStatus(ctx, bin, cred)
			m.mu.Lock()
			if len(cached.methods) > 0 {
				authState.methods = cached.methods
			} else {
				authState.methods = defaultAntigravityAuthMethods()
			}
			m.authCache[AntigravityClientID] = authState
			m.mu.Unlock()
			cached = authState
		}
		info.Authenticated = cached.authenticated
		info.AuthStatus = cached.status
		info.AuthDetail = cached.detail
	} else {
		info.Detail = "Download Google Antigravity CLI (agy) to use Antigravity for grading and chat."
	}
	return info
}

func defaultAntigravityAuthMethods() []ACPAuthMethod {
	return []ACPAuthMethod{
		{
			ID:          "oauth-personal",
			Name:        "Continue with Google",
			Description: "Sign in with your Google account in the browser",
			Kind:        "oauth",
		},
		{
			ID:          "gemini-api-key",
			Name:        "Gemini API key",
			Description: "Use a Gemini Developer API key (GEMINI_API_KEY)",
			Kind:        "api_key",
			EnvVar:      "GEMINI_API_KEY",
		},
		{
			ID:          "agent-platform",
			Name:        "Gemini Enterprise Agent Platform",
			Description: "Use Vertex AI / Agent Platform Application Default Credentials",
			Kind:        "adc",
		},
	}
}

func probeAntigravityStatus(ctx context.Context, bin string, cred acpStoredCredential) acpAuthCacheEntry {
	if cred.Env["GEMINI_API_KEY"] != "" || os.Getenv("GEMINI_API_KEY") != "" {
		v := true
		return acpAuthCacheEntry{
			authenticated: &v,
			status:        "signed_in",
			detail:        "Signed in with Gemini API key",
			at:            time.Now(),
		}
	}
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, bin, "login", "--status")
	out, err := cmd.CombinedOutput()
	if err == nil {
		v := true
		detail := firstUsefulLine(string(out))
		if detail == "" {
			detail = "Signed in with Google"
		}
		return acpAuthCacheEntry{authenticated: &v, status: "signed_in", detail: detail, at: time.Now()}
	}
	v := false
	return acpAuthCacheEntry{
		authenticated: &v,
		status:        "signed_out",
		detail:        "Not signed in",
		at:            time.Now(),
	}
}

func findAntigravityBinary() string {
	if p, err := exec.LookPath("agy"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	candidates := []string{
		filepath.Join(home, ".local", "bin", "agy"),
		filepath.Join(home, ".antigravity", "bin", "agy"),
	}
	if runtime.GOOS == "windows" {
		candidates = append([]string{
			filepath.Join(home, ".local", "bin", "agy.exe"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Antigravity", "bin", "agy.exe"),
		}, candidates...)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

// ResolveLaunch returns the executable, args, and environment for launching an
// installed ACP client.
func (m *ACPManager) ResolveLaunch(id string) (ACPLaunchSpec, error) {
	if !acpIDPattern.MatchString(id) {
		return ACPLaunchSpec{}, fmt.Errorf("invalid ACP client ID %q", id)
	}
	m.mu.Lock()
	cred := m.credentials[id]
	inst, hasInst := m.installed[id]
	m.mu.Unlock()

	env := map[string]string{}
	for k, v := range inst.Env {
		env[k] = v
	}
	for k, v := range cred.Env {
		env[k] = v
	}
	if id == AntigravityClientID {
		bin := findAntigravityBinary()
		if bin == "" {
			return ACPLaunchSpec{}, errors.New("Google Antigravity (agy) is not installed; download it in Settings → Agent")
		}
		return ACPLaunchSpec{
			Command: bin,
			Args:    []string{"acp"},
			Env:     env,
		}, nil
	}
	if !hasInst {
		return ACPLaunchSpec{}, fmt.Errorf("ACP client %q is not installed; download it in Settings → Agent", id)
	}
	if inst.Command == "" {
		return ACPLaunchSpec{}, fmt.Errorf("ACP client %q has no launch command", id)
	}
	return ACPLaunchSpec{
		Command: inst.Command,
		Args:    append([]string(nil), inst.Args...),
		Env:     env,
	}, nil
}

// Provider returns an ACPProvider bound to the specified ACP client ID.
func (m *ACPManager) Provider(id string) *ACPProvider {
	return &ACPProvider{Manager: m, ClientID: id}
}

func isNewerVersion(installed, latest string) bool {
	i := normalizeSemver(installed)
	l := normalizeSemver(latest)
	if i == "" || l == "" {
		return strings.TrimSpace(installed) != "" && strings.TrimSpace(latest) != "" &&
			strings.TrimPrefix(strings.TrimSpace(installed), "v") != strings.TrimPrefix(strings.TrimSpace(latest), "v")
	}
	return semver.Compare(i, l) < 0
}

var versionTokenRe = regexp.MustCompile(`v?(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)`)

func normalizeSemver(raw string) string {
	m := versionTokenRe.FindStringSubmatch(raw)
	if len(m) < 2 {
		return ""
	}
	v := "v" + m[1]
	if !semver.IsValid(v) {
		return ""
	}
	return v
}

func readCommandVersion(ctx context.Context, bin string, args ...string) string {
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return ""
	}
	text := string(out)
	if m := versionTokenRe.FindStringSubmatch(text); len(m) >= 2 {
		return m[1]
	}
	return firstUsefulLine(text)
}

func firstUsefulLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "WARNING:") || strings.HasPrefix(line, "W1") || strings.HasPrefix(line, "I1") {
			continue
		}
		return line
	}
	return ""
}
