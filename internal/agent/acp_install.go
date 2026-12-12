package agent

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	antigravityUnixInstallerURL    = "https://antigravity.google/cli/install.sh"
	antigravityWindowsInstallerURL = "https://antigravity.google/cli/install.ps1"
	maxACPDownloadBytes            = 512 << 20
)

// Install downloads and installs an ACP client by registry ID (or "antigravity").
func (m *ACPManager) Install(ctx context.Context, id string) (ACPClientInfo, error) {
	if !acpIDPattern.MatchString(id) {
		return ACPClientInfo{}, fmt.Errorf("invalid ACP client ID %q", id)
	}
	if id == AntigravityClientID {
		if err := m.installAntigravity(ctx); err != nil {
			return ACPClientInfo{}, err
		}
		return m.clientInfoByID(ctx, id, true)
	}
	reg, err := m.FetchRegistry(ctx, false)
	if err != nil && len(reg.Agents) == 0 {
		return ACPClientInfo{}, fmt.Errorf("load ACP registry: %w", err)
	}
	var entry *ACPRegistryAgent
	for i := range reg.Agents {
		if reg.Agents[i].ID == id {
			entry = &reg.Agents[i]
			break
		}
	}
	if entry == nil {
		return ACPClientInfo{}, fmt.Errorf("ACP client %q was not found in the registry", id)
	}
	if target, ok := entry.Distribution.Binary[acpPlatformKey()]; ok {
		if err := m.installBinaryClient(ctx, *entry, target); err != nil {
			return ACPClientInfo{}, err
		}
		return m.clientInfoByID(ctx, id, true)
	}
	if entry.Distribution.NPX != nil && entry.Distribution.NPX.Package != "" {
		if err := m.installNPXClient(ctx, *entry, *entry.Distribution.NPX); err != nil {
			return ACPClientInfo{}, err
		}
		return m.clientInfoByID(ctx, id, true)
	}
	if entry.Distribution.UVX != nil && entry.Distribution.UVX.Package != "" {
		if err := m.installUVXClient(ctx, *entry, *entry.Distribution.UVX); err != nil {
			return ACPClientInfo{}, err
		}
		return m.clientInfoByID(ctx, id, true)
	}
	return ACPClientInfo{}, fmt.Errorf("ACP client %q has no compatible distribution for %s", id, acpPlatformKey())
}

// Update updates an installed ACP client (or Google Antigravity) to the latest version.
func (m *ACPManager) Update(ctx context.Context, id string) (ACPClientInfo, string, error) {
	if !acpIDPattern.MatchString(id) {
		return ACPClientInfo{}, "", fmt.Errorf("invalid ACP client ID %q", id)
	}
	if id == AntigravityClientID {
		out, err := m.updateAntigravity(ctx)
		if err != nil {
			return ACPClientInfo{}, out, err
		}
		info, infoErr := m.clientInfoByID(ctx, id, true)
		return info, out, infoErr
	}
	if _, err := m.FetchRegistry(ctx, true); err != nil {
		return ACPClientInfo{}, "", fmt.Errorf("refresh ACP registry: %w", err)
	}
	info, err := m.Install(ctx, id)
	if err != nil {
		return ACPClientInfo{}, "", err
	}
	msg := fmt.Sprintf("Updated %s", info.Name)
	if info.InstalledVersion != "" {
		msg += " to " + info.InstalledVersion
	}
	return info, msg, nil
}

// Uninstall removes a managed ACP client and its stored credentials.
func (m *ACPManager) Uninstall(ctx context.Context, id string) error {
	if !acpIDPattern.MatchString(id) {
		return fmt.Errorf("invalid ACP client ID %q", id)
	}
	if id == AntigravityClientID {
		return errors.New("Google Antigravity CLI is installed system-wide; remove it from ~/.local/bin/agy or sign out instead")
	}
	m.mu.Lock()
	inst, ok := m.installed[id]
	delete(m.installed, id)
	delete(m.credentials, id)
	delete(m.authCache, id)
	saveErr := m.saveInstalledLocked()
	credErr := m.saveCredentialsLocked()
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("ACP client %q is not installed", id)
	}
	targetDir := filepath.Join(m.dir, "clients", id)
	if inst.InstallDir != "" && strings.HasPrefix(filepath.Clean(inst.InstallDir), filepath.Clean(filepath.Join(m.dir, "clients"))) {
		_ = os.RemoveAll(inst.InstallDir)
	}
	_ = os.RemoveAll(targetDir)
	return errors.Join(saveErr, credErr)
}

func (m *ACPManager) clientInfoByID(ctx context.Context, id string, refresh bool) (ACPClientInfo, error) {
	snap := m.ListClients(ctx, refresh)
	for _, c := range snap.Clients {
		if c.ID == id {
			return c, nil
		}
	}
	return ACPClientInfo{}, fmt.Errorf("ACP client %q not found", id)
}

func (m *ACPManager) installAntigravity(ctx context.Context) error {
	tctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if runtime.GOOS == "windows" {
		script, err := m.downloadText(tctx, antigravityWindowsInstallerURL)
		if err != nil {
			return fmt.Errorf("download Google Antigravity installer: %w", err)
		}
		tmp, err := os.CreateTemp("", "agy-install-*.ps1")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		if _, err := tmp.WriteString(script); err != nil {
			tmp.Close()
			return err
		}
		tmp.Close()
		out, err := exec.CommandContext(tctx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", tmp.Name()).CombinedOutput()
		if err != nil {
			return fmt.Errorf("install Google Antigravity: %w %s", err, firstUsefulLine(string(out)))
		}
	} else {
		script, err := m.downloadText(tctx, antigravityUnixInstallerURL)
		if err != nil {
			return fmt.Errorf("download Google Antigravity installer: %w", err)
		}
		tmp, err := os.CreateTemp("", "agy-install-*.sh")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		if _, err := tmp.WriteString(script); err != nil {
			tmp.Close()
			return err
		}
		tmp.Close()
		out, err := exec.CommandContext(tctx, "bash", tmp.Name()).CombinedOutput()
		if err != nil {
			return fmt.Errorf("install Google Antigravity: %w %s", err, firstUsefulLine(string(out)))
		}
	}
	if findAntigravityBinary() == "" {
		return errors.New("installer finished, but the agy executable was not found on PATH or ~/.local/bin")
	}
	return nil
}

func (m *ACPManager) updateAntigravity(ctx context.Context) (string, error) {
	bin := findAntigravityBinary()
	if bin == "" {
		if err := m.installAntigravity(ctx); err != nil {
			return "", err
		}
		return "Installed Google Antigravity", nil
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(tctx, bin, "update").CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("update Google Antigravity: %s", firstUsefulLine(text))
	}
	if text == "" {
		text = "Google Antigravity is up to date."
	}
	return text, nil
}

func (m *ACPManager) downloadText(ctx context.Context, rawURL string) (string, error) {
	if err := validateDownloadURL(rawURL); err != nil {
		return "", err
	}
	m.mu.Lock()
	client := m.httpClient
	m.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ai-grader")
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return string(data), err
}

func validateDownloadURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid download URL: %w", err)
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") {
		return nil
	}
	return fmt.Errorf("refusing non-HTTPS download URL %q", rawURL)
}

func (m *ACPManager) installBinaryClient(ctx context.Context, entry ACPRegistryAgent, target ACPBinaryTarget) error {
	if err := validateDownloadURL(target.Archive); err != nil {
		return err
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	stageDir, err := os.MkdirTemp(filepath.Join(m.dir, "clients"), ".stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)

	archiveFile := filepath.Join(stageDir, "archive"+archiveExt(target.Archive))
	if err := m.downloadFile(tctx, target.Archive, archiveFile, target.SHA256); err != nil {
		return fmt.Errorf("download %s: %w", entry.Name, err)
	}
	extractDir := filepath.Join(stageDir, "unpacked")
	if err := os.MkdirAll(extractDir, 0755); err != nil {
		return err
	}
	if err := extractArchiveOrBinary(archiveFile, extractDir, target.Cmd); err != nil {
		return fmt.Errorf("extract %s: %w", entry.Name, err)
	}
	relCmd := strings.TrimPrefix(filepath.Clean(target.Cmd), "./")
	if !filepath.IsLocal(relCmd) {
		return fmt.Errorf("invalid ACP executable path %q", target.Cmd)
	}
	finalDir := filepath.Join(m.dir, "clients", entry.ID)
	_ = os.RemoveAll(finalDir)
	if err := os.Rename(extractDir, finalDir); err != nil {
		return err
	}
	cmdPath := filepath.Join(finalDir, relCmd)
	if _, err := os.Stat(cmdPath); err != nil {
		return fmt.Errorf("extracted archive for %s is missing %q", entry.Name, target.Cmd)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(cmdPath, 0755)
	}
	m.mu.Lock()
	m.installed[entry.ID] = installedACPClient{
		ID:          entry.ID,
		Name:        entry.Name,
		Description: entry.Description,
		Version:     entry.Version,
		Method:      "binary",
		Command:     cmdPath,
		Args:        append([]string(nil), target.Args...),
		Env:         target.Env,
		InstallDir:  finalDir,
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
	}
	err = m.saveInstalledLocked()
	m.mu.Unlock()
	return err
}

func (m *ACPManager) installNPXClient(ctx context.Context, entry ACPRegistryAgent, target ACPPackageTarget) error {
	npmPath, err := exec.LookPath("npm")
	if err != nil {
		return errors.New("Node.js (npm) is required to install this ACP client")
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	installDir := filepath.Join(m.dir, "clients", entry.ID, "npm")
	if err := os.MkdirAll(installDir, 0755); err != nil {
		return err
	}
	cmd := exec.CommandContext(tctx, npmPath, "install", "--prefix", installDir, "--no-audit", "--no-fund", target.Package)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("install %s via npm: %s", entry.Name, firstUsefulLine(string(out)))
	}
	launchCmd, launchArgs := resolveInstalledNPXCommand(installDir, target)
	m.mu.Lock()
	m.installed[entry.ID] = installedACPClient{
		ID:          entry.ID,
		Name:        entry.Name,
		Description: entry.Description,
		Version:     entry.Version,
		Method:      "npx",
		Command:     launchCmd,
		Args:        launchArgs,
		Env:         target.Env,
		InstallDir:  filepath.Join(m.dir, "clients", entry.ID),
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
	}
	err = m.saveInstalledLocked()
	m.mu.Unlock()
	return err
}

func resolveInstalledNPXCommand(installDir string, target ACPPackageTarget) (string, []string) {
	binDir := filepath.Join(installDir, "node_modules", ".bin")
	if entries, err := os.ReadDir(binDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(e.Name()), ".cmd") {
				continue
			}
			return filepath.Join(binDir, e.Name()), append([]string(nil), target.Args...)
		}
	}
	npxPath, err := exec.LookPath("npx")
	if err != nil {
		npxPath = "npx"
	}
	args := append([]string{"-y", target.Package}, target.Args...)
	return npxPath, args
}

func (m *ACPManager) installUVXClient(ctx context.Context, entry ACPRegistryAgent, target ACPPackageTarget) error {
	uvxPath, err := exec.LookPath("uvx")
	if err != nil {
		return errors.New("uv (uvx) is required to install this ACP client")
	}
	args := append([]string{"--from", target.Package}, target.Args...)
	if len(target.Args) == 0 {
		args = []string{target.Package}
	}
	m.mu.Lock()
	m.installed[entry.ID] = installedACPClient{
		ID:          entry.ID,
		Name:        entry.Name,
		Description: entry.Description,
		Version:     entry.Version,
		Method:      "uvx",
		Command:     uvxPath,
		Args:        args,
		Env:         target.Env,
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
	}
	err = m.saveInstalledLocked()
	m.mu.Unlock()
	return err
}

func (m *ACPManager) downloadFile(ctx context.Context, rawURL, dst, expectedSHA256 string) error {
	m.mu.Lock()
	client := m.httpClient
	m.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "ai-grader")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %s", res.Status)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(res.Body, maxACPDownloadBytes+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n > maxACPDownloadBytes {
		return errors.New("archive exceeds maximum size")
	}
	if expectedSHA256 != "" {
		actual := hex.EncodeToString(hash.Sum(nil))
		if !strings.EqualFold(actual, strings.TrimSpace(expectedSHA256)) {
			return fmt.Errorf("SHA-256 mismatch (got %s)", actual)
		}
	}
	return nil
}

func archiveExt(rawURL string) string {
	u, err := url.Parse(rawURL)
	p := rawURL
	if err == nil {
		p = u.Path
	}
	lower := strings.ToLower(p)
	for _, ext := range []string{".tar.gz", ".tgz", ".tar.bz2", ".tbz2", ".zip"} {
		if strings.HasSuffix(lower, ext) {
			return ext
		}
	}
	return filepath.Ext(p)
}

func extractArchiveOrBinary(archivePath, dstDir, cmdHint string) error {
	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return extractZip(archivePath, dstDir)
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		f, err := os.Open(archivePath)
		if err != nil {
			return err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gz.Close()
		return extractTar(gz, dstDir)
	case strings.HasSuffix(lower, ".tar.bz2"), strings.HasSuffix(lower, ".tbz2"):
		f, err := os.Open(archivePath)
		if err != nil {
			return err
		}
		defer f.Close()
		return extractTar(bzip2.NewReader(f), dstDir)
	default:
		rel := strings.TrimPrefix(filepath.Clean(cmdHint), "./")
		if rel == "" || !filepath.IsLocal(rel) {
			rel = "agent"
		}
		dst := filepath.Join(dstDir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		return copyFile(archivePath, dst, 0755)
	}
}

func extractZip(path, dstDir string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		name := filepath.Clean(filepath.FromSlash(f.Name))
		if !filepath.IsLocal(name) {
			return fmt.Errorf("unsafe zip entry %q", f.Name)
		}
		target := filepath.Join(dstDir, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, f.Mode()|0600)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, io.LimitReader(rc, maxACPDownloadBytes))
		rc.Close()
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func extractTar(r io.Reader, dstDir string) error {
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(filepath.FromSlash(hdr.Name))
		if name == "." {
			continue
		}
		if !filepath.IsLocal(name) {
			return fmt.Errorf("unsafe tar entry %q", hdr.Name)
		}
		target := filepath.Join(dstDir, name)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0777
			if mode == 0 {
				mode = 0644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode|0600)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, io.LimitReader(tr, maxACPDownloadBytes))
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
	}
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
