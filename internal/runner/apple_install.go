package runner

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
	"strings"
	"time"
)

// Apple publishes notarized installers signed by this Developer ID team.
const appleInstallerTeam = "UPBK2H6LZM"
const appleDownloadPrefix = "https://github.com/apple/container/releases/download/"
const appleInstallerLimit = 768 << 20

var appleReleaseURL = "https://api.github.com/repos/apple/container/releases/latest"
var appleInstallerAsset = regexp.MustCompile(`^container-[0-9][0-9A-Za-z.\-]*-installer-signed\.pkg$`)
var installClient = &http.Client{Timeout: 15 * time.Minute}

type appleRelease struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

// installerAsset picks the signed installer from a release and rejects
// downloads outside Apple's release storage.
func (r appleRelease) installerAsset() (name, url string, err error) {
	for _, a := range r.Assets {
		if !appleInstallerAsset.MatchString(a.Name) {
			continue
		}
		if !strings.HasPrefix(a.URL, appleDownloadPrefix) || !strings.HasSuffix(a.URL, "/"+a.Name) {
			return "", "", errors.New("the Apple container release points outside github.com/apple/container")
		}
		if a.Size <= 0 || a.Size > appleInstallerLimit {
			return "", "", errors.New("the Apple container installer has an unexpected size")
		}
		return a.Name, a.URL, nil
	}
	return "", "", fmt.Errorf("release %s has no signed installer", r.Tag)
}

// InstallRuntime installs a runtime that the app can set up by itself.
func InstallRuntime(ctx context.Context, runtime string) error {
	switch runtime {
	case RuntimeContainer:
		return installAppleContainer(ctx)
	case RuntimeDocker:
		return errors.New("install Docker Desktop from docker.com")
	}
	return fmt.Errorf("unknown container runtime %q", runtime)
}

// installAppleContainer downloads Apple's latest signed installer, requires a
// notarized package from Apple's Developer ID team, then runs it behind the
// system administrator prompt.
func installAppleContainer(ctx context.Context) error {
	if !appleSupported() {
		return errors.New("Apple container requires a Mac with Apple silicon")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	release, err := latestAppleRelease(ctx)
	if err != nil {
		return err
	}
	name, url, err := release.installerAsset()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "grader-container-install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	pkg := filepath.Join(dir, name)
	if err := download(ctx, url, pkg); err != nil {
		return fmt.Errorf("download Apple container: %w", err)
	}
	if err := verifyAppleInstaller(ctx, pkg); err != nil {
		return err
	}
	// The path travels as an argument, never as script text.
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript",
		"-e", "on run argv",
		"-e", `do shell script "/usr/sbin/installer -pkg " & quoted form of (item 1 of argv) & " -target /" with prompt "AI Grader wants to install Apple container." with administrator privileges`,
		"-e", "end run", pkg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "-128") {
			return errors.New("installation was canceled")
		}
		return fmt.Errorf("install Apple container: %w %s", err, strings.TrimSpace(string(out)))
	}
	if _, err := appleBinary(); err != nil {
		return errors.New("the installer finished but the container command was not found")
	}
	return nil
}

func latestAppleRelease(ctx context.Context) (appleRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, appleReleaseURL, nil)
	if err != nil {
		return appleRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ai-grader")
	res, err := installClient.Do(req)
	if err != nil {
		return appleRelease{}, fmt.Errorf("find the latest Apple container release: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return appleRelease{}, fmt.Errorf("find the latest Apple container release: %s", res.Status)
	}
	var release appleRelease
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&release); err != nil {
		return appleRelease{}, fmt.Errorf("read the Apple container release: %w", err)
	}
	return release, nil
}

func download(ctx context.Context, url, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "ai-grader")
	res, err := installClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(res.Body, appleInstallerLimit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > appleInstallerLimit {
		err = errors.New("the installer is larger than expected")
	}
	return err
}

func verifyAppleInstaller(ctx context.Context, pkg string) error {
	out, err := exec.CommandContext(ctx, "/usr/sbin/spctl", "--assess", "--type", "install", "-vv", pkg).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "source=Notarized Developer ID") {
		return fmt.Errorf("Gatekeeper rejected the Apple container installer: %s", strings.TrimSpace(string(out)))
	}
	if !signedByAppleTeam(string(out)) {
		return errors.New("the Apple container installer is not signed by Apple")
	}
	sig, err := exec.CommandContext(ctx, "/usr/sbin/pkgutil", "--check-signature", pkg).CombinedOutput()
	if err != nil || !signedByAppleTeam(string(sig)) {
		return errors.New("the Apple container installer signature could not be verified")
	}
	return nil
}

func signedByAppleTeam(output string) bool {
	return strings.Contains(output, "Developer ID Installer: Apple Inc.") && strings.Contains(output, "("+appleInstallerTeam+")")
}
